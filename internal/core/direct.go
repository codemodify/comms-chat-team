package core

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// maxDirect bounds the people of a direct conversation; more is a
// channel's business.
const maxDirect = 9

// OpenDirect returns the direct conversation of the actor and the users
// given, making it the first time.
func (thisRef *Core) OpenDirect(ctx context.Context, actor Actor, userIDs []string) (chatapi.Channel, error) {
	people := []string{actor.UserID}
	for _, id := range userIDs {
		if !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	if len(people) < 2 || len(people) > maxDirect {
		return chatapi.Channel{}, invalid("a direct conversation is of 2 to %d people", maxDirect)
	}
	slices.Sort(people)
	var channel chatapi.Channel
	err := thisRef.update(ctx, func(t *tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		for _, id := range people {
			user, err := userByID(ctx, t, id)
			if err != nil {
				return err
			}
			if user.Deactivated {
				return invalid("@%s is deactivated", user.Handle)
			}
			if me.Role == chatapi.RoleGuest && id != me.ID {
				var shared int
				if err := t.QueryRowContext(ctx, `
SELECT COUNT(*) FROM members a JOIN members b ON a.channel_id = b.channel_id
JOIN channels c ON c.id = a.channel_id
WHERE a.user_id = ? AND b.user_id = ? AND c.direct = 0`, me.ID, id).Scan(&shared); err != nil {
					return err
				}
				if shared == 0 {
					return forbidden("a guest writes directly only to people of a channel they are in")
				}
			}
		}
		channel, err = t.directChannel(ctx, actor.UserID, people)
		return err
	})
	return channel, err
}

// directChannel returns the direct conversation of people (sorted, the
// creator among them), making it the first time.
func (thisRef *tx) directChannel(ctx context.Context, creator string, people []string) (chatapi.Channel, error) {
	t := thisRef
	name := "dm:" + strings.Join(people, ",")
	var channel chatapi.Channel
	existing, err := scanChannel(t.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM channels WHERE name = ? AND direct = 1`, name))
	if err == nil {
		existing.Members, err = membersOf(ctx, t, existing.ID)
		return existing, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return channel, err
	}
	channel = chatapi.Channel{ID: newID(), Name: name, Private: true, Direct: true, Topics: chatapi.TopicsOptional,
		CreatedBy: creator, Created: t.now, Members: people}
	if _, err := t.ExecContext(ctx, `
INSERT INTO channels (id, name, private, direct, topics, created_by, created) VALUES (?, ?, 1, 1, ?, ?, ?)`,
		channel.ID, channel.Name, string(channel.Topics), channel.CreatedBy, millis(t.now)); err != nil {
		return channel, err
	}
	for _, id := range people {
		if _, err := t.ExecContext(ctx, `INSERT INTO members (channel_id, user_id, joined) VALUES (?, ?, ?)`, channel.ID, id, millis(t.now)); err != nil {
			return channel, err
		}
	}
	return channel, t.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.ChannelCreated, Channel: &channel})
}
