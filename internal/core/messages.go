package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// MaxText bounds a message's text, in characters.
const MaxText = 10000

// Send posts a message. Sent again with the same ClientMsgID from the same
// device, it returns the message already posted and changes nothing.
func (thisRef *Core) Send(ctx context.Context, actor Actor, out chatapi.Outgoing) (chatapi.Message, error) {
	if strings.TrimSpace(out.Text) == "" && len(out.Files) == 0 || utf8.RuneCountInString(out.Text) > MaxText {
		return chatapi.Message{}, invalid("a message has 1 to %d characters, or files", MaxText)
	}
	if out.ClientMsgID == "" || len(out.ClientMsgID) > 100 {
		return chatapi.Message{}, invalid("a message needs a client message ID of up to 100 bytes")
	}
	var message chatapi.Message
	err := thisRef.update(ctx, func(t *tx) error {
		existing, err := scanMessage(t.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE device_id = ? AND client_msg_id = ?`,
			actor.DeviceID, out.ClientMsgID))
		if err == nil {
			message = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		channel, err := channelByID(ctx, t, out.ChannelID)
		if err != nil {
			return err
		}
		if member, err := isMember(ctx, t, channel.ID, actor.UserID); err != nil {
			return err
		} else if !member {
			return forbidden("only the channel's members may post to it")
		}
		if channel.Archived {
			return chatapi.ErrArchived
		}
		topic, err := t.topicFor(ctx, actor, channel, out)
		if err != nil {
			return err
		}
		message = chatapi.Message{
			ID: newID(), ChannelID: channel.ID, TopicID: topic.ID, Seq: channel.LastSeq + 1, AuthorID: actor.UserID,
			Text: out.Text, Created: t.now, ClientMsgID: out.ClientMsgID,
		}
		if _, err := t.ExecContext(ctx, `UPDATE channels SET last_seq = ? WHERE id = ?`, message.Seq, channel.ID); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `
INSERT INTO messages (id, channel_id, topic_id, seq, author_id, device_id, client_msg_id, text, created) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			message.ID, message.ChannelID, nullString(message.TopicID), message.Seq, message.AuthorID, actor.DeviceID,
			message.ClientMsgID, message.Text, millis(t.now)); err != nil {
			return err
		}
		if topic.ID != "" {
			if _, err := t.ExecContext(ctx, `UPDATE topics SET last_seq = ?, replies = replies + 1, last_active = ? WHERE id = ?`,
				message.Seq, millis(t.now), topic.ID); err != nil {
				return err
			}
		}
		if err := t.recordMentions(ctx, &message); err != nil {
			return err
		}
		if err := t.attachFiles(ctx, actor, &message, out.Files); err != nil {
			return err
		}
		// In a bridged channel, a public message goes to the platform; an
		// agent's waits for a person to approve it.
		if channel.Bridge != "" && (out.Public == nil && channel.BridgePublic || out.Public != nil && *out.Public) {
			author, err := userByID(ctx, t, actor.UserID)
			if err != nil {
				return err
			}
			if err := t.goPublic(ctx, channel, &message, author.Role == chatapi.RoleBot); err != nil {
				return err
			}
		}
		// What one writes, one has read.
		if err := t.moveRead(ctx, actor.UserID, channel.ID, "", message.Seq); err != nil {
			return err
		}
		if topic.ID != "" {
			if err := t.moveRead(ctx, actor.UserID, channel.ID, topic.ID, message.Seq); err != nil {
				return err
			}
		}
		return t.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.MessagePosted, Message: &message})
	})
	return message, err
}

// goPublic sends a message to its channel's platform or, held, keeps it
// awaiting a person's approval.
func (thisRef *tx) goPublic(ctx context.Context, channel chatapi.Channel, message *chatapi.Message, held bool) error {
	message.Public, message.AwaitingApproval = !held, held
	if _, err := thisRef.ExecContext(ctx, `UPDATE messages SET public = ?, awaiting_approval = ? WHERE id = ?`,
		message.Public, message.AwaitingApproval, message.ID); err != nil {
		return err
	}
	if held {
		return nil
	}
	return thisRef.queueOutbound(ctx, channel, *message)
}

