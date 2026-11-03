package core

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// mentionPattern finds @handle in a message's text: an @ at the start or
// after a character that cannot end a handle (so an e-mail address is not
// a mention), and a handle's characters after it.
var mentionPattern = regexp.MustCompile(`(?:^|[^\pL\pN._-])@([\pL\pN._-]+)`)

// everyoneWords mention every member of the channel.
var everyoneWords = map[string]bool{"channel": true, "here": true, "all": true, "everyone": true}

// mentionsIn returns the members of a channel a text mentions, never its
// author, each once, in the order first mentioned.
func mentionsIn(ctx context.Context, q querier, text, channelID, authorID string) ([]string, error) {
	members, err := membersOf(ctx, q, channelID)
	if err != nil {
		return nil, err
	}
	var mentioned []string
	add := func(id string) {
		if id != authorID && !slices.Contains(mentioned, id) && slices.Contains(members, id) {
			mentioned = append(mentioned, id)
		}
	}
	for _, match := range mentionPattern.FindAllStringSubmatch(text, -1) {
		handle := strings.TrimRight(match[1], "._-") // "@ana." ends a sentence
		if everyoneWords[strings.ToLower(handle)] {
			for _, id := range members {
				add(id)
			}
			continue
		}
		var id string
		if err := q.QueryRowContext(ctx, `SELECT id FROM users WHERE handle = ? AND deactivated = 0`, handle).Scan(&id); err == nil {
			add(id)
		}
	}
	return mentioned, nil
}

// recordMentions keeps a message's mentions: on the message, and a row
// for each user mentioned.
func (thisRef *tx) recordMentions(ctx context.Context, message *chatapi.Message) error {
	mentioned, err := mentionsIn(ctx, thisRef, message.Text, message.ChannelID, message.AuthorID)
	if err != nil {
		return err
	}
	message.Mentions = mentioned
	if _, err := thisRef.ExecContext(ctx, `DELETE FROM mentions WHERE message_id = ?`, message.ID); err != nil {
		return err
	}
	if _, err := thisRef.ExecContext(ctx, `UPDATE messages SET mentions = ? WHERE id = ?`, strings.Join(mentioned, ","), message.ID); err != nil {
		return err
	}
	for _, id := range mentioned {
		if _, err := thisRef.ExecContext(ctx, `INSERT INTO mentions (user_id, message_id, channel_id, topic_id, seq) VALUES (?, ?, ?, ?, ?)`,
			id, message.ID, message.ChannelID, message.TopicID, message.Seq); err != nil {
			return err
		}
	}
	return nil
}

// unreadMentions returns a user's mentions after their channel read
// pointers.
func unreadMentions(ctx context.Context, q querier, userID string) ([]chatapi.Mention, error) {
	rows, err := q.QueryContext(ctx, `
SELECT m.channel_id, m.topic_id, m.seq, m.message_id FROM mentions m
WHERE m.user_id = ? AND m.seq > COALESCE((SELECT last_read_seq FROM reads r WHERE r.user_id = m.user_id AND r.channel_id = m.channel_id AND r.topic_id = ''), 0)
ORDER BY m.channel_id, m.seq`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var mentions []chatapi.Mention
	for rows.Next() {
		var mention chatapi.Mention
		if err := rows.Scan(&mention.ChannelID, &mention.TopicID, &mention.Seq, &mention.MessageID); err != nil {
			return nil, err
		}
		mentions = append(mentions, mention)
	}
	return mentions, rows.Err()
}
