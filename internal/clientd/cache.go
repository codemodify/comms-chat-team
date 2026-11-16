package clientd

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"goframework.io/app-spec/protocol"
	datasql "goframework.io/data-sql"
	_ "modernc.org/sqlite"
)

// cache is the client daemon's copy of what the server told it, the
// outbox and the drafts, and the log of updates the UIs follow, in
// SQLite. Each change and its update are recorded in one transaction.
//
// Messages are kept per channel from cached_from to the channel's newest:
// every message in that range is in the cache, so a page inside it is
// answered without the server. The range only exists for channels the
// user is a member of, whose every message the server's events tell.
type cache struct {
	db       *datasql.DB
	appended func(lastUpdateID int64)
	now      func() time.Time
}

const cacheSchema = `
CREATE TABLE IF NOT EXISTS meta (
	key    TEXT PRIMARY KEY,
	value  BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS users (
	id    TEXT PRIMARY KEY,
	data  BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS groups_ (
	id    TEXT PRIMARY KEY,
	data  BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS channels (
	id           TEXT PRIMARY KEY,
	data         BLOB NOT NULL,
	cached_from  INTEGER
);
CREATE TABLE IF NOT EXISTS reads (
	channel_id  TEXT NOT NULL,
	topic_id    TEXT NOT NULL,
	seq         INTEGER NOT NULL,
	PRIMARY KEY (channel_id, topic_id)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS topics (
	id          TEXT PRIMARY KEY,
	channel_id  TEXT NOT NULL,
	last_seq    INTEGER NOT NULL,
	data        BLOB NOT NULL
);
CREATE INDEX IF NOT EXISTS topics_channel ON topics(channel_id, last_seq DESC);
CREATE TABLE IF NOT EXISTS messages (
	id          TEXT PRIMARY KEY,
	channel_id  TEXT NOT NULL,
	topic_id    TEXT NOT NULL,
	seq         INTEGER NOT NULL,
	data        BLOB NOT NULL,
	UNIQUE (channel_id, seq)
);
CREATE INDEX IF NOT EXISTS messages_topic ON messages(topic_id, seq) WHERE topic_id != '';
CREATE TABLE IF NOT EXISTS outbox (
	seq            INTEGER PRIMARY KEY AUTOINCREMENT,
	client_msg_id  TEXT NOT NULL UNIQUE,
	channel_id     TEXT NOT NULL,
	state          TEXT NOT NULL,
	data           BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS drafts (
	channel_id  TEXT NOT NULL,
	topic_id    TEXT NOT NULL,
	data        BLOB NOT NULL,
	PRIMARY KEY (channel_id, topic_id)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS mentions (
	message_id  TEXT PRIMARY KEY,
	channel_id  TEXT NOT NULL,
	seq         INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS updates (
	id    INTEGER PRIMARY KEY AUTOINCREMENT,
	data  BLOB NOT NULL
);
`

// keptUpdates is how many updates the cache keeps for UIs that were away.
const keptUpdates = 10000

func openCache(path string, appended func(int64), now func() time.Time) (*cache, error) {
	address := "sqlite:" + path
	if path == ":memory:" {
		address = "sqlite::memory:"
	}
	db, err := datasql.Open(context.Background(), address, datasql.BusyTimeout(10*time.Second))
	if err != nil {
		return nil, err
	}
	// One version: a cache is the server's copy, made again when it must
	// change (a cache made before data-sql held the same tables).
	if _, err := db.Migrate(context.Background(), []datasql.Migration{{Version: 1, Name: "cache", SQL: cacheSchema}}); err != nil {
		db.Close()
		return nil, fmt.Errorf("clientd: the cache's schema: %w", err)
	}
	// The updates' log's identity, made with the cache: a cache made again
	// has another, and its UIs read the state again.
	var random [8]byte
	rand.Read(random[:])
	identity, _ := json.Marshal(hex.EncodeToString(random[:]))
	if _, err := db.ExecContext(context.Background(), `INSERT OR IGNORE INTO meta (key, value) VALUES ('updatesLog', ?)`, identity); err != nil {
		db.Close()
		return nil, err
	}
	if appended == nil {
		appended = func(int64) {}
	}
	if now == nil {
		now = time.Now
	}
	return &cache{db: db, appended: appended, now: now}, nil
}

func (thisRef *cache) close() error { return thisRef.db.Close() }