// Approve sends an agent's message awaiting approval to its channel's
// platform: any member of the channel but a guest or an agent may.
func (thisRef *Core) Approve(ctx context.Context, actor Actor, messageID string) (chatapi.Message, error) {
	var message chatapi.Message
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		if message, err = messageByID(ctx, t, messageID); err != nil {
			return err
		}
		if err := mustSee(ctx, t, actor, message.ChannelID); err != nil {
			return err
		}
		if !message.AwaitingApproval || message.Deleted {
			return invalid("the message awaits no approval")
		}
		approver, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		if member, err := isMember(ctx, t, message.ChannelID, actor.UserID); err != nil {
			return err
		} else if !member || approver.Role == chatapi.RoleGuest || approver.Role == chatapi.RoleBot {
			return forbidden("a person in the channel, not a guest, approves an agent's message")
		}
		channel, err := channelByID(ctx, t, message.ChannelID)
		if err != nil {
			return err
		}
		if err := t.goPublic(ctx, channel, &message, false); err != nil {
			return err
		}
		if err := withReactions(ctx, t, []*chatapi.Message{&message}); err != nil {
			return err
		}
		if err := withFiles(ctx, t, []*chatapi.Message{&message}); err != nil {
			return err
		}
		return t.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageEdited, Message: &message})
	})
	return message, err
}

// topicFor finds, or makes, the topic an outgoing message goes to; the
// zero Topic for a message outside any.
func (thisRef *tx) topicFor(ctx context.Context, actor Actor, channel chatapi.Channel, out chatapi.Outgoing) (chatapi.Topic, error) {
	given := 0
	for _, set := range []bool{out.TopicID != "", out.TopicTitle != "", out.ThreadOf != ""} {
		if set {
			given++
		}
	}
	if given > 1 {
		return chatapi.Topic{}, invalid("give one of a topic's ID, a topic's title, or the message a thread is of")
	}
	switch {
	case out.TopicID != "":
		topic, err := topicByID(ctx, thisRef, out.TopicID)
		if err != nil {
			return topic, err
		}
		if topic.ChannelID != channel.ID {
			return chatapi.Topic{}, notFound(sql.ErrNoRows, "topic in this channel")
		}
		return topic, nil

	case out.TopicTitle != "":
		title := strings.TrimSpace(out.TopicTitle)
		if err := validTitle(title); err != nil {
			return chatapi.Topic{}, err
		}
		topic, err := scanTopic(thisRef.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE channel_id = ? AND title = ? COLLATE NOCASE AND root_id IS NULL`,
			channel.ID, title))
		if err == nil {
			return topic, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return topic, err
		}
		return thisRef.makeTopic(ctx, actor, channel, title, "")

	case out.ThreadOf != "":
		root, err := messageByID(ctx, thisRef, out.ThreadOf)
		if err != nil {
			return chatapi.Topic{}, err
		}
		if root.ChannelID != channel.ID {
			return chatapi.Topic{}, notFound(sql.ErrNoRows, "message in this channel")
		}
		if root.TopicID != "" {
			// A reply to a message in a topic stays in that topic.
			return topicByID(ctx, thisRef, root.TopicID)
		}
		topic, err := scanTopic(thisRef.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE root_id = ?`, root.ID))
		if err == nil {
			return topic, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return topic, err
		}
		return thisRef.makeTopic(ctx, actor, channel, excerpt(root.Text, 60), root.ID)
	}
	if channel.Topics == chatapi.TopicsRequired {
		return chatapi.Topic{}, chatapi.ErrTopicRequired
	}
	return chatapi.Topic{}, nil
}

