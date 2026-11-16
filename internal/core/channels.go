package core

import (
	"context"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// Snapshot returns what the actor sees of the org now, current at the
// event it names.
func (thisRef *Core) Snapshot(ctx context.Context, actor Actor) (chatapi.Snapshot, error) {
	var snapshot chatapi.Snapshot
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		var err error
		if snapshot.Org, err = orgOf(ctx, t); err != nil {
			return err
		}
		if snapshot.Me, err = userByID(ctx, t, actor.UserID); err != nil {
			return err
		}
		if snapshot.LastEventID, err = lastEventID(ctx, t); err != nil {
			return err
		}
		if snapshot.Users, err = allUsers(ctx, t); err != nil {
			return err
		}
		if snapshot.Channels, err = visibleChannels(ctx, t, snapshot.Me); err != nil {
			return err
		}
		if snapshot.Groups, err = visibleGroups(ctx, t, snapshot.Me, snapshot.Channels); err != nil {
			return err
		}
		if snapshot.Reads, err = readsOf(ctx, t, actor.UserID); err != nil {
			return err
		}
		if snapshot.Mentions, err = unreadMentions(ctx, t, actor.UserID); err != nil {
			return err
		}
		snapshot.Prefs, err = prefsOf(ctx, t, actor.UserID)
		return err
	})
	return snapshot, err
}

// CreateGroup makes a group; admins only.
func (thisRef *Core) CreateGroup(ctx context.Context, actor Actor, group chatapi.NewGroup) (chatapi.Group, error) {
	made := chatapi.Group{ID: newID(), Name: strings.TrimSpace(group.Name), Description: strings.TrimSpace(group.Description)}
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		if err := validName(made.Name); err != nil {
			return err
		}
		made.Created = t.now
		if _, err := t.ExecContext(ctx, `INSERT INTO chat_groups (id, name, description, created) VALUES (?, ?, ?, ?)`,
			made.ID, made.Name, made.Description, millis(t.now)); err != nil {
			if isUnique(err) {
				return invalid("a group named %q exists", made.Name)
			}
			return err
		}
		return t.emit(ctx, everyone, chatapi.Event{Kind: chatapi.GroupCreated, Group: &made})
	})
	return made, err
}

// UpdateGroup renames a group or changes its description; admins only.
func (thisRef *Core) UpdateGroup(ctx context.Context, actor Actor, update chatapi.GroupUpdate) (chatapi.Group, error) {
	var group chatapi.Group
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		var err error
		if group, err = groupByID(ctx, t, update.ID); err != nil {
			return err
		}
		if update.Name != nil {
			group.Name = strings.TrimSpace(*update.Name)
			if err := validName(group.Name); err != nil {
				return err
			}
		}
		if update.Description != nil {
			group.Description = strings.TrimSpace(*update.Description)
		}
		if _, err := t.ExecContext(ctx, `UPDATE chat_groups SET name = ?, description = ? WHERE id = ?`, group.Name, group.Description, group.ID); err != nil {
			if isUnique(err) {
				return invalid("a group named %q exists", group.Name)
			}
			return err
		}
		return t.emit(ctx, everyone, chatapi.Event{Kind: chatapi.GroupUpdated, Group: &group})
	})
	return group, err
}

// CreateChannel makes a channel; its creator is its first member. Guests
// may not.
func (thisRef *Core) CreateChannel(ctx context.Context, actor Actor, channel chatapi.NewChannel) (chatapi.Channel, error) {
	var made chatapi.Channel
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		made, err = t.createChannel(ctx, actor, channel)
		return err
	})
	return made, err
}