// wtx is a write transaction of the cache, and the updates it appends.
type wtx struct {
	context.Context
	*datasql.Tx
	now      time.Time
	appended int64
}

// update runs change in a write transaction, committed, and tells
// appended of the updates it appended. change runs again from the start
// when the database asks: it changes nothing but the cache.
func (thisRef *cache) update(parent context.Context, change func(c *wtx) error) error {
	return thisRef.db.Update(parent, func(_ context.Context, t *datasql.Tx) error {
		c := &wtx{Context: parent, Tx: t, now: thisRef.now().UTC()}
		if err := change(c); err != nil {
			return err
		}
		t.AfterCommit(func() {
			if c.appended > 0 {
				thisRef.appended(c.appended)
			}
		})
		return nil
	})
}

// tell appends an update for the UIs.
func (thisRef *wtx) tell(update clientapi.Update) error {
	update.ID, update.At = 0, thisRef.now
	data, err := json.Marshal(update)
	if err != nil {
		return err
	}
	result, err := thisRef.ExecContext(thisRef, `INSERT INTO updates (data) VALUES (?)`, data)
	if err != nil {
		return err
	}
	thisRef.appended, err = result.LastInsertId()
	return err
}

func (thisRef *wtx) put(table, id string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = thisRef.ExecContext(thisRef, `INSERT INTO `+table+` (id, data) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET data = excluded.data`, id, data)
	return err
}