func (thisRef *tx) makeTopic(ctx context.Context, actor Actor, channel chatapi.Channel, title, rootID string) (chatapi.Topic, error) {
	topic := chatapi.Topic{
		ID: newID(), ChannelID: channel.ID, Title: title, RootID: rootID, CreatedBy: actor.UserID,
		Created: thisRef.now, LastActive: thisRef.now,
	}
	if _, err := thisRef.ExecContext(ctx, `
INSERT INTO topics (id, channel_id, title, root_id, created_by, created, last_active) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		topic.ID, topic.ChannelID, topic.Title, nullString(topic.RootID), topic.CreatedBy, millis(thisRef.now), millis(thisRef.now)); err != nil {
		return topic, err
	}
	return topic, thisRef.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.TopicCreated, Topic: &topic})
}

// Edit changes a message's text, keeping the text before; its author only,
// within the org's edit limit.
func (thisRef *Core) Edit(ctx context.Context, actor Actor, edit chatapi.MessageEdit) (chatapi.Message, error) {
	if strings.TrimSpace(edit.Text) == "" || utf8.RuneCountInString(edit.Text) > MaxText {
		return chatapi.Message{}, invalid("a message has 1 to %d characters", MaxText)
	}
	var message chatapi.Message
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		if message, err = messageByID(ctx, t, edit.ID); err != nil {
			return err
		}
		if message.AuthorID != actor.UserID {
			return forbidden("only its author may edit a message")
		}
		if message.Deleted {
			return notFound(sql.ErrNoRows, "message")
		}
		org, err := orgOf(ctx, t)
		if err != nil {
			return err
		}
		if org.EditLimit > 0 && t.now.Sub(message.Created) > org.EditLimit {
			return chatapi.ErrTooLate
		}
		if channel, err := channelByID(ctx, t, message.ChannelID); err != nil {
			return err
		} else if channel.Archived {
			return chatapi.ErrArchived
		}
		if edit.Text == message.Text {
			return nil
		}
		if _, err := t.ExecContext(ctx, `INSERT INTO revisions (message_id, text, replaced) VALUES (?, ?, ?)`, message.ID, message.Text, millis(t.now)); err != nil {
			return err
		}
		edited := t.now
		message.Text, message.Edited = edit.Text, &edited
		if _, err := t.ExecContext(ctx, `UPDATE messages SET text = ?, edited = ? WHERE id = ?`, message.Text, millis(edited), message.ID); err != nil {
			return err
		}
		if err := t.recordMentions(ctx, &message); err != nil {
			return err
		}
		if err := withReactions(ctx, t, []*chatapi.Message{&message}); err != nil {
			return err
		}
		return t.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageEdited, Message: &message})
	})
	return message, err
}

// Delete leaves a tombstone in a message's place: its text and its edits'
// texts are gone. Its author, within the org's delete limit, or an admin.
func (thisRef *Core) Delete(ctx context.Context, actor Actor, messageID string) error {
	return thisRef.update(ctx, func(t *tx) error {
		message, err := messageByID(ctx, t, messageID)
		if err != nil {
			return err
		}
		if message.Deleted {
			return nil
		}
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		if !user.Role.Admin() {
			if message.AuthorID != user.ID {
				return forbidden("only its author or an admin may delete a message")
			}
			org, err := orgOf(ctx, t)
			if err != nil {
				return err
			}
			if org.DeleteLimit > 0 && t.now.Sub(message.Created) > org.DeleteLimit {
				return chatapi.ErrTooLate
			}
		}
		if _, err := t.ExecContext(ctx, `UPDATE messages SET text = '', deleted = 1 WHERE id = ?`, message.ID); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `DELETE FROM revisions WHERE message_id = ?`, message.ID); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `DELETE FROM mentions WHERE message_id = ?`, message.ID); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `DELETE FROM reactions WHERE message_id = ?`, message.ID); err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `UPDATE messages SET mentions = '' WHERE id = ?`, message.ID); err != nil {
			return err
		}
		// The event carries no content: only what identifies the message,
		// and the thread it started while that has replies (a UI keeps a
		// stub for it; else it shows nothing of the message).
		tombstone := chatapi.Message{ID: message.ID, ChannelID: message.ChannelID, TopicID: message.TopicID, Seq: message.Seq,
			AuthorID: message.AuthorID, Created: message.Created, Deleted: true}
		event := chatapi.Event{Kind: chatapi.MessageDeleted, Message: &tombstone}
		thread, err := scanTopic(t.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE root_id = ?`, message.ID))
		hasThread := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if hasThread {
			var left int
			if err := t.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE topic_id = ? AND deleted = 0`, thread.ID).Scan(&left); err != nil {
				return err
			}
			if left > 0 {
				event.Topic = &thread
			}
		}
		if err := t.emit(ctx, audience{channelID: message.ChannelID}, event); err != nil {
			return err
		}
		// A topic, or a thread, left with tombstones only goes.
		if _, err := t.dropIfEmpty(ctx, message.TopicID); err != nil {
			return err
		}
		if hasThread && event.Topic == nil {
			if _, err := t.dropIfEmpty(ctx, thread.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// History returns a page of a channel's messages, or a topic's, the
// oldest first.
func (thisRef *Core) History(ctx context.Context, actor Actor, query chatapi.HistoryQuery) (chatapi.HistoryPage, error) {
	if query.BeforeSeq > 0 && query.AfterSeq > 0 {
		return chatapi.HistoryPage{}, invalid("page before a message or after one, not both")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	var page chatapi.HistoryPage
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustSee(ctx, t, actor, query.ChannelID); err != nil {
			return err
		}
		where, args := `channel_id = ?`, []any{query.ChannelID}
		if query.TopicID != "" {
			where, args = `topic_id = ? AND channel_id = ?`, []any{query.TopicID, query.ChannelID}
		}
		var order string
		switch {
		case query.AfterSeq > 0:
			where, args, order = where+` AND seq > ?`, append(args, query.AfterSeq), `ASC`
		case query.BeforeSeq > 0:
			where, args, order = where+` AND seq < ?`, append(args, query.BeforeSeq), `DESC`
		default:
			order = `DESC`
		}
		rows, err := t.QueryContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE `+where+` ORDER BY seq `+order+` LIMIT ?`, append(args, limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			message, err := scanMessage(rows)
			if err != nil {
				return err
			}
			page.Messages = append(page.Messages, message)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(page.Messages) > limit {
			page.Messages, page.More = page.Messages[:limit], true
		}
		pointers := make([]*chatapi.Message, len(page.Messages))
		for i := range page.Messages {
			pointers[i] = &page.Messages[i]
		}
		if err := withReactions(ctx, t, pointers); err != nil {
			return err
		}
		if err := withFiles(ctx, t, pointers); err != nil {
			return err
		}
		if order == `DESC` {
			for i, j := 0, len(page.Messages)-1; i < j; i, j = i+1, j-1 {
				page.Messages[i], page.Messages[j] = page.Messages[j], page.Messages[i]
			}
		}
		return nil
	})
	return page, err
}

