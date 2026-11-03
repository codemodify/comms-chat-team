package core

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// React adds the actor's emoji to a message, or takes it away.
func (thisRef *Core) React(ctx context.Context, actor Actor, reaction chatapi.Reaction) (chatapi.Message, error) {
	emoji := strings.TrimSpace(reaction.Emoji)
	if emoji == "" || utf8.RuneCountInString(emoji) > 32 || strings.ContainsFunc(emoji, unicode.IsSpace) {
		return chatapi.Message{}, invalid("an emoji is 1 to 32 characters, no spaces: 👍 or :thumbsup:")
	}
	var message chatapi.Message
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		if message, err = messageByID(ctx, t, reaction.MessageID); err != nil {
			return err
		}
		if message.Deleted {
			return notFound(sql.ErrNoRows, "message")
		}
		if member, err := isMember(ctx, t, message.ChannelID, actor.UserID); err != nil {
			return err
		} else if !member {
			return forbidden("only the channel's members may react in it")
		}
		var result sql.Result
		if reaction.Remove {
			result, err = t.ExecContext(ctx, `DELETE FROM reactions WHERE message_id = ? AND user_id = ? AND emoji = ?`, message.ID, actor.UserID, emoji)
		} else {
			result, err = t.ExecContext(ctx, `INSERT OR IGNORE INTO reactions (message_id, user_id, emoji, created) VALUES (?, ?, ?, ?)`,
				message.ID, actor.UserID, emoji, millis(t.now))
		}
		if err != nil {
			return err
		}
		if err := withReactions(ctx, t, []*chatapi.Message{&message}); err != nil {
			return err
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			return nil
		}
		return t.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageReacted, Message: &message})
	})
	return message, err
}

// withReactions fills the messages' reactions.
func withReactions(ctx context.Context, q querier, messages []*chatapi.Message) error {
	if len(messages) == 0 {
		return nil
	}
	byID := map[string]*chatapi.Message{}
	args := make([]any, 0, len(messages))
	for _, m := range messages {
		byID[m.ID] = m
		m.Reactions = nil
		args = append(args, m.ID)
	}
	rows, err := q.QueryContext(ctx, `
SELECT message_id, emoji, user_id FROM reactions
WHERE message_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`)
ORDER BY message_id, (SELECT MIN(created) FROM reactions f WHERE f.message_id = reactions.message_id AND f.emoji = reactions.emoji), emoji, created`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, emoji, user string
		if err := rows.Scan(&id, &emoji, &user); err != nil {
			return err
		}
		m := byID[id]
		if n := len(m.Reactions); n > 0 && m.Reactions[n-1].Emoji == emoji {
			m.Reactions[n-1].Users = append(m.Reactions[n-1].Users, user)
			continue
		}
		m.Reactions = append(m.Reactions, chatapi.Reactions{Emoji: emoji, Users: []string{user}})
	}
	return rows.Err()
}