// createChannel makes a channel in the transaction (CreateChannel's, and
// MoveToTopic's new channel).
func (thisRef *tx) createChannel(ctx context.Context, actor Actor, channel chatapi.NewChannel) (chatapi.Channel, error) {
	made := chatapi.Channel{
		ID: newID(), GroupID: channel.GroupID, Name: strings.TrimSpace(channel.Name), Purpose: strings.TrimSpace(channel.Purpose),
		Private: channel.Private, Topics: channel.Topics, CreatedBy: actor.UserID, Members: []string{actor.UserID},
	}
	if made.Topics == "" {
		made.Topics = chatapi.TopicsOptional
	}
	user, err := userByID(ctx, thisRef, actor.UserID)
	if err != nil {
		return made, err
	}
	if user.Role == chatapi.RoleGuest {
		return made, forbidden("guests may not make channels")
	}
	if err := validName(made.Name); err != nil {
		return made, err
	}
	if err := validTopicMode(made.Topics); err != nil {
		return made, err
	}
	if made.GroupID != "" {
		if _, err := groupByID(ctx, thisRef, made.GroupID); err != nil {
			return made, err
		}
	}
	made.Created = thisRef.now
	if _, err := thisRef.ExecContext(ctx, `
INSERT INTO channels (id, group_id, name, purpose, private, topics, created_by, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		made.ID, nullString(made.GroupID), made.Name, made.Purpose, made.Private, string(made.Topics), made.CreatedBy, millis(thisRef.now)); err != nil {
		if isUnique(err) {
			return made, invalid("a channel named %q exists", made.Name)
		}
		return made, err
	}
	if _, err := thisRef.ExecContext(ctx, `INSERT INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, made.ID, actor.UserID, millis(thisRef.now)); err != nil {
		return made, err
	}
	return made, thisRef.emit(ctx, channelAudience(made), chatapi.Event{Kind: chatapi.ChannelCreated, Channel: &made})
}

// UpdateChannel changes a channel; an admin or the channel's creator.
func (thisRef *Core) UpdateChannel(ctx context.Context, actor Actor, update chatapi.ChannelUpdate) (chatapi.Channel, error) {
	var channel chatapi.Channel
	err := thisRef.update(ctx, func(t *tx) error {
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		if channel, err = channelByID(ctx, t, update.ID); err != nil {
			return err
		}
		if !user.Role.Admin() && channel.CreatedBy != user.ID {
			return forbidden("only an admin or the channel's creator may change it")
		}
		if channel.Direct && (update.Name != nil || update.GroupID != nil || update.Purpose != nil) {
			return invalid("a direct conversation is named by its people, and in no group")
		}
		if channel.Archived && (update.Archived == nil || *update.Archived) {
			return chatapi.ErrArchived
		}
		if update.Name != nil {
			channel.Name = strings.TrimSpace(*update.Name)
			if err := validName(channel.Name); err != nil {
				return err
			}
		}
		if update.Purpose != nil {
			channel.Purpose = strings.TrimSpace(*update.Purpose)
		}
		if update.GroupID != nil {
			if *update.GroupID != "" {
				if _, err := groupByID(ctx, t, *update.GroupID); err != nil {
					return err
				}
			}
			channel.GroupID = *update.GroupID
		}
		if update.Topics != nil {
			if err := validTopicMode(*update.Topics); err != nil {
				return err
			}
			channel.Topics = *update.Topics
		}
		if update.Archived != nil {
			channel.Archived = *update.Archived
		}
		if update.NoReceipts != nil {
			if !user.Role.Admin() {
				return forbidden("only an admin may switch a channel's read receipts")
			}
			channel.NoReceipts = *update.NoReceipts
		}
		if _, err := t.ExecContext(ctx, `UPDATE channels SET name = ?, purpose = ?, group_id = ?, topics = ?, archived = ?, no_receipts = ? WHERE id = ?`,
			channel.Name, channel.Purpose, nullString(channel.GroupID), string(channel.Topics), channel.Archived, channel.NoReceipts, channel.ID); err != nil {
			if isUnique(err) {
				return invalid("a channel named %q exists", channel.Name)
			}
			return err
		}
		if channel.Members, err = membersOf(ctx, t, channel.ID); err != nil {
			return err
		}
		return t.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelUpdated, Channel: &channel})
	})
	return channel, err
}

