package core

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/vfs"
)

// The lines of Mattermost's bulk export (mmctl export create): a JSON
// object a line, its type naming its one field. An import reads these.
type mmLine struct {
	Type          string           `json:"type"`
	Team          *mmTeam          `json:"team"`
	Channel       *mmChannel       `json:"channel"`
	User          *mmUser          `json:"user"`
	Post          *mmPost          `json:"post"`
	DirectChannel *mmDirectChannel `json:"direct_channel"`
	DirectPost    *mmPost          `json:"direct_post"`
}

type mmTeam struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
}

type mmChannel struct {
	Team        string `json:"team"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Type        string `json:"type"` // O: open, P: private
	Header      string `json:"header"`
	Purpose     string `json:"purpose"`
	DeletedAt   int64  `json:"deleted_at"`
}

type mmUser struct {
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Nickname  string `json:"nickname"`
	Roles     string `json:"roles"`
	DeleteAt  int64  `json:"delete_at"`
	Teams     []struct {
		Name     string `json:"name"`
		Channels []struct {
			Name string `json:"name"`
		} `json:"channels"`
	} `json:"teams"`
}

type mmReaction struct {
	User      string `json:"user"`
	EmojiName string `json:"emoji_name"`
}

type mmPost struct {
	Team           string       `json:"team"`
	Channel        string       `json:"channel"`
	ChannelMembers []string     `json:"channel_members"` // a direct post's
	User           string       `json:"user"`
	Message        string       `json:"message"`
	CreateAt       int64        `json:"create_at"`
	Reactions      []mmReaction `json:"reactions"`
	Attachments    []struct {
		Path string `json:"path"`
	} `json:"attachments"`
	Replies []mmPost `json:"replies"`
}

type mmDirectChannel struct {
	Members []string `json:"members"`
}

// ImportMattermost imports a Mattermost bulk export (its JSONL) into the
// org; admins only. Teams become groups and their channels the groups'
// (named team-channel when the export has more than one team: every team
// has a town-square); users are matched by handle, or added; posts keep
// their times, their replies become threads, their reactions come too;
// direct and group messages become direct conversations. Files attached
// are read from files (the zip's, or the folder of the .jsonl; nil: none),
// at their paths. It can be run again: what was imported is not imported
// twice.
func (thisRef *Core) ImportMattermost(ctx context.Context, actor Actor, export io.Reader, files vfs.FS) (Imported, error) {
	var report Imported
	if err := mustBeAdmin(ctx, thisRef.db, actor); err != nil {
		return report, err
	}
	var lines []mmLine
	scanner := bufio.NewScanner(export)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for number := 1; scanner.Scan(); number++ {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var line mmLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return report, fmt.Errorf("%w: line %d: %v", chatapi.ErrInvalid, number, err)
		}
		lines = append(lines, line)
	}
	if err := scanner.Err(); err != nil {
		return report, err
	}
	teams := 0
	for _, line := range lines {
		if line.Team != nil {
			teams++
		}
	}
	channelName := func(team, name string) string {
		if teams > 1 {
			return team + "-" + name
		}
		return name
	}

	im := &mmImport{core: thisRef, actor: actor, report: &report, users: map[string]string{}, channels: map[string]string{},
		groups: map[string]string{}, touched: map[string]bool{}, files: map[string]importedFile{}}
	// The teams, channels and people first, in one transaction; then the
	// posts, a few hundred a transaction: a big export is not one lock held
	// for minutes.
	err := thisRef.update(ctx, func(t *tx) error {
		for _, line := range lines {
			var err error
			switch {
			case line.Team != nil:
				err = im.team(ctx, t, *line.Team)
			case line.Channel != nil:
				err = im.channel(ctx, t, *line.Channel, channelName(line.Channel.Team, line.Channel.Name))
			case line.User != nil:
				err = im.user(ctx, t, *line.User, channelName)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	var posts []mmLine
	for _, line := range lines {
		if line.Post != nil || line.DirectPost != nil || line.DirectChannel != nil {
			posts = append(posts, line)
		}
	}
	for start := 0; start < len(posts); start += 300 {
		batch := posts[start:min(start+300, len(posts))]
		// The files first, out of the transaction: their bytes are read and
		// hashed while no one waits on the database.
		im.files = map[string]importedFile{}
		for _, line := range batch {
			if err := im.keep(ctx, files, line.Post); err != nil {
				return report, err
			}
			if err := im.keep(ctx, files, line.DirectPost); err != nil {
				return report, err
			}
		}
		err := thisRef.update(ctx, func(t *tx) error {
			for _, line := range batch {
				var err error
				switch {
				case line.DirectChannel != nil:
					_, err = im.direct(ctx, t, line.DirectChannel.Members)
				case line.Post != nil:
					err = im.post(ctx, t, *line.Post, im.channels[channelName(line.Post.Team, line.Post.Channel)], "")
				case line.DirectPost != nil:
					var channelID string
					if channelID, err = im.direct(ctx, t, line.DirectPost.ChannelMembers); err == nil {
						err = im.post(ctx, t, *line.DirectPost, channelID, "")
					}
				}
				if err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return report, err
		}
	}
	return report, thisRef.readToTheEnd(ctx, im.touched)
}

// readToTheEnd moves the read pointers of the channels' members to the
// channels' ends: an archive imported is not news.
func (thisRef *Core) readToTheEnd(ctx context.Context, channels map[string]bool) error {
	return thisRef.update(ctx, func(t *tx) error {
		for channelID := range channels {
			channel, err := channelByID(ctx, t, channelID)
			if err != nil {
				return err
			}
			members, err := membersOf(ctx, t, channelID)
			if err != nil {
				return err
			}
			for _, member := range members {
				if err := t.moveRead(ctx, member, channelID, "", channel.LastSeq); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// mmImport is an import of a Mattermost export as it goes: its names
// mapped to IDs.
type mmImport struct {
	core     *Core
	actor    Actor
	report   *Imported
	users    map[string]string       // username → user ID
	channels map[string]string       // our name → channel ID
	groups   map[string]string       // team name → group ID
	touched  map[string]bool         // channels posted to
	files    map[string]importedFile // the batch's, by their paths
}

// keep keeps the files of a post and its replies; those not in the
// export, or too large, are left out.
func (thisRef *mmImport) keep(ctx context.Context, files vfs.FS, p *mmPost) error {
	if p == nil {
		return nil
	}
	for _, attachment := range p.Attachments {
		where := path.Clean(strings.TrimPrefix(attachment.Path, "/"))
		if _, done := thisRef.files[attachment.Path]; done || where == "." || strings.HasPrefix(where, "..") {
			continue
		}
		for _, at := range []string{where, path.Join("data", where)} { // mmctl's zip keeps them under data/
			file, found, err := thisRef.core.keepImported(ctx, files, at, path.Base(where))
			if err != nil {
				return err
			}
			if found {
				thisRef.files[attachment.Path] = file
				break
			}
		}
	}
	for i := range p.Replies {
		if err := thisRef.keep(ctx, files, &p.Replies[i]); err != nil {
			return err
		}
	}
	return nil
}

func (thisRef *mmImport) team(ctx context.Context, t *tx, team mmTeam) error {
	name := strings.TrimSpace(firstOf(team.DisplayName, team.Name))
	var id string
	err := t.QueryRowContext(ctx, `SELECT id FROM chat_groups WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		group := chatapi.Group{ID: newID(), Name: name, Description: team.Description, Created: t.now}
		if _, err := t.ExecContext(ctx, `INSERT INTO chat_groups (id, name, description, created) VALUES (?, ?, ?, ?)`,
			group.ID, group.Name, group.Description, millis(t.now)); err != nil {
			return err
		}
		id = group.ID
		if err := t.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.GroupCreated, Group: &group}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	thisRef.groups[team.Name] = id
	return nil
}

