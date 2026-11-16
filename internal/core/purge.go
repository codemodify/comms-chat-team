package core

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
)

// Deleting a channel or a topic for good (the owner, 2026-11-16), beside
// archiving: every row that held its content goes in one transaction (the
// messages, so their search entries by the index's triggers; their edits,
// reactions, mentions, files' rows, the topics, the read state, the
// members, the notification levels, and the kept events that told any of
// it), then the files' bytes that no other file shares are removed from
// the blob store. An audit entry stays: who, the kind and the ID, when.
// A bridged channel is refused until its bridge is removed (RemoveBridge):
// its platform's posts and its queue are the bridge's to drop.

// DefaultChannel is the channel never deleted: the one an org starts in.
const DefaultChannel = "general"

// DeleteChannel deletes a channel and all it held; its creator or an
// admin, with reauth (the server's command line needs none).
func (thisRef *Core) DeleteChannel(ctx context.Context, actor Actor, del chatapi.ChannelDelete) error {
	var sums []string
	err := thisRef.update(ctx, func(t *tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		channel, err := channelByID(ctx, t, del.ID)
		if err != nil {
			return err
		}
		if ok, err := visible(ctx, t, channel, me); err != nil {
			return err
		} else if !ok {
			return notFound(sql.ErrNoRows, "channel")
		}
		if !me.Role.Admin() && channel.CreatedBy != me.ID {
			return forbidden("a channel is deleted by its creator or an admin")
		}
		switch {
		case strings.EqualFold(channel.Name, DefaultChannel):
			return invalid("#%s is the org's default channel: archive it instead", channel.Name)
		case channel.Direct:
			return invalid("a direct conversation is its people's: it is not deleted")
		case channel.Bridge != "":
			return invalid("#%s is bridged: remove its bridge first", channel.Name)
		}
		if err := thisRef.mustReauth(actor, del.Reauth); err != nil {
			return err
		}
		members, err := membersOf(ctx, t, channel.ID)
		if err != nil {
			return err
		}
		if sums, err = t.purgeMessages(ctx, `channel_id = ?`, channel.ID); err != nil {
			return err
		}
		// Files uploaded to it and never attached go too.
		unattached, err := t.purgeFiles(ctx, `SELECT id FROM files WHERE channel_id = ?`, channel.ID)
		if err != nil {
			return err
		}
		sums = append(sums, unattached...)
		for _, statement := range []string{
			`DELETE FROM topics WHERE channel_id = ?`,
			`DELETE FROM reads WHERE channel_id = ?`,
			`DELETE FROM mentions WHERE channel_id = ?`,
			`DELETE FROM notify_levels WHERE channel_id = ?`,
			`DELETE FROM members WHERE channel_id = ?`,
			`DELETE FROM events WHERE channel_id = ?`,
			`DELETE FROM channels WHERE id = ?`,
		} {
			if _, err := t.ExecContext(ctx, statement, channel.ID); err != nil {
				return err
			}
		}
		if err := t.audit(ctx, actor, "channel.delete", channel.ID); err != nil {
			return err
		}
		// Told by its ID alone: everyone who saw it (a private one's
		// members only), so their clients drop it at once.
		gone := chatapi.Channel{ID: channel.ID}
		event := chatapi.Event{Kind: chatapi.ChannelDeleted, Channel: &gone}
		if !channel.Private {
			if err := t.emit(ctx, audience{guests: false}, event); err != nil {
				return err
			}
		}
		for _, id := range members {
			if user, err := userByID(ctx, t, id); err == nil && (channel.Private || user.Role == chatapi.RoleGuest) {
				if err := t.emit(ctx, audience{userID: id}, event); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil {
		thisRef.removeBlobs(context.WithoutCancel(ctx), sums)
	}
	return err
}

// DeleteTopic deletes a topic and its messages (a thread: its replies; the
// message it started stays); its starter, the channel's creator or an
// admin.
func (thisRef *Core) DeleteTopic(ctx context.Context, actor Actor, topicID string) error {
	var sums []string
	err := thisRef.update(ctx, func(t *tx) error {
		me, err := userByID(ctx, t, actor.UserID)
		if err != nil {
			return err
		}
		topic, err := topicByID(ctx, t, topicID)
		if err != nil {
			return err
		}
		if err := mustSee(ctx, t, actor, topic.ChannelID); err != nil {
			return err
		}
		channel, err := channelByID(ctx, t, topic.ChannelID)
		if err != nil {
			return err
		}
		if !me.Role.Admin() && topic.CreatedBy != me.ID && channel.CreatedBy != me.ID {
			return forbidden("a topic is deleted by its starter, the channel's creator or an admin")
		}
		if channel.Bridge != "" {
			return invalid("#%s is bridged: its topics are its platform's posts", channel.Name)
		}
		if sums, err = t.purgeMessages(ctx, `topic_id = ?`, topic.ID); err != nil {
			return err
		}
		for _, statement := range []string{
			`DELETE FROM reads WHERE topic_id = ?`,
			`DELETE FROM mentions WHERE topic_id = ?`,
			`DELETE FROM topics WHERE id = ?`,
		} {
			if _, err := t.ExecContext(ctx, statement, topic.ID); err != nil {
				return err
			}
		}
		// The kept events that told its messages, or it.
		if _, err := t.ExecContext(ctx, `
DELETE FROM events WHERE channel_id = ? AND (json_extract(CAST(payload AS TEXT), '$.message.topicId') = ? OR json_extract(CAST(payload AS TEXT), '$.topic.id') = ?)`,
			topic.ChannelID, topic.ID, topic.ID); err != nil {
			return err
		}
		if err := t.audit(ctx, actor, "topic.delete", topic.ID); err != nil {
			return err
		}
		gone := chatapi.Topic{ID: topic.ID, ChannelID: topic.ChannelID, RootID: topic.RootID}
		return t.emit(ctx, audience{channelID: topic.ChannelID}, chatapi.Event{Kind: chatapi.TopicDeleted, Topic: &gone})
	})
	if err == nil {
		thisRef.removeBlobs(context.WithoutCancel(ctx), sums)
	}
	return err
}

// purgeMessages deletes the messages where (a condition on messages, one
// argument) holds, and every row hanging on them; it returns the files'
// sums they held, for removeBlobs.
func (thisRef *tx) purgeMessages(ctx context.Context, where string, arg string) ([]string, error) {
	sums, err := thisRef.purgeFiles(ctx, `SELECT mf.file_id FROM message_files mf JOIN messages m ON m.id = mf.message_id WHERE m.`+where, arg)
	if err != nil {
		return nil, err
	}
	for _, table := range []string{"message_files", "reactions", "revisions", "mentions"} {
		if _, err := thisRef.ExecContext(ctx, `DELETE FROM `+table+` WHERE message_id IN (SELECT id FROM messages WHERE `+where+`)`, arg); err != nil {
			return nil, err
		}
	}
	// The search index's entries go by its delete trigger.
	_, err = thisRef.ExecContext(ctx, `DELETE FROM messages WHERE `+where, arg)
	return sums, err
}

// purgeFiles deletes the files the query names (one argument), their
// attachments with them, and returns their sums.
func (thisRef *tx) purgeFiles(ctx context.Context, query string, arg string) ([]string, error) {
	rows, err := thisRef.QueryContext(ctx, `SELECT id, sha256 FROM files WHERE id IN (`+query+`)`, arg)
	if err != nil {
		return nil, err
	}
	var ids, sums []string
	for rows.Next() {
		var id, sum string
		if err := rows.Scan(&id, &sum); err != nil {
			rows.Close()
			return nil, err
		}
		ids, sums = append(ids, id), append(sums, sum)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := thisRef.ExecContext(ctx, `DELETE FROM message_files WHERE file_id = ?`, id); err != nil {
			return nil, err
		}
		if _, err := thisRef.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, id); err != nil {
			return nil, err
		}
	}
	return sums, nil
}

// removeBlobs removes from the blob store the bytes of sums no file row
// names any more (files with the same bytes share them).
func (thisRef *Core) removeBlobs(ctx context.Context, sums []string) {
	if thisRef.blobs == nil {
		return
	}
	for _, sum := range sums {
		var left int
		if err := thisRef.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE sha256 = ?`, sum).Scan(&left); err != nil || left > 0 {
			continue
		}
		thisRef.blobs.Remove(ctx, blobName(sum))
	}
}

// audit keeps who did what, when: the kind and the ID, never content.
func (thisRef *tx) audit(ctx context.Context, actor Actor, action, targetID string) error {
	device := actor.DeviceID
	if actor.Local {
		device = "command line"
	}
	_, err := thisRef.ExecContext(ctx, `INSERT INTO audit (at, user_id, device_id, action, target_id) VALUES (?, ?, ?, ?, ?)`,
		millis(thisRef.now), actor.UserID, device, action, targetID)
	return err
}

// AuditEntry is an entry of the audit: who (user, device), what (action,
// target's ID), when.
type AuditEntry struct {
	At       time.Time
	UserID   string
	DeviceID string
	Action   string
	TargetID string
}

// Audit returns the audit's entries, the newest first, at most limit.
func (thisRef *Core) Audit(ctx context.Context, limit int) ([]AuditEntry, error) {
	var entries []AuditEntry
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		rows, err := t.QueryContext(ctx, `SELECT at, user_id, device_id, action, target_id FROM audit ORDER BY id DESC LIMIT ?`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry AuditEntry
			var at int64
			if err := rows.Scan(&at, &entry.UserID, &entry.DeviceID, &entry.Action, &entry.TargetID); err != nil {
				return err
			}
			entry.At = fromMillis(at)
			entries = append(entries, entry)
		}
		return rows.Err()
	})
	return entries, err
}

// TopicNamed returns a channel's topic (by the channel's name) of a title,
// for the command line.
func (thisRef *Core) TopicNamed(ctx context.Context, channelName, title string) (chatapi.Topic, error) {
	channel, err := thisRef.ChannelNamed(ctx, channelName)
	if err != nil {
		return chatapi.Topic{}, err
	}
	topic, err := scanTopic(thisRef.db.QueryRowContext(ctx, `SELECT `+topicColumns+` FROM topics WHERE channel_id = ? AND title = ? COLLATE NOCASE`, channel.ID, title))
	return topic, notFound(err, "topic "+title)
}