// JoinChannel adds the actor to a public channel.
func (thisRef *Core) JoinChannel(ctx context.Context, actor Actor, channelID string) error {
	return thisRef.update(ctx, func(t *tx) error {
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		channel, err := channelByID(ctx, t, channelID)
		if err != nil {
			return err
		}
		if channel.Private || user.Role == chatapi.RoleGuest {
			return forbidden("joining this channel needs an invitation from a member")
		}
		return t.addMembers(ctx, channel, []string{user.ID})
	})
}

// LeaveChannel takes the actor out of a channel.
func (thisRef *Core) LeaveChannel(ctx context.Context, actor Actor, channelID string) error {
	return thisRef.update(ctx, func(t *tx) error {
		channel, err := channelByID(ctx, t, channelID)
		if err != nil {
			return err
		}
		result, err := t.ExecContext(ctx, `DELETE FROM members WHERE channel_id = ? AND user_id = ?`, channelID, actor.UserID)
		if err != nil {
			return err
		}
		if left, _ := result.RowsAffected(); left == 0 {
			return nil
		}
		if channel.Members, err = membersOf(ctx, t, channel.ID); err != nil {
			return err
		}
		return t.emit(ctx, audience{channelID: channel.ID, userID: actor.UserID},
			chatapi.Event{Kind: chatapi.MemberLeft, Channel: &channel, Member: actor.UserID})
	})
}

// AddMembers adds users to a channel; the actor must be a member, and not
// a guest.
func (thisRef *Core) AddMembers(ctx context.Context, actor Actor, members chatapi.Members) error {
	return thisRef.update(ctx, func(t *tx) error {
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		channel, err := channelByID(ctx, t, members.ChannelID)
		if err != nil {
			return err
		}
		member, err := isMember(ctx, t, channel.ID, user.ID)
		if err != nil {
			return err
		}
		if !member || user.Role == chatapi.RoleGuest {
			return forbidden("only the channel's members may add people to it")
		}
		if channel.Direct {
			return invalid("a direct conversation keeps its people: open one with everyone instead")
		}
		for _, id := range members.UserIDs {
			if _, err := userByID(ctx, t, id); err != nil {
				return err
			}
		}
		return t.addMembers(ctx, channel, members.UserIDs)
	})
}

// addMembers adds users to a channel, telling the channel's members and
// the users added, each event carrying the channel with its members.
func (thisRef *tx) addMembers(ctx context.Context, channel chatapi.Channel, userIDs []string) error {
	if channel.Archived {
		return chatapi.ErrArchived
	}
	for _, id := range userIDs {
		result, err := thisRef.ExecContext(ctx, `INSERT OR IGNORE INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channel.ID, id, millis(thisRef.now))
		if err != nil {
			return err
		}
		if added, _ := result.RowsAffected(); added == 0 {
			continue
		}
		var err2 error
		if channel.Members, err2 = membersOf(ctx, thisRef, channel.ID); err2 != nil {
			return err2
		}
		joined := channel
		if err := thisRef.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.MemberJoined, Channel: &joined, Member: id}); err != nil {
			return err
		}
	}
	return nil
}

// channelAudience: a public channel's changes are told to everyone but
// guests; a private one's to its members.
func channelAudience(channel chatapi.Channel) audience {
	if channel.Private {
		return audience{channelID: channel.ID}
	}
	return everyone
}

// visible reports whether user sees channel: a member does; anyone but a
// guest sees a public channel.
func visible(ctx context.Context, q querier, channel chatapi.Channel, user chatapi.User) (bool, error) {
	if !channel.Private && user.Role != chatapi.RoleGuest {
		return true, nil
	}
	return isMember(ctx, q, channel.ID, user.ID)
}

func isMember(ctx context.Context, q querier, channelID, userID string) (bool, error) {
	var found int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE channel_id = ? AND user_id = ?`, channelID, userID).Scan(&found)
	return found > 0, err
}

func membersOf(ctx context.Context, q querier, channelID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT user_id FROM members WHERE channel_id = ? ORDER BY joined, user_id`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		members = append(members, id)
	}
	return members, rows.Err()
}

const channelColumns = `id, COALESCE(group_id, ''), name, purpose, private, topics, archived, created_by, created, last_seq, direct, bridge,
	COALESCE((SELECT public_default FROM bridge_accounts b WHERE b.channel_id = channels.id), 0), no_receipts`

func scanChannel(row interface{ Scan(...any) error }) (chatapi.Channel, error) {
	var channel chatapi.Channel
	var topics string
	var created int64
	err := row.Scan(&channel.ID, &channel.GroupID, &channel.Name, &channel.Purpose, &channel.Private, &topics,
		&channel.Archived, &channel.CreatedBy, &created, &channel.LastSeq, &channel.Direct, &channel.Bridge, &channel.BridgePublic, &channel.NoReceipts)
	channel.Topics = chatapi.TopicMode(topics)
	channel.Created = fromMillis(created)
	return channel, err
}

func channelByID(ctx context.Context, q querier, id string) (chatapi.Channel, error) {
	channel, err := scanChannel(q.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE id = ?`, id))
	return channel, notFound(err, "channel")
}