func (thisRef *wtx) setMeta(key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = thisRef.ExecContext(thisRef, `INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, data)
	return err
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getMeta(c context.Context, q querier, key string, value any) (bool, error) {
	var data []byte
	err := q.QueryRowContext(c, `SELECT value FROM meta WHERE key = ?`, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, value)
}

// all reads every row's data of a query into a slice of T.
func all[T any](c context.Context, q querier, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(c, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []T
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var value T
		if err := json.Unmarshal(data, &value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func one[T any](c context.Context, q querier, query string, args ...any) (T, bool, error) {
	var value T
	var data []byte
	err := q.QueryRowContext(c, query, args...).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return value, false, nil
	}
	if err != nil {
		return value, false, err
	}
	return value, true, json.Unmarshal(data, &value)
}

// cursor returns the place in the server's kept events the cache is
// current at; zero when the cache does not hold the org. A cache made
// before the log's identity was kept has its event's ID alone: the
// server's log, whichever it is.
func (thisRef *cache) cursor(c context.Context) (protocol.Cursor, error) {
	var id uint64
	known, err := getMeta(c, thisRef.db, "lastEventId", &id)
	if err != nil || !known {
		return protocol.Cursor{}, err
	}
	cursor := protocol.Cursor{ID: id}
	_, err = getMeta(c, thisRef.db, "lastEventLog", &cursor.Log)
	return cursor, err
}

// setCursor records the place the cache is current at.
func (thisRef *wtx) setCursor(cursor protocol.Cursor) error {
	if err := thisRef.setMeta("lastEventId", cursor.ID); err != nil {
		return err
	}
	return thisRef.setMeta("lastEventLog", cursor.Log)
}

// applySnapshot replaces what the cache holds of the org with a snapshot.
// The messages and topics kept go: what changed while away is unknown.
func (thisRef *cache) applySnapshot(parent context.Context, snapshot chatapi.Snapshot, log string) error {
	return thisRef.update(parent, func(c *wtx) error {
		for _, table := range []string{"users", "groups_", "channels", "reads", "topics", "messages", "mentions"} {
			if _, err := c.ExecContext(c, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		for _, user := range snapshot.Users {
			if err := c.put("users", user.ID, user); err != nil {
				return err
			}
		}
		for _, group := range snapshot.Groups {
			if err := c.put("groups_", group.ID, group); err != nil {
				return err
			}
		}
		for _, channel := range snapshot.Channels {
			if err := c.put("channels", channel.ID, channel); err != nil {
				return err
			}
		}
		for _, read := range snapshot.Reads {
			if err := c.moveRead(read); err != nil {
				return err
			}
		}
		for _, mention := range snapshot.Mentions {
			if _, err := c.ExecContext(c, `INSERT OR IGNORE INTO mentions (message_id, channel_id, seq) VALUES (?, ?, ?)`, mention.MessageID, mention.ChannelID, mention.Seq); err != nil {
				return err
			}
		}
		for key, value := range map[string]any{"org": snapshot.Org, "me": snapshot.Me, "prefs": snapshot.Prefs} {
			if err := c.setMeta(key, value); err != nil {
				return err
			}
		}
		if err := c.setCursor(protocol.Cursor{Log: log, ID: uint64(snapshot.LastEventID)}); err != nil {
			return err
		}
		return c.tell(clientapi.Update{Kind: clientapi.Resynced})
	})
}

// applyEvent applies a server event, the kept event at cursor, and tells
// it to the UIs.
func (thisRef *cache) applyEvent(parent context.Context, cursor protocol.Cursor, event chatapi.Event) error {
	return thisRef.update(parent, func(c *wtx) error {
		var me chatapi.User
		if _, err := getMeta(c, c, "me", &me); err != nil {
			return err
		}
		if err := c.apply(me, event); err != nil {
			return fmt.Errorf("clientd: applying event %d (%s): %w", event.ID, event.Kind, err)
		}
		if err := c.setCursor(cursor); err != nil {
			return err
		}
		if event.Message != nil {
			render(event.Message)
		}
		if err := c.tell(clientapi.Update{Kind: clientapi.ServerEvent, Event: &event}); err != nil {
			return err
		}
		return c.notify(me, event)
	})
}

func (thisRef *wtx) apply(me chatapi.User, event chatapi.Event) error {
	switch event.Kind {
	case chatapi.UserAdded, chatapi.UserUpdated:
		if event.User.ID == me.ID {
			if err := thisRef.setMeta("me", event.User); err != nil {
				return err
			}
		}
		return thisRef.put("users", event.User.ID, event.User)
	case chatapi.GroupCreated, chatapi.GroupUpdated:
		return thisRef.put("groups_", event.Group.ID, event.Group)
	case chatapi.ChannelCreated, chatapi.ChannelUpdated, chatapi.MemberJoined:
		return thisRef.putChannel(*event.Channel)
	case chatapi.MemberLeft:
		if event.Member == me.ID && event.Channel.Private {
			return thisRef.forgetChannel(event.Channel.ID)
		}
		if err := thisRef.putChannel(*event.Channel); err != nil {
			return err
		}
		if event.Member == me.ID {
			// No longer told its messages: the range is no longer whole.
			_, err := thisRef.ExecContext(thisRef, `UPDATE channels SET cached_from = NULL WHERE id = ?`, event.Channel.ID)
			return err
		}
		return nil
	case chatapi.TopicCreated, chatapi.TopicUpdated:
		return thisRef.putTopic(*event.Topic)
	case chatapi.MessagePosted:
		if err := thisRef.addMessage(*event.Message, true); err != nil {
			return err
		}
		if err := thisRef.keepMention(me, *event.Message); err != nil {
			return err
		}
		return thisRef.readOwn(me, *event.Message)
	case chatapi.MessageReacted:
		return thisRef.replaceMessage(*event.Message)
	case chatapi.MessageEdited, chatapi.MessageDeleted:
		if err := thisRef.keepMention(me, *event.Message); err != nil {
			return err
		}
		return thisRef.replaceMessage(*event.Message)
	case chatapi.ReadMoved:
		return thisRef.moveRead(*event.Read)
	case chatapi.PrefsChanged:
		return thisRef.setMeta("prefs", *event.Prefs)
	case chatapi.MessageMovedOut:
		// Gone from where it was; told again where it went, to those there.
		for _, query := range []string{`DELETE FROM messages WHERE id = ?`, `DELETE FROM mentions WHERE message_id = ?`} {
			if _, err := thisRef.ExecContext(thisRef, query, event.Message.ID); err != nil {
				return err
			}
		}
		return nil
	case chatapi.MessageMoved:
		if _, err := thisRef.ExecContext(thisRef, `DELETE FROM messages WHERE id = ?`, event.Message.ID); err != nil {
			return err
		}
		if err := thisRef.addMessage(*event.Message, true); err != nil {
			return err
		}
		return thisRef.keepMention(me, *event.Message)
	case chatapi.ChannelDeleted:
		if _, err := thisRef.ExecContext(thisRef, `DELETE FROM mentions WHERE channel_id = ?`, event.Channel.ID); err != nil {
			return err
		}
		return thisRef.forgetChannel(event.Channel.ID)
	case chatapi.TopicDeleted:
		// What is left of it: tombstones (emptied, moved) or, deleted for
		// good, every message: none of them shows.
		for _, query := range []string{`DELETE FROM mentions WHERE message_id IN (SELECT id FROM messages WHERE topic_id = ?)`,
			`DELETE FROM topics WHERE id = ?`, `DELETE FROM reads WHERE topic_id = ?`, `DELETE FROM drafts WHERE topic_id = ?`,
			`DELETE FROM messages WHERE topic_id = ?`} {
			if _, err := thisRef.ExecContext(thisRef, query, event.Topic.ID); err != nil {
				return err
			}
		}
		return nil
	case chatapi.OrgUpdated:
		return thisRef.setMeta("org", *event.Org)
	case chatapi.GroupDeleted:
		_, err := thisRef.ExecContext(thisRef, `DELETE FROM groups_ WHERE id = ?`, event.Group.ID)
		return err
	}
	return nil // a kind this version does not know: told to the UIs as it is
}

// putChannel keeps a channel, and its cached range.
func (thisRef *wtx) putChannel(channel chatapi.Channel) error {
	stored, found, err := one[chatapi.Channel](thisRef, thisRef, `SELECT data FROM channels WHERE id = ?`, channel.ID)
	if err != nil {
		return err
	}
	if found {
		// Membership events carry the channel as it was when it was read;
		// the newest message is what the cache saw last.
		channel.LastSeq = max(channel.LastSeq, stored.LastSeq)
	}
	data, err := json.Marshal(channel)
	if err != nil {
		return err
	}
	_, err = thisRef.ExecContext(thisRef, `INSERT INTO channels (id, data) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET data = excluded.data`, channel.ID, data)
	return err
}

func (thisRef *wtx) forgetChannel(id string) error {
	for _, query := range []string{`DELETE FROM channels WHERE id = ?`, `DELETE FROM messages WHERE channel_id = ?`,
		`DELETE FROM topics WHERE channel_id = ?`, `DELETE FROM reads WHERE channel_id = ?`, `DELETE FROM drafts WHERE channel_id = ?`} {
		if _, err := thisRef.ExecContext(thisRef, query, id); err != nil {
			return err
		}
	}
	return nil
}

func (thisRef *wtx) putTopic(topic chatapi.Topic) error {
	data, err := json.Marshal(topic)
	if err != nil {
		return err
	}
	_, err = thisRef.ExecContext(thisRef, `
INSERT INTO topics (id, channel_id, last_seq, data) VALUES (?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET last_seq = MAX(last_seq, excluded.last_seq), data = excluded.data`,
		topic.ID, topic.ChannelID, topic.LastSeq, data)
	return err
}

// addMessage keeps a message the first time it is seen (from an event, or
// the answer to a send: whichever comes first), moving its channel's and
// its topic's newest. live says it came as the channel's newest message,
// which keeps the cached range whole.
func (thisRef *wtx) addMessage(message chatapi.Message, live bool) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	result, err := thisRef.ExecContext(thisRef, `INSERT OR IGNORE INTO messages (id, channel_id, topic_id, seq, data) VALUES (?, ?, ?, ?, ?)`,
		message.ID, message.ChannelID, message.TopicID, message.Seq, data)
	if err != nil {
		return err
	}
	if added, _ := result.RowsAffected(); added == 0 {
		return nil
	}
	channel, found, err := one[chatapi.Channel](thisRef, thisRef, `SELECT data FROM channels WHERE id = ?`, message.ChannelID)
	if err != nil || !found {
		return err
	}
	if live && message.Seq > channel.LastSeq {
		// The range stays whole when this message follows the newest; a
		// channel with no range starts one here.
		if _, err := thisRef.ExecContext(thisRef, `
UPDATE channels SET cached_from = CASE WHEN cached_from IS NULL OR ? != ? + 1 THEN ? ELSE cached_from END WHERE id = ?`,
			message.Seq, channel.LastSeq, message.Seq, channel.ID); err != nil {
			return err
		}
		channel.LastSeq = message.Seq
		if err := thisRef.putChannel(channel); err != nil {
			return err
		}
	}
	if message.TopicID != "" {
		topic, found, err := one[chatapi.Topic](thisRef, thisRef, `SELECT data FROM topics WHERE id = ?`, message.TopicID)
		if err != nil {
			return err
		}
		if found && message.Seq > topic.LastSeq {
			topic.LastSeq, topic.Replies, topic.LastActive = message.Seq, topic.Replies+1, message.Created
			return thisRef.putTopic(topic)
		}
	}
	return nil
}

// keepMention keeps whether a message mentions the user.
func (thisRef *wtx) keepMention(me chatapi.User, message chatapi.Message) error {
	if slices.Contains(message.Mentions, me.ID) && !message.Deleted {
		_, err := thisRef.ExecContext(thisRef, `INSERT OR IGNORE INTO mentions (message_id, channel_id, seq) VALUES (?, ?, ?)`, message.ID, message.ChannelID, message.Seq)
		return err
	}
	_, err := thisRef.ExecContext(thisRef, `DELETE FROM mentions WHERE message_id = ?`, message.ID)
	return err
}

// notifyWithin is how fresh a mention must be to be told as a
// notification: one caught up with after a while away is only counted.
const notifyWithin = 5 * time.Minute

// notify tells the UIs of a message that mentions the user.
func (thisRef *wtx) notify(me chatapi.User, event chatapi.Event) error {
	if event.Kind != chatapi.MessagePosted || event.Message == nil {
		return nil
	}
	message := *event.Message
	if message.AuthorID == me.ID || thisRef.now.Sub(message.Created) > notifyWithin {
		return nil
	}
	author, _, err := one[chatapi.User](thisRef, thisRef, `SELECT data FROM users WHERE id = ?`, message.AuthorID)
	if err != nil {
		return err
	}
	channel, _, err := one[chatapi.Channel](thisRef, thisRef, `SELECT data FROM channels WHERE id = ?`, message.ChannelID)
	if err != nil {
		return err
	}
	// As the user hears of the channel: by default a message in a direct
	// conversation, or one mentioning them; nothing in do-not-disturb.
	var prefs chatapi.Prefs
	if _, err := getMeta(thisRef, thisRef, "prefs", &prefs); err != nil {
		return err
	}
	if !wanted(prefs, channel, message, me, thisRef.now) {
		return nil
	}
	name := author.Name
	if name == "" || name == author.Handle { // the core names a user by the handle when none is given
		name = "@" + author.Handle
	}
	title := name + " in #" + channel.Name
	if channel.Direct {
		title = name
		if len(channel.Members) > 2 {
			title = name + " (to " + fmt.Sprint(len(channel.Members)-1) + " people)"
		}
	}
	body := message.Text
	if runes := []rune(body); len(runes) > 200 {
		body = string(runes[:199]) + "…"
	}
	return thisRef.tell(clientapi.Update{Kind: clientapi.Notify, Notify: &clientapi.Notification{
		Message: message, Title: title, Body: body,
	}})
}

// wanted reports whether the user hears of a message (not their own):
// never in do-not-disturb, nor in a channel muted (NotifyNone); every
// message of a channel set to NotifyAll; else (NotifyMentions, the default)
// one in a direct conversation or mentioning them.
func wanted(prefs chatapi.Prefs, channel chatapi.Channel, message chatapi.Message, me chatapi.User, now time.Time) bool {
	if prefs.Quiet(now) {
		return false
	}
	switch prefs.Level(channel.ID) {
	case chatapi.NotifyNone:
		return false
	case chatapi.NotifyAll:
		return true
	}
	return channel.Direct || slices.Contains(message.Mentions, me.ID)
}

// reset forgets the org (another user signed in, or another server): the
// next connection reads it again. The outbox and the drafts were the
// other user's: they go too. The UIs read the state again.
func (thisRef *cache) reset(parent context.Context) error {
	return thisRef.update(parent, func(c *wtx) error {
		for _, table := range []string{"users", "groups_", "channels", "reads", "topics", "messages", "mentions", "outbox", "drafts"} {
			if _, err := c.ExecContext(c, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(c, `DELETE FROM meta WHERE key IN ('org', 'me', 'prefs', 'lastEventId', 'lastEventLog')`); err != nil {
			return err
		}
		return c.tell(clientapi.Update{Kind: clientapi.Resynced})
	})
}

// me returns the user the cache holds the org for; empty when none.
func (thisRef *cache) me(parent context.Context) (chatapi.User, error) {
	var me chatapi.User
	_, err := getMeta(parent, thisRef.db, "me", &me)
	return me, err
}

// readOwn moves the read pointers past a message the user wrote, as the
// server does: what one writes, one has read.
func (thisRef *wtx) readOwn(me chatapi.User, message chatapi.Message) error {
	if message.AuthorID != me.ID {
		return nil
	}
	if err := thisRef.moveRead(chatapi.ReadState{ChannelID: message.ChannelID, LastReadSeq: message.Seq}); err != nil {
		return err
	}
	if message.TopicID == "" {
		return nil
	}
	return thisRef.moveRead(chatapi.ReadState{ChannelID: message.ChannelID, TopicID: message.TopicID, LastReadSeq: message.Seq})
}

func (thisRef *wtx) replaceMessage(message chatapi.Message) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = thisRef.ExecContext(thisRef, `UPDATE messages SET data = ? WHERE id = ?`, data, message.ID)
	return err
}

func (thisRef *wtx) moveRead(read chatapi.ReadState) error {
	_, err := thisRef.ExecContext(thisRef, `
INSERT INTO reads (channel_id, topic_id, seq) VALUES (?, ?, ?)
ON CONFLICT (channel_id, topic_id) DO UPDATE SET seq = MAX(seq, excluded.seq)`, read.ChannelID, read.TopicID, read.LastReadSeq)
	return err
}

// storePage keeps a page of messages read from the server. A page of a
// channel's messages that reaches its cached range (or its newest
// message) extends the range down to the page's oldest.
func (thisRef *cache) storePage(parent context.Context, query chatapi.HistoryQuery, page chatapi.HistoryPage) error {
	if len(page.Messages) == 0 {
		return nil
	}
	return thisRef.update(parent, func(c *wtx) error {
		for _, message := range page.Messages {
			if err := c.addMessage(message, false); err != nil {
				return err
			}
		}
		if query.TopicID != "" {
			return nil
		}
		var cachedFrom sql.NullInt64
		var data []byte
		err := c.QueryRowContext(c, `SELECT cached_from, data FROM channels WHERE id = ?`, query.ChannelID).Scan(&cachedFrom, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var channel chatapi.Channel
		if err := json.Unmarshal(data, &channel); err != nil {
			return err
		}
		// Only a member's channel keeps a range: its every new message is
		// told, so the range stays whole.
		var me chatapi.User
		if _, err := getMeta(c, c, "me", &me); err != nil {
			return err
		}
		if !slices.Contains(channel.Members, me.ID) {
			return nil
		}
		first, last := page.Messages[0].Seq, page.Messages[len(page.Messages)-1].Seq
		// The page joins the range when it reaches it, or, with no range
		// yet, when it ends at the channel's newest message.
		if cachedFrom.Valid && last < cachedFrom.Int64-1 || !cachedFrom.Valid && last != channel.LastSeq {
			return nil
		}
		from := first
		if cachedFrom.Valid {
			from = min(from, cachedFrom.Int64)
		}
		_, err = c.ExecContext(c, `UPDATE channels SET cached_from = ? WHERE id = ?`, from, query.ChannelID)
		return err
	})
}

// cachedPage answers a page of a channel's messages from the cache when
// the cached range holds all of it.
func (thisRef *cache) cachedPage(parent context.Context, query chatapi.HistoryQuery, limit int, mustBeWhole bool) (chatapi.HistoryPage, bool, error) {
	var page chatapi.HistoryPage
	var cachedFrom sql.NullInt64
	var data []byte
	err := thisRef.db.QueryRowContext(parent, `SELECT cached_from, data FROM channels WHERE id = ?`, query.ChannelID).Scan(&cachedFrom, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return page, false, nil
	}
	if err != nil {
		return page, false, err
	}
	var channel chatapi.Channel
	if err := json.Unmarshal(data, &channel); err != nil {
		return page, false, err
	}
	where, args := `channel_id = ?`, []any{query.ChannelID}
	if query.TopicID != "" {
		where, args = `topic_id = ? AND channel_id = ?`, []any{query.TopicID, query.ChannelID}
	}
	order := `DESC`
	switch {
	case query.AfterSeq > 0:
		where, args, order = where+` AND seq > ?`, append(args, query.AfterSeq), `ASC`
	case query.BeforeSeq > 0:
		where, args = where+` AND seq < ?`, append(args, query.BeforeSeq)
	}
	if mustBeWhole {
		if query.TopicID != "" || !cachedFrom.Valid {
			return page, false, nil
		}
		// The page reaches below the range unless the range starts at the
		// channel's first message or holds the whole page.
		top := channel.LastSeq
		if query.BeforeSeq > 0 {
			top = query.BeforeSeq - 1
		}
		if query.AfterSeq > 0 {
			if query.AfterSeq+1 < cachedFrom.Int64 {
				return page, false, nil
			}
		} else if cachedFrom.Int64 > 1 && top-int64(limit)+1 < cachedFrom.Int64 {
			return page, false, nil
		}
	}
	messages, err := all[chatapi.Message](parent, thisRef.db, `SELECT data FROM messages WHERE `+where+` ORDER BY seq `+order+` LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return page, false, err
	}
	if len(messages) > limit {
		messages, page.More = messages[:limit], true
	} else if mustBeWhole && query.AfterSeq == 0 && cachedFrom.Valid && cachedFrom.Int64 > 1 {
		page.More = true
	}
	if order == `DESC` {
		for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
			messages[i], messages[j] = messages[j], messages[i]
		}
	}
	page.Messages = messages
	return page, true, nil
}