// EditHistory returns a message's texts before its edits, the oldest
// first.
func (thisRef *Core) EditHistory(ctx context.Context, actor Actor, messageID string) ([]chatapi.Revision, error) {
	var revisions []chatapi.Revision
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		message, err := messageByID(ctx, t, messageID)
		if err != nil {
			return err
		}
		if err := mustSee(ctx, t, actor, message.ChannelID); err != nil {
			return err
		}
		rows, err := t.QueryContext(ctx, `SELECT text, replaced FROM revisions WHERE message_id = ? ORDER BY replaced`, messageID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var revision chatapi.Revision
			var replaced int64
			if err := rows.Scan(&revision.Text, &replaced); err != nil {
				return err
			}
			revision.Replaced = fromMillis(replaced)
			revisions = append(revisions, revision)
		}
		return rows.Err()
	})
	return revisions, err
}

// Topics returns a channel's topics, the most recently active first.
func (thisRef *Core) Topics(ctx context.Context, actor Actor, query chatapi.TopicQuery) ([]chatapi.Topic, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 1000)
	var topics []chatapi.Topic
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustSee(ctx, t, actor, query.ChannelID); err != nil {
			return err
		}
		rows, err := t.QueryContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE channel_id = ? ORDER BY last_seq DESC, created DESC LIMIT ?`,
			query.ChannelID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			topic, err := scanTopic(rows)
			if err != nil {
				return err
			}
			topics = append(topics, topic)
		}
		return rows.Err()
	})
	return topics, err
}

// UpdateTopic renames, resolves or reopens a topic: any member of its
// channel but a guest.
func (thisRef *Core) UpdateTopic(ctx context.Context, actor Actor, update chatapi.TopicUpdate) (chatapi.Topic, error) {
	var topic chatapi.Topic
	err := thisRef.update(ctx, func(t *tx) error {
		var err error
		if topic, err = topicByID(ctx, t, update.ID); err != nil {
			return err
		}
		user, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		member, err := isMember(ctx, t, topic.ChannelID, user.ID)
		if err != nil {
			return err
		}
		if !member || user.Role == chatapi.RoleGuest {
			return forbidden("only the channel's members may change its topics")
		}
		if update.Title != nil {
			topic.Title = strings.TrimSpace(*update.Title)
			if err := validTitle(topic.Title); err != nil {
				return err
			}
		}
		if update.Resolved != nil {
			topic.Resolved = *update.Resolved
		}
		if _, err := t.ExecContext(ctx, `UPDATE topics SET title = ?, resolved = ? WHERE id = ?`, topic.Title, topic.Resolved, topic.ID); err != nil {
			if isUnique(err) {
				return invalid("the channel has a topic titled %q", topic.Title)
			}
			return err
		}
		return t.emit(ctx, audience{channelID: topic.ChannelID}, chatapi.Event{Kind: chatapi.TopicUpdated, Topic: &topic})
	})
	return topic, err
}

// MarkRead moves the actor's read pointer in a channel, or a topic,
// forward; never back. The actor's devices are told.
func (thisRef *Core) MarkRead(ctx context.Context, actor Actor, mark chatapi.ReadMark) error {
	return thisRef.update(ctx, func(t *tx) error {
		if err := mustSee(ctx, t, actor, mark.ChannelID); err != nil {
			return err
		}
		if mark.TopicID != "" {
			topic, err := topicByID(ctx, t, mark.TopicID)
			if err != nil {
				return err
			}
			if topic.ChannelID != mark.ChannelID {
				return notFound(sql.ErrNoRows, "topic in this channel")
			}
		}
		var last int64
		if err := t.QueryRowContext(ctx, `SELECT last_seq FROM channels WHERE id = ?`, mark.ChannelID).Scan(&last); err != nil {
			return err
		}
		seq := min(mark.Seq, last)
		var before int64
		err := t.QueryRowContext(ctx, `SELECT last_read_seq FROM reads WHERE user_id = ? AND channel_id = ? AND topic_id = ?`,
			actor.UserID, mark.ChannelID, mark.TopicID).Scan(&before)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if seq <= before {
			return nil
		}
		if err := t.moveRead(ctx, actor.UserID, mark.ChannelID, mark.TopicID, seq); err != nil {
			return err
		}
		if err := t.emit(ctx, audience{userID: actor.UserID}, chatapi.Event{Kind: chatapi.ReadMoved,
			Read: &chatapi.ReadState{ChannelID: mark.ChannelID, TopicID: mark.TopicID, LastReadSeq: seq}}); err != nil {
			return err
		}
		return t.tellReceipt(ctx, chatapi.Receipt{UserID: actor.UserID, ChannelID: mark.ChannelID, TopicID: mark.TopicID, Seq: seq})
	})
}

// moveRead moves a read pointer forward to seq, never back.
func (thisRef *tx) moveRead(ctx context.Context, userID, channelID, topicID string, seq int64) error {
	_, err := thisRef.ExecContext(ctx, `