// visibleChannels returns the channels user sees, each with its members.
func visibleChannels(ctx context.Context, q querier, user chatapi.User) ([]chatapi.Channel, error) {
	rows, err := q.QueryContext(ctx, `
SELECT `+channelColumns+` FROM channels
WHERE (private = 0 AND ?) OR id IN (SELECT channel_id FROM members WHERE user_id = ?)
ORDER BY name`, user.Role != chatapi.RoleGuest, user.ID)
	if err != nil {
		return nil, err
	}
	var channels []chatapi.Channel
	for rows.Next() {
		channel, err := scanChannel(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		channels = append(channels, channel)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range channels {
		if channels[i].Members, err = membersOf(ctx, q, channels[i].ID); err != nil {
			return nil, err
		}
	}
	return channels, nil
}

// visibleGroups returns the groups: all of them, but for a guest only the
// groups of the channels they see.
func visibleGroups(ctx context.Context, q querier, user chatapi.User, channels []chatapi.Channel) ([]chatapi.Group, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, description, created FROM chat_groups ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	inUse := map[string]bool{}
	for _, channel := range channels {
		inUse[channel.GroupID] = true
	}
	var groups []chatapi.Group
	for rows.Next() {
		group, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		if user.Role == chatapi.RoleGuest && !inUse[group.ID] {
			continue
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

func scanGroup(row interface{ Scan(...any) error }) (chatapi.Group, error) {
	var group chatapi.Group
	var created int64
	err := row.Scan(&group.ID, &group.Name, &group.Description, &created)
	group.Created = fromMillis(created)
	return group, err
}

func groupByID(ctx context.Context, q querier, id string) (chatapi.Group, error) {
	group, err := scanGroup(q.QueryRowContext(ctx, `SELECT id, name, description, created FROM chat_groups WHERE id = ?`, id))
	return group, notFound(err, "group")
}

func mustBeAdmin(ctx context.Context, q querier, actor Actor) error {
	user, err := userByID(ctx, q, actor.UserID)
	if err != nil {
		return err
	}
	if !user.Role.Admin() {
		return forbidden("admins only")
	}
	return nil
}

// validName: a group's or a channel's name, 1 to 80 characters, one line,
// not starting "dm:" (the names of direct conversations).
func validName(name string) error {
	if name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n") {
		return invalid("a name has 1 to 80 characters, on one line")
	}
	if strings.HasPrefix(strings.ToLower(name), "dm:") {
		return invalid("names starting dm: are direct conversations'")
	}
	return nil
}

func validTopicMode(mode chatapi.TopicMode) error {
	if mode != chatapi.TopicsOptional && mode != chatapi.TopicsRequired {
		return invalid("unknown topic mode %q", mode)
	}
	return nil
}

// ChannelNamed returns the channel of a name (not a direct conversation).
func (thisRef *Core) ChannelNamed(ctx context.Context, name string) (chatapi.Channel, error) {
	channel, err := scanChannel(thisRef.db.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE name = ? AND direct = 0`, name))
	return channel, notFound(err, "channel #"+name)
}