// cachedTopics returns the topics the cache holds of a channel.
func (thisRef *cache) cachedTopics(parent context.Context, query chatapi.TopicQuery, limit int) ([]chatapi.Topic, error) {
	return all[chatapi.Topic](parent, thisRef.db, `SELECT data FROM topics WHERE channel_id = ? ORDER BY last_seq DESC LIMIT ?`, query.ChannelID, limit)
}

func (thisRef *cache) storeTopics(parent context.Context, topics []chatapi.Topic) error {
	return thisRef.update(parent, func(c *wtx) error {
		for _, topic := range topics {
			if err := c.putTopic(topic); err != nil {
				return err
			}
		}
		return nil
	})
}

// state reads the state for the UIs; connection is the daemon's.
func (thisRef *cache) state(parent context.Context, connection clientapi.Connection) (clientapi.State, error) {
	var state clientapi.State
	err := thisRef.db.View(parent, func(_ context.Context, t *datasql.Tx) error {
		var err error
		state, err = stateIn(parent, t, connection)
		return err
	})
	return state, err
}

// stateIn reads the state in a transaction.
func stateIn(parent context.Context, t querier, connection clientapi.Connection) (clientapi.State, error) {
	state := clientapi.State{Connection: connection}
	var err error
	if state.Known, err = getMeta(parent, t, "org", &state.Org); err != nil {
		return state, err
	}
	if _, err := getMeta(parent, t, "me", &state.Me); err != nil {
		return state, err
	}
	if _, err := getMeta(parent, t, "prefs", &state.Prefs); err != nil {
		return state, err
	}
	if state.Users, err = all[chatapi.User](parent, t, `SELECT data FROM users ORDER BY id`); err != nil {
		return state, err
	}
	if state.Groups, err = all[chatapi.Group](parent, t, `SELECT data FROM groups_ ORDER BY id`); err != nil {
		return state, err
	}
	rows, err := t.QueryContext(parent, `SELECT channel_id, topic_id, seq FROM reads ORDER BY channel_id, topic_id`)
	if err != nil {
		return state, err
	}
	reads := map[string]int64{}
	for rows.Next() {
		var read chatapi.ReadState
		if err := rows.Scan(&read.ChannelID, &read.TopicID, &read.LastReadSeq); err != nil {
			rows.Close()
			return state, err
		}
		state.Reads = append(state.Reads, read)
		if read.TopicID == "" {
			reads[read.ChannelID] = read.LastReadSeq
		}
	}
	rows.Close()
	channels, err := all[chatapi.Channel](parent, t, `SELECT data FROM channels ORDER BY id`)
	if err != nil {
		return state, err
	}
	for _, channel := range channels {
		member := false
		for _, id := range channel.Members {
			member = member || id == state.Me.ID
		}
		unread, mentions := int64(0), int64(0)
		if member {
			unread = max(0, channel.LastSeq-reads[channel.ID])
			if err := t.QueryRowContext(parent, `SELECT COUNT(*) FROM mentions WHERE channel_id = ? AND seq > ?`, channel.ID, reads[channel.ID]).Scan(&mentions); err != nil {
				return state, err
			}
		}
		state.Channels = append(state.Channels, clientapi.Channel{Channel: channel, Member: member, Unread: unread, Mentions: mentions})
	}
	if state.Outbox, err = all[clientapi.OutboxItem](parent, t, `SELECT data FROM outbox ORDER BY seq`); err != nil {
		return state, err
	}
	if state.Drafts, err = all[clientapi.Draft](parent, t, `SELECT data FROM drafts ORDER BY channel_id, topic_id`); err != nil {
		return state, err
	}
	err = t.QueryRowContext(parent, `SELECT COALESCE(MAX(id), 0) FROM updates`).Scan(&state.LastUpdateID)
	return state, err
}