func (thisRef *mmImport) channel(ctx context.Context, t *tx, mc mmChannel, name string) error {
	channel, err := scanChannel(t.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE name = ? AND direct = 0`, name))
	if errors.Is(err, sql.ErrNoRows) {
		if err := validName(name); err != nil {
			return fmt.Errorf("the channel %s: %w", name, err)
		}
		channel = chatapi.Channel{ID: newID(), GroupID: thisRef.groups[mc.Team], Name: name, Purpose: strings.TrimSpace(firstOf(mc.Purpose, mc.Header)),
			Private: mc.Type == "P", Topics: chatapi.TopicsOptional, CreatedBy: thisRef.actor.UserID, Created: t.now}
		if _, err := t.ExecContext(ctx, `INSERT INTO channels (id, group_id, name, purpose, private, topics, archived, created_by, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			channel.ID, nullString(channel.GroupID), channel.Name, channel.Purpose, channel.Private, string(channel.Topics), mc.DeletedAt > 0,
			channel.CreatedBy, millis(t.now)); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channel.ID, thisRef.actor.UserID, millis(t.now)); err != nil {
			return err
		}
		channel.Members = []string{thisRef.actor.UserID}
		if err := t.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelCreated, Channel: &channel}); err != nil {
			return err
		}
		thisRef.report.Channels++
	} else if err != nil {
		return err
	}
	thisRef.channels[name] = channel.ID
	return nil
}