INSERT INTO reads (user_id, channel_id, topic_id, last_read_seq) VALUES (?, ?, ?, ?)
ON CONFLICT (user_id, channel_id, topic_id) DO UPDATE SET last_read_seq = MAX(last_read_seq, excluded.last_read_seq)`,
		userID, channelID, topicID, seq)
	return err
}

func readsOf(ctx context.Context, q querier, userID string) ([]chatapi.ReadState, error) {
	rows, err := q.QueryContext(ctx, `SELECT channel_id, topic_id, last_read_seq FROM reads WHERE user_id = ? ORDER BY channel_id, topic_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reads []chatapi.ReadState
	for rows.Next() {
		var read chatapi.ReadState
		if err := rows.Scan(&read.ChannelID, &read.TopicID, &read.LastReadSeq); err != nil {
			return nil, err
		}
		reads = append(reads, read)
	}
	return reads, rows.Err()
}

// mustSee fails unless the actor sees the channel.
func mustSee(ctx context.Context, q querier, actor Actor, channelID string) error {
	user, err := userByID(ctx, q, actor.UserID)
	if err != nil {
		return err
	}
	channel, err := channelByID(ctx, q, channelID)
	if err != nil {
		return err
	}
	ok, err := visible(ctx, q, channel, user)
	if err != nil {
		return err
	}
	if !ok {
		// Not told apart from a channel that does not exist.
		return notFound(sql.ErrNoRows, "channel")
	}
	return nil
}