// updates returns up to limit updates after the one given.
// protocol.ErrNotKept when after is older than kept, or newer than any.
func (thisRef *cache) updates(parent context.Context, after int64, limit int) ([]clientapi.Update, error) {
	var updates []clientapi.Update
	err := thisRef.db.View(parent, func(_ context.Context, t *datasql.Tx) (err error) {
		updates, _, err = updatesIn(parent, t, after, limit)
		return err
	})
	return updates, err
}

// updatesIn reads updates in a transaction, and the newest one's ID.
func updatesIn(parent context.Context, t querier, after int64, limit int) ([]clientapi.Update, int64, error) {
	var oldest, newest sql.NullInt64
	if err := t.QueryRowContext(parent, `SELECT MIN(id), MAX(id) FROM updates`).Scan(&oldest, &newest); err != nil {
		return nil, 0, err
	}
	switch {
	case after > newest.Int64:
		return nil, 0, fmt.Errorf("%w: %d is past the newest update, %d", protocol.ErrNotKept, after, newest.Int64)
	case oldest.Valid && after < oldest.Int64-1:
		return nil, 0, fmt.Errorf("%w: they are kept from %d on", protocol.ErrNotKept, oldest.Int64)
	}
	rows, err := t.QueryContext(parent, `SELECT id, data FROM updates WHERE id > ? ORDER BY id LIMIT ?`, after, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var updates []clientapi.Update
	for rows.Next() {
		var id int64
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, 0, err
		}
		var update clientapi.Update
		if err := json.Unmarshal(data, &update); err != nil {
			return nil, 0, err
		}
		update.ID = id
		updates = append(updates, update)
	}
	return updates, newest.Int64, rows.Err()
}