func (thisRef *mmImport) user(ctx context.Context, t *tx, mu mmUser, channelName func(team, name string) string) error {
	handle := handleOf(mu.Username)
	id := ""
	if existing, err := userByHandle(ctx, t, handle); err == nil {
		id = existing.ID
	} else {
		role := chatapi.RoleMember
		if slices.Contains(strings.Fields(mu.Roles), "system_admin") {
			role = chatapi.RoleAdmin
		}
		name := strings.TrimSpace(mu.FirstName + " " + mu.LastName)
		added, err := t.addUser(ctx, NewUser{Handle: handle, Name: firstOf(name, mu.Nickname, mu.Username), Role: role})
		if err != nil {
			return fmt.Errorf("the user @%s: %w", handle, err)
		}
		if mu.DeleteAt > 0 {
			if _, err := t.ExecContext(ctx, `UPDATE users SET deactivated = 1 WHERE id = ?`, added.ID); err != nil {
				return err
			}
		}
		id = added.ID
		thisRef.report.Users++
	}
	thisRef.users[mu.Username] = id
	for _, team := range mu.Teams {
		for _, c := range team.Channels {
			channelID := thisRef.channels[channelName(team.Name, c.Name)]
			if channelID == "" {
				continue
			}
			if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channelID, id, millis(t.now)); err != nil {
				return err
			}
		}
	}
	return nil
}

// direct returns the direct conversation of the usernames given (the
// importer's own when one is not known), making it.
func (thisRef *mmImport) direct(ctx context.Context, t *tx, usernames []string) (string, error) {
	var people []string
	for _, username := range usernames {
		if id := thisRef.users[username]; id != "" && !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	if len(people) < 2 || len(people) > maxDirect {
		return "", nil // with someone the export does not list, or too many: left out
	}
	slices.Sort(people)
	channel, err := t.directChannel(ctx, people[0], people)
	return channel.ID, err
}

// post imports a post and its replies (rootID "": a post; else the reply
// of a thread whose root that is).
func (thisRef *mmImport) post(ctx context.Context, t *tx, p mmPost, channelID string, rootClientID string) error {
	if channelID == "" {
		thisRef.report.Skipped++ // in a channel the export does not list
		return nil
	}
	author := thisRef.users[p.User]
	if author == "" {
		author = thisRef.actor.UserID
	}
	clientID := fmt.Sprintf("mattermost:%s:%d:%s", channelID, p.CreateAt, p.User)
	root, err := scanMessage(t.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE device_id = 'import:mattermost' AND client_msg_id = ?`, clientID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil { // not imported before
		channel, err := channelByID(ctx, t, channelID)
		if err != nil {
			return err
		}
		var topic chatapi.Topic
		if rootClientID != "" {
			threadRoot, err := scanMessage(t.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE device_id = 'import:mattermost' AND client_msg_id = ?`, rootClientID))
			if err != nil {
				return err
			}
			if topic, err = scanTopic(t.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE root_id = ?`, threadRoot.ID)); errors.Is(err, sql.ErrNoRows) {
				topic, err = t.makeTopic(ctx, Actor{UserID: threadRoot.AuthorID}, channel, excerpt(threadRoot.Text, 60), threadRoot.ID)
			}
			if err != nil {
				return err
			}
			if channel, err = channelByID(ctx, t, channelID); err != nil {
				return err
			}
		}
		var kept []importedFile
		for _, attachment := range p.Attachments {
			if file, ok := thisRef.files[attachment.Path]; ok {
				kept = append(kept, file)
			}
		}
		text := p.Message
		if strings.TrimSpace(text) == "" && len(kept) == 0 {
			text = "(an attachment, not imported)"
		}
		if root, err = t.postImported(ctx, channel, topic, author, "import:mattermost", clientID, text, time.UnixMilli(p.CreateAt).UTC(), kept...); err != nil {
			return err
		}
		thisRef.report.Messages++
		thisRef.touched[channelID] = true
		for _, reaction := range p.Reactions {
			id := thisRef.users[reaction.User]
			if id == "" || reaction.EmojiName == "" {
				continue
			}
			if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO reactions (message_id, user_id, emoji, created) VALUES (?, ?, ?, ?)`,
				root.ID, id, ":"+reaction.EmojiName+":", millis(root.Created)); err != nil {
				return err
			}
			thisRef.report.Reactions++
		}
	}
	if rootClientID != "" {
		return nil
	}
	slices.SortStableFunc(p.Replies, func(a, b mmPost) int { return cmp.Compare(a.CreateAt, b.CreateAt) })
	for _, reply := range p.Replies {
		if err := thisRef.post(ctx, t, reply, channelID, clientID); err != nil {
			return err
		}
	}
	return nil
}
