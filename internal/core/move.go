package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// Moving a message and its thread into a topic (the owner, 2026-11-16): a
// message outside any topic, in a channel not bridged, with the replies of
// the thread it started, becomes a new topic of a channel whose topics are
// required. The messages keep their IDs (so their edits, reactions, files
// and mentions follow them), authors and times; they take the target's
// next sequence numbers, in their order. The source keeps nothing: no
// notice is posted there (a message nobody wrote, which would notify);
// MessageMovedOut tells its members where each went, for a UI to say so
// for a moment. The read state carries over: a reader who had read a
// message in the source has read it in the topic.

// MoveToTopic moves a message and its thread into a new topic; its author,
// the source channel's creator or an admin, who must be in the target.
func (thisRef *Core) MoveToTopic(ctx context.Context, actor Actor, move chatapi.TopicMove) (chatapi.Topic, error) {
	var topic chatapi.Topic
	if (move.TargetID == "") == (move.NewChannel == nil) {
		return topic, invalid("move to an existing channel or a new one, one of them")
	}
	err := thisRef.update(ctx, func(t *tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		root, err := messageByID(ctx, t, move.MessageID)
		if err != nil {
			return err
		}
		if err := mustSee(ctx, t, actor, root.ChannelID); err != nil {
			return err
		}
		if root.ChannelID != move.ChannelID {
			return notFound(sql.ErrNoRows, "message in this channel")
		}
		source, err := channelByID(ctx, t, root.ChannelID)
		if err != nil {
			return err
		}
		if !me.Role.Admin() && root.AuthorID != me.ID && source.CreatedBy != me.ID {
			return forbidden("a message is moved by its author, the channel's creator or an admin")
		}
		switch {
		case root.Deleted:
			return notFound(sql.ErrNoRows, "message")
		case root.TopicID != "":
			return invalid("only a message outside a topic moves, with its thread")
		case source.Bridge != "":
			return invalid("a bridged channel's messages are its platform's posts: they do not move")
		case source.Archived:
			return chatapi.ErrArchived
		}

		var target chatapi.Channel
		if move.NewChannel != nil {
			made := *move.NewChannel
			made.Topics = chatapi.TopicsRequired
			if target, err = t.createChannel(ctx, actor, made); err != nil {
				return err
			}
		} else {
			if target, err = channelByID(ctx, t, move.TargetID); err != nil {
				return err
			}
			if member, err := isMember(ctx, t, target.ID, me.ID); err != nil {
				return err
			} else if !member && !actor.Local {
				return forbidden("only the target channel's members may move messages into it")
			}
		}
		switch {
		case target.ID == source.ID:
			return invalid("the message is in that channel already")
		case target.Topics != chatapi.TopicsRequired || target.Direct:
			return invalid("#%s does not take topics: move into a channel whose topics are required", target.Name)
		case target.Bridge != "":
			return invalid("#%s is bridged: its topics are its platform's posts", target.Name)
		case target.Archived:
			return chatapi.ErrArchived
		}

		// The thread's replies, in their order, after the message.
		messages := []chatapi.Message{root}
		thread, err := scanTopic(t.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE root_id = ?`, root.ID))
		hasThread := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if hasThread {
			rows, err := t.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE topic_id = ? ORDER BY seq`, thread.ID)
			if err != nil {
				return err
			}
			for rows.Next() {
				message, err := scanMessage(rows)
				if err != nil {
					rows.Close()
					return err
				}
				messages = append(messages, message)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}

		title := strings.TrimSpace(move.Title)
		if title == "" {
			title = excerpt(root.Text, 60)
		}
		if err := validTitle(title); err != nil {
			return err
		}
		var taken int
		if err := t.QueryRowContext(ctx, `SELECT COUNT(*) FROM topics WHERE channel_id = ? AND title = ? COLLATE NOCASE AND root_id IS NULL`, target.ID, title).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return invalid("#%s has a topic %q: give the topic another title", target.Name, title)
		}
		if topic, err = t.makeTopic(ctx, actor, target, title, ""); err != nil {
			return err
		}

		// Who had read how far in the source, before the move.
		type pointer struct {
			userID string
			seq    int64
		}
		var readers []pointer
		rows, err := t.QueryContext(ctx, `SELECT user_id, MAX(last_read_seq) FROM reads WHERE channel_id = ? AND (topic_id = '' OR topic_id = ?) GROUP BY user_id`,
			source.ID, thread.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p pointer
			if err := rows.Scan(&p.userID, &p.seq); err != nil {
				rows.Close()
				return err
			}
			readers = append(readers, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// The messages, each to the target's next number.
		seq := target.LastSeq
		newSeq := map[int64]int64{} // the source's numbers to the target's
		for i := range messages {
			message := &messages[i]
			seq++
			from := chatapi.MessageMove{FromChannelID: source.ID, FromTopicID: message.TopicID, FromSeq: message.Seq,
				ToChannelID: target.ID, ToTopicID: topic.ID, ToSeq: seq}
			newSeq[message.Seq] = seq
			if _, err := t.ExecContext(ctx, `UPDATE messages SET channel_id = ?, topic_id = ?, seq = ? WHERE id = ?`, target.ID, topic.ID, seq, message.ID); err != nil {
				return err
			}
			// Mentions of people who cannot see the target are dropped.
			if _, err := t.ExecContext(ctx, `UPDATE mentions SET channel_id = ?, topic_id = ?, seq = ? WHERE message_id = ?`, target.ID, topic.ID, seq, message.ID); err != nil {
				return err
			}
			if !target.Private {
				if _, err := t.ExecContext(ctx, `DELETE FROM mentions WHERE message_id = ? AND user_id IN (SELECT id FROM users WHERE role = 'guest') AND user_id NOT IN (SELECT user_id FROM members WHERE channel_id = ?)`,
					message.ID, target.ID); err != nil {
					return err
				}
			} else if _, err := t.ExecContext(ctx, `DELETE FROM mentions WHERE message_id = ? AND user_id NOT IN (SELECT user_id FROM members WHERE channel_id = ?)`,
				message.ID, target.ID); err != nil {
				return err
			}
			if _, err := t.ExecContext(ctx, `UPDATE files SET channel_id = ? WHERE id IN (SELECT file_id FROM message_files WHERE message_id = ?)`, target.ID, message.ID); err != nil {
				return err
			}
			gone := chatapi.Message{ID: message.ID, ChannelID: source.ID, TopicID: message.TopicID, Seq: message.Seq, AuthorID: message.AuthorID, Created: message.Created}
			if err := t.emit(ctx, audience{channelID: source.ID}, chatapi.Event{Kind: chatapi.MessageMovedOut, Message: &gone, Move: &from}); err != nil {
				return err
			}
			moved, err := messageByID(ctx, t, message.ID)
			if err != nil {
				return err
			}
			if err := withReactions(ctx, t, []*chatapi.Message{&moved}); err != nil {
				return err
			}
			if err := withFiles(ctx, t, []*chatapi.Message{&moved}); err != nil {
				return err
			}
			if err := t.emit(ctx, audience{channelID: target.ID}, chatapi.Event{Kind: chatapi.MessageMoved, Message: &moved, Move: &from}); err != nil {
				return err
			}
		}
		if _, err := t.ExecContext(ctx, `UPDATE channels SET last_seq = ? WHERE id = ?`, seq, target.ID); err != nil {
			return err
		}
		topic.LastSeq, topic.Replies, topic.LastActive = seq, len(messages), t.now
		if _, err := t.ExecContext(ctx, `UPDATE topics SET last_seq = ?, replies = ?, last_active = ? WHERE id = ?`, seq, len(messages), millis(t.now), topic.ID); err != nil {
			return err
		}
		if err := t.emit(ctx, audience{channelID: target.ID}, chatapi.Event{Kind: chatapi.TopicUpdated, Topic: &topic}); err != nil {
			return err
		}

		// The read state: as far as each reader had read, in the topic.
		for _, reader := range readers {
			var through int64
			for _, message := range messages {
				if message.Seq <= reader.seq {
					through = max(through, newSeq[message.Seq])
				}
			}
			if through == 0 {
				continue
			}
			if err := t.moveRead(ctx, reader.userID, target.ID, topic.ID, through); err != nil {
				return err
			}
			read := chatapi.ReadState{ChannelID: target.ID, TopicID: topic.ID, LastReadSeq: through}
			if err := t.emit(ctx, audience{userID: reader.userID}, chatapi.Event{Kind: chatapi.ReadMoved, Read: &read}); err != nil {
				return err
			}
		}

		// The thread is gone from the source.
		if hasThread {
			if _, err := t.ExecContext(ctx, `DELETE FROM reads WHERE channel_id = ? AND topic_id = ?`, source.ID, thread.ID); err != nil {
				return err
			}
			if _, err := t.ExecContext(ctx, `DELETE FROM topics WHERE id = ?`, thread.ID); err != nil {
				return err
			}
			if err := t.emit(ctx, audience{channelID: source.ID}, chatapi.Event{Kind: chatapi.TopicDeleted, Topic: &thread}); err != nil {
				return err
			}
		}
		// The new channel told with its last message.
		if target, err = channelByID(ctx, t, target.ID); err != nil {
			return err
		}
		if target.Members, err = membersOf(ctx, t, target.ID); err != nil {
			return err
		}
		return t.emit(ctx, channelAudience(target), chatapi.Event{Kind: chatapi.ChannelUpdated, Channel: &target})
	})
	return topic, err
}

// dropIfEmpty removes a topic (or a thread) that holds nothing but
// tombstones any more, and tells the channel (TopicDeleted). Its
// tombstones stay, outside any topic, for the sequence; what mapped a
// platform's post to it is forgotten (a later comment makes a new topic).
func (thisRef *tx) dropIfEmpty(ctx context.Context, topicID string) (bool, error) {
	if topicID == "" {
		return false, nil
	}
	var left int
	if err := thisRef.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE topic_id = ? AND deleted = 0`, topicID).Scan(&left); err != nil {
		return false, err
	}
	if left > 0 {
		return false, nil
	}
	topic, err := topicByID(ctx, thisRef, topicID)
	if err != nil {
		return false, err
	}
	for _, statement := range []string{
		`UPDATE messages SET topic_id = NULL WHERE topic_id = ?`,
		`DELETE FROM reads WHERE topic_id = ?`,
		`UPDATE mentions SET topic_id = '' WHERE topic_id = ?`,
		`UPDATE external_refs SET topic_id = '' WHERE topic_id = ?`,
		`DELETE FROM topics WHERE id = ?`,
	} {
		if _, err := thisRef.ExecContext(ctx, statement, topicID); err != nil {
			return false, err
		}
	}
	return true, thisRef.emit(ctx, audience{channelID: topic.ChannelID}, chatapi.Event{Kind: chatapi.TopicDeleted, Topic: &topic})
}

// MessageAt returns the message of a channel (by name) at a sequence
// number, for the command line.
func (thisRef *Core) MessageAt(ctx context.Context, channelName string, seq int64) (chatapi.Message, error) {
	channel, err := thisRef.ChannelNamed(ctx, channelName)
	if err != nil {
		return chatapi.Message{}, err
	}
	message, err := scanMessage(thisRef.db.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE channel_id = ? AND seq = ?`, channel.ID, seq))
	return message, notFound(err, "message")
}