// updatesLog is the cache's updates as goframework.io's log of kept
// events, which the UIs follow: every UI reads every update. The cache
// appends them in its own transactions (Append refuses).
type updatesLog struct{ cache *cache }

var errAppendedByCache = errors.New("clientd: the updates are appended by the cache's own changes")

func (updatesLog) Append(context.Context, string, json.RawMessage) (uint64, error) {
	return 0, errAppendedByCache
}

func (thisRef updatesLog) Newest(parent context.Context) (protocol.Cursor, error) {
	var newest protocol.Cursor
	err := thisRef.cache.db.View(parent, func(_ context.Context, t *datasql.Tx) error {
		if _, err := getMeta(parent, t, "updatesLog", &newest.Log); err != nil {
			return err
		}
		return t.QueryRowContext(parent, `SELECT COALESCE(MAX(id), 0) FROM updates`).Scan(&newest.ID)
	})
	return newest, err
}

func (thisRef updatesLog) Read(parent context.Context, after uint64, limit int, _ string) ([]protocol.KeptEvent, uint64, error) {
	var kept []protocol.KeptEvent
	var through uint64
	err := thisRef.cache.db.View(parent, func(_ context.Context, t *datasql.Tx) error {
		updates, newest, err := updatesIn(parent, t, int64(after), limit)
		if err != nil {
			return err
		}
		kept = make([]protocol.KeptEvent, 0, len(updates))
		for _, update := range updates {
			id := update.ID
			update.ID = 0
			params, err := json.Marshal(update)
			if err != nil {
				return err
			}
			kept = append(kept, protocol.KeptEvent{ID: uint64(id), Event: string(update.Kind), Params: params})
		}
		through = uint64(newest)
		if len(updates) == limit && limit > 0 {
			through = uint64(updates[len(updates)-1].ID)
		}
		return nil
	})
	return kept, through, err
}

// pruneUpdates keeps the newest keptUpdates updates.
func (thisRef *cache) pruneUpdates(parent context.Context) error {
	return thisRef.update(parent, func(c *wtx) error {
		_, err := c.ExecContext(c, `DELETE FROM updates WHERE id <= (SELECT MAX(id) FROM updates) - ?`, keptUpdates)
		return err
	})
}

// tellConnection records the connection's new state as an update.
func (thisRef *cache) tellConnection(parent context.Context, connection clientapi.Connection) error {
	return thisRef.update(parent, func(c *wtx) error {
		return c.tell(clientapi.Update{Kind: clientapi.ConnectionChanged, Connection: &connection})
	})
}