const messageColumns = `id, channel_id, COALESCE(topic_id, ''), seq, author_id, client_msg_id, text, created, edited, deleted, mentions, public, external_url, awaiting_approval`

func scanMessage(row interface{ Scan(...any) error }) (chatapi.Message, error) {
	var message chatapi.Message
	var created int64
	var edited sql.NullInt64
	var mentions string
	err := row.Scan(&message.ID, &message.ChannelID, &message.TopicID, &message.Seq, &message.AuthorID, &message.ClientMsgID,
		&message.Text, &created, &edited, &message.Deleted, &mentions, &message.Public, &message.ExternalURL, &message.AwaitingApproval)
	message.Created = fromMillis(created)
	message.Edited = fromNullMillis(edited)
	if mentions != "" {
		message.Mentions = strings.Split(mentions, ",")
	}
	return message, err
}

func messageByID(ctx context.Context, q querier, id string) (chatapi.Message, error) {
	message, err := scanMessage(q.QueryRowContext(ctx, `SELECT `+messageColumns+` FROM messages WHERE id = ?`, id))
	return message, notFound(err, "message")
}

const topicColumns = `id, channel_id, title, COALESCE(root_id, ''), resolved, created_by, created, last_seq, replies, last_active`

func scanTopic(row interface{ Scan(...any) error }) (chatapi.Topic, error) {
	var topic chatapi.Topic
	var created, active int64
	err := row.Scan(&topic.ID, &topic.ChannelID, &topic.Title, &topic.RootID, &topic.Resolved, &topic.CreatedBy, &created,
		&topic.LastSeq, &topic.Replies, &active)
	topic.Created, topic.LastActive = fromMillis(created), fromMillis(active)
	return topic, err
}

func topicByID(ctx context.Context, q querier, id string) (chatapi.Topic, error) {
	topic, err := scanTopic(q.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE id = ?`, id))
	return topic, notFound(err, "topic")
}

// validTitle: a topic's title, 1 to 120 characters, one line.
func validTitle(title string) error {
	if title == "" || utf8.RuneCountInString(title) > 120 || strings.ContainsAny(title, "\r\n") {
		return invalid("a topic's title has 1 to 120 characters, on one line")
	}
	return nil
}

// excerpt is text's first line, at most n characters, for a thread's
// title.
func excerpt(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	if utf8.RuneCountInString(line) > n {
		line = string([]rune(line)[:n-1]) + "…"
	}
	if line == "" {
		line = "thread"
	}
	return line
}
