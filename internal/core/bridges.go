package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	randomx "goframework.io/xtend-random"
)

// BridgeAccount is a channel's bridge: the connector, the account's
// settings and credentials (opened), where reading stopped, and its
// status.
type BridgeAccount struct {
	ID            string
	ChannelID     string
	Connector     string
	Settings      map[string]string
	Credentials   map[string]string
	Cursor        string
	PublicDefault bool
	LastError     string
	Paused        bool
	Failures      int
	LastRead      time.Time
	Created       time.Time
	// Updated is when an admin last changed it: a session opened before
	// starts again.
	Updated time.Time
}

// NewBridge is a bridge to set up on a channel.
type NewBridge struct {
	ChannelID   string
	Connector   string
	Settings    map[string]string
	Credentials map[string]string
	// PublicDefault: the channel's messages go to the platform unless sent
	// as internal notes (marketing); else they stay internal unless sent as
	// public (support).
	PublicDefault bool
}

// AddBridge binds a channel to an account on a platform; admins only. The
// channel's messages are in topics from then on: a post, a conversation.
func (thisRef *Core) AddBridge(ctx context.Context, actor Actor, bridge NewBridge) (BridgeAccount, error) {
	account := BridgeAccount{ID: newID(), ChannelID: bridge.ChannelID, Connector: strings.TrimSpace(bridge.Connector),
		Settings: bridge.Settings, Credentials: bridge.Credentials, PublicDefault: bridge.PublicDefault}
	if account.Connector == "" {
		return account, invalid("a bridge needs a connector")
	}
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		channel, err := bridgeable(ctx, t, bridge.ChannelID)
		if err != nil {
			return err
		}
		settings, _ := json.Marshal(nonNil(account.Settings))
		account.Created, account.Updated = t.now, t.now
		if _, err := t.ExecContext(ctx, `
INSERT INTO bridge_accounts (id, channel_id, connector, settings, credentials, public_default, created, updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			account.ID, channel.ID, account.Connector, settings, thisRef.sealCredentials(account.ID, account.Credentials), account.PublicDefault,
			millis(t.now), millis(t.now)); err != nil {
			return err
		}
		if err := t.bridgeChannel(ctx, channel.ID, account.Connector); err != nil {
			return err
		}
		return t.bridgeChanged(ctx, account.ID)
	})
	return account, err
}

// bridgeable returns a channel a bridge may be set up on: not direct, not
// bridged already.
func bridgeable(ctx context.Context, q querier, channelID string) (chatapi.Channel, error) {
	channel, err := channelByID(ctx, q, channelID)
	if err != nil {
		return channel, err
	}
	if channel.Direct || channel.Bridge != "" {
		return channel, invalid("#%s is a direct conversation or bridged already", channel.Name)
	}
	return channel, nil
}

// bridgeChannel marks a channel bridged through connector ("" for none
// any more), its messages in topics when bridged, and tells its audience.
func (thisRef *tx) bridgeChannel(ctx context.Context, channelID, connector string) error {
	var err error
	if connector != "" {
		_, err = thisRef.ExecContext(ctx, `UPDATE channels SET bridge = ?, topics = ? WHERE id = ?`, connector, string(chatapi.TopicsRequired), channelID)
	} else {
		_, err = thisRef.ExecContext(ctx, `UPDATE channels SET bridge = '' WHERE id = ?`, channelID)
	}
	if err != nil {
		return err
	}
	channel, err := channelByID(ctx, thisRef, channelID)
	if err != nil {
		return err
	}
	if channel.Members, err = membersOf(ctx, thisRef, channel.ID); err != nil {
		return err
	}
	return thisRef.emit(ctx, channelAudience(channel), chatapi.Event{Kind: chatapi.ChannelUpdated, Channel: &channel})
}

// sealCredentials is credentials as stored: JSON, sealed for the bridge.
func (thisRef *Core) sealCredentials(accountID string, credentials map[string]string) string {
	data, _ := json.Marshal(nonNil(credentials))
	return sealFor(thisRef.vault, accountID, string(data))
}

// openCredentials opens credentials as stored.
func (thisRef *Core) openCredentials(accountID, stored string) (map[string]string, error) {
	plain, err := openFor(thisRef.vault, accountID, stored)
	if err != nil {
		return nil, fmt.Errorf("the bridge %s's credentials: %w", accountID, err)
	}
	credentials := map[string]string{}
	if plain != "" {
		if err := json.Unmarshal([]byte(plain), &credentials); err != nil {
			return nil, fmt.Errorf("the bridge %s's credentials: %w", accountID, err)
		}
	}
	return credentials, nil
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

const bridgeColumns = `id, channel_id, connector, settings, credentials, cursor, public_default, last_error, paused, failures, last_read, created, updated`

func (thisRef *Core) scanBridge(row interface{ Scan(...any) error }) (BridgeAccount, error) {
	var account BridgeAccount
	var settings, credentials string
	var lastRead, created, updated int64
	if err := row.Scan(&account.ID, &account.ChannelID, &account.Connector, &settings, &credentials, &account.Cursor, &account.PublicDefault,
		&account.LastError, &account.Paused, &account.Failures, &lastRead, &created, &updated); err != nil {
		return account, err
	}
	json.Unmarshal([]byte(settings), &account.Settings)
	if lastRead > 0 {
		account.LastRead = fromMillis(lastRead)
	}
	account.Created = fromMillis(created)
	if updated > 0 {
		account.Updated = fromMillis(updated)
	}
	var err error
	account.Credentials, err = thisRef.openCredentials(account.ID, credentials)
	return account, err
}

// BridgeAccounts returns every bridge account.
func (thisRef *Core) BridgeAccounts(ctx context.Context) ([]BridgeAccount, error) {
	return thisRef.bridgeAccounts(ctx, thisRef.db)
}

func (thisRef *Core) bridgeAccounts(ctx context.Context, q querier) ([]BridgeAccount, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+bridgeColumns+` FROM bridge_accounts ORDER BY created, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []BridgeAccount
	for rows.Next() {
		account, err := thisRef.scanBridge(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

// bridgeAccount returns a bridge account by its ID.
func (thisRef *Core) bridgeAccount(ctx context.Context, q querier, id string) (BridgeAccount, error) {
	account, err := thisRef.scanBridge(q.QueryRowContext(ctx, `SELECT `+bridgeColumns+` FROM bridge_accounts WHERE id = ?`, id))
	return account, notFound(err, "bridge")
}

// SetBridgeError records what went wrong with a bridge account last, one
// more failure in a row; "" once it works again. Admins are told when its
// status changes.
func (thisRef *Core) SetBridgeError(ctx context.Context, accountID, problem string) error {
	return thisRef.update(ctx, func(t *tx) error {
		var was string
		var failures int
		if err := t.QueryRowContext(ctx, `SELECT last_error, failures FROM bridge_accounts WHERE id = ?`, accountID).Scan(&was, &failures); err != nil {
			return notFound(err, "bridge")
		}
		if problem == "" {
			if was == "" && failures == 0 {
				return nil
			}
			failures = 0
		} else {
			failures++
		}
		if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET last_error = ?, failures = ? WHERE id = ?`, problem, failures, accountID); err != nil {
			return err
		}
		if was == problem && failures != chatapi.BridgeFailingAfter {
			return nil // nothing an admin's list shows changed
		}
		return t.bridgeChanged(ctx, accountID)
	})
}

// ApplyInbound keeps what a connector read: each event once (a repeat, or
// the echo of a send of ours, changes nothing), then the cursor after
// them, in one transaction.
func (thisRef *Core) ApplyInbound(ctx context.Context, accountID string, batch bridgeapi.Batch) error {
	return thisRef.update(ctx, func(t *tx) error {
		account, channel, err := t.bridgeOf(ctx, accountID)
		if err != nil {
			return err
		}
		var failing string
		if err := t.QueryRowContext(ctx, `SELECT last_error FROM bridge_accounts WHERE id = ?`, accountID).Scan(&failing); err != nil {
			return err
		}
		for _, event := range batch.Events {
			if err := t.applyInbound(ctx, account, channel, event); err != nil {
				return fmt.Errorf("core: the bridge's event %s (%s): %w", event.ID, event.Kind, err)
			}
			// The channel moved on: the next event reads it again.
			if channel, err = channelByID(ctx, t, channel.ID); err != nil {
				return err
			}
		}
		if _, err = t.ExecContext(ctx, `UPDATE bridge_accounts SET cursor = ?, last_error = '', failures = 0, last_read = ? WHERE id = ?`,
			batch.Cursor, millis(t.now), accountID); err != nil || failing == "" {
			return err
		}
		return t.bridgeChanged(ctx, accountID) // it works again
	})
}

func (thisRef *tx) bridgeOf(ctx context.Context, accountID string) (BridgeAccount, chatapi.Channel, error) {
	var account BridgeAccount
	err := thisRef.QueryRowContext(ctx, `SELECT id, channel_id, connector FROM bridge_accounts WHERE id = ?`, accountID).Scan(&account.ID, &account.ChannelID, &account.Connector)
	if err != nil {
		return account, chatapi.Channel{}, notFound(err, "bridge account")
	}
	channel, err := channelByID(ctx, thisRef, account.ChannelID)
	return account, channel, err
}

// ref returns what an external ID is mapped to.
func (thisRef *tx) ref(ctx context.Context, accountID, externalID string) (topicID, messageID string, found bool, err error) {
	err = thisRef.QueryRowContext(ctx, `SELECT topic_id, message_id FROM external_refs WHERE account_id = ? AND external_id = ?`, accountID, externalID).Scan(&topicID, &messageID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return topicID, messageID, err == nil, err
}

func (thisRef *tx) mapRef(ctx context.Context, accountID, externalID, topicID, messageID string) error {
	_, err := thisRef.ExecContext(ctx, `INSERT OR IGNORE INTO external_refs (account_id, external_id, topic_id, message_id) VALUES (?, ?, ?, ?)`,
		accountID, externalID, topicID, messageID)
	return err
}

func (thisRef *tx) applyInbound(ctx context.Context, account BridgeAccount, channel chatapi.Channel, event bridgeapi.Inbound) error {
	if event.ID == "" {
		return invalid("an event needs its ID")
	}
	// An echo of a send of ours: the send's message, mapped.
	if event.Txn != "" {
		var messageID, kind string
		err := thisRef.QueryRowContext(ctx, `SELECT message_id, kind FROM outbound WHERE account_id = ? AND txn = ?`, account.ID, event.Txn).Scan(&messageID, &kind)
		if err == nil {
			return thisRef.sent(ctx, account.ID, event.Txn, bridgeapi.Published{ID: event.ID, URL: event.URL})
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, messageID, known, err := thisRef.ref(ctx, account.ID, event.ID)
	if err != nil {
		return err
	}
	switch event.Kind {
	case bridgeapi.KindEdit, bridgeapi.KindDelete:
		if !known || messageID == "" {
			return nil // of something never seen: nothing to change
		}
		return thisRef.changeInbound(ctx, messageID, event)
	}
	if known {
		return nil // seen already
	}
	author, err := thisRef.contactOf(ctx, account, event.Author)
	if err != nil {
		return err
	}
	var topic chatapi.Topic
	switch event.Kind {
	case bridgeapi.KindPost, bridgeapi.KindMention:
		title := event.Title
		if title == "" {
			title = excerpt(event.Text, 60)
		}
		if topic, err = thisRef.newTopic(ctx, author, channel, title); err != nil {
			return err
		}
	case bridgeapi.KindComment, bridgeapi.KindDM:
		parentTopic, _, parentKnown, err := thisRef.ref(ctx, account.ID, event.Parent)
		if err != nil {
			return err
		}
		if parentKnown && parentTopic != "" {
			if topic, err = topicByID(ctx, thisRef, parentTopic); err != nil {
				return err
			}
			break
		}
		// A conversation, or a post never read: a topic of its own.
		title := event.Title
		if title == "" && event.Kind == bridgeapi.KindDM {
			title = "DM · @" + firstOf(event.Author.Handle, event.Author.Name, event.Author.ID)
		} else if title == "" {
			title = "Comments on " + event.Parent
		}
		if topic, err = thisRef.newTopic(ctx, author, channel, title); err != nil {
			return err
		}
		if event.Parent != "" {
			if err := thisRef.mapRef(ctx, account.ID, event.Parent, topic.ID, ""); err != nil {
				return err
			}
		}
	default:
		return invalid("unknown event kind %q", event.Kind)
	}
	message, err := thisRef.postInbound(ctx, channel, topic, author, "bridge:"+account.ID, event.ID, event.Text, event.URL, event.At)
	if err != nil {
		return err
	}
	if event.Kind == bridgeapi.KindPost || event.Kind == bridgeapi.KindMention {
		return thisRef.mapRef(ctx, account.ID, event.ID, topic.ID, message.ID)
	}
	return thisRef.mapRef(ctx, account.ID, event.ID, "", message.ID)
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// newTopic makes a topic, its title made unique in the channel.
func (thisRef *tx) newTopic(ctx context.Context, authorID string, channel chatapi.Channel, title string) (chatapi.Topic, error) {
	base := title
	for n := 2; ; n++ {
		var taken int
		if err := thisRef.QueryRowContext(ctx, `SELECT COUNT(*) FROM topics WHERE channel_id = ? AND title = ? COLLATE NOCASE AND root_id IS NULL`, channel.ID, title).Scan(&taken); err != nil {
			return chatapi.Topic{}, err
		}
		if taken == 0 {
			break
		}
		title = fmt.Sprintf("%s (%d)", base, n)
	}
	return thisRef.makeTopic(ctx, Actor{UserID: authorID}, channel, title, "")
}

// postInbound posts a message from the platform, public.
func (thisRef *tx) postInbound(ctx context.Context, channel chatapi.Channel, topic chatapi.Topic, authorID, deviceID, clientID, text, url string, at time.Time) (chatapi.Message, error) {
	if at.IsZero() || at.After(thisRef.now) {
		at = thisRef.now
	}
	message := chatapi.Message{ID: newID(), ChannelID: channel.ID, TopicID: topic.ID, Seq: channel.LastSeq + 1, AuthorID: authorID,
		Text: text, Created: at.UTC(), ClientMsgID: clientID, Public: true, ExternalURL: url}
	if _, err := thisRef.ExecContext(ctx, `UPDATE channels SET last_seq = ? WHERE id = ?`, message.Seq, channel.ID); err != nil {
		return message, err
	}
	if _, err := thisRef.ExecContext(ctx, `
INSERT INTO messages (id, channel_id, topic_id, seq, author_id, device_id, client_msg_id, text, created, public, external_url) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		message.ID, message.ChannelID, message.TopicID, message.Seq, authorID, deviceID, clientID, text, millis(message.Created), url); err != nil {
		return message, err
	}
	if _, err := thisRef.ExecContext(ctx, `UPDATE topics SET last_seq = ?, replies = replies + 1, last_active = ? WHERE id = ?`,
		message.Seq, millis(thisRef.now), topic.ID); err != nil {
		return message, err
	}
	if err := thisRef.recordMentions(ctx, &message); err != nil {
		return message, err
	}
	return message, thisRef.emit(ctx, audience{channelID: channel.ID}, chatapi.Event{Kind: chatapi.MessagePosted, Message: &message})
}

// changeInbound edits or deletes a message from the platform.
func (thisRef *tx) changeInbound(ctx context.Context, messageID string, event bridgeapi.Inbound) error {
	message, err := messageByID(ctx, thisRef, messageID)
	if err != nil || message.Deleted {
		return err
	}
	if event.Kind == bridgeapi.KindDelete {
		if _, err := thisRef.ExecContext(ctx, `UPDATE messages SET text = '', deleted = 1, mentions = '' WHERE id = ?`, message.ID); err != nil {
			return err
		}
		for _, table := range []string{"revisions", "mentions", "reactions"} {
			if _, err := thisRef.ExecContext(ctx, `DELETE FROM `+table+` WHERE message_id = ?`, message.ID); err != nil {
				return err
			}
		}
		tombstone := chatapi.Message{ID: message.ID, ChannelID: message.ChannelID, TopicID: message.TopicID, Seq: message.Seq,
			AuthorID: message.AuthorID, Created: message.Created, Deleted: true, Public: true}
		if err := thisRef.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageDeleted, Message: &tombstone}); err != nil {
			return err
		}
		_, err := thisRef.dropIfEmpty(ctx, message.TopicID)
		return err
	}
	if event.Text == message.Text {
		return nil
	}
	if _, err := thisRef.ExecContext(ctx, `INSERT INTO revisions (message_id, text, replaced) VALUES (?, ?, ?)`, message.ID, message.Text, millis(thisRef.now)); err != nil {
		return err
	}
	edited := thisRef.now
	message.Text, message.Edited = event.Text, &edited
	if _, err := thisRef.ExecContext(ctx, `UPDATE messages SET text = ?, edited = ? WHERE id = ?`, message.Text, millis(edited), message.ID); err != nil {
		return err
	}
	if err := withReactions(ctx, thisRef, []*chatapi.Message{&message}); err != nil {
		return err
	}
	return thisRef.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageEdited, Message: &message})
}

// contactOf returns the user a platform's person is: a contact, made the
// first time, named after them.
func (thisRef *tx) contactOf(ctx context.Context, account BridgeAccount, author bridgeapi.Author) (string, error) {
	externalID := firstOf(author.ID, author.Handle, "unknown")
	var userID string
	err := thisRef.QueryRowContext(ctx, `SELECT user_id FROM external_identities WHERE account_id = ? AND external_user_id = ?`, account.ID, externalID).Scan(&userID)
	if err == nil {
		return userID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	prefix := strings.TrimPrefix(account.Connector, "bridge-")
	base := handleOf(prefix + "." + firstOf(author.Handle, author.Name, author.ID))
	handle := base
	for n := 2; ; n++ {
		var taken int
		if err := thisRef.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE handle = ?`, handle).Scan(&taken); err != nil {
			return "", err
		}
		if taken == 0 {
			break
		}
		handle = fmt.Sprintf("%s%d", base, n)
	}
	name := firstOf(author.Name, author.Handle, author.ID)
	if author.Self {
		name = firstOf(author.Name, "The account") + " (" + prefix + ")"
	}
	contact := chatapi.User{ID: newID(), Handle: handle, Name: name, Role: chatapi.RoleContact}
	if _, err := thisRef.ExecContext(ctx, `INSERT INTO users (id, handle, name, role, created) VALUES (?, ?, ?, ?, ?)`,
		contact.ID, contact.Handle, contact.Name, string(contact.Role), millis(thisRef.now)); err != nil {
		return "", err
	}
	if _, err := thisRef.ExecContext(ctx, `INSERT INTO external_identities (account_id, external_user_id, user_id) VALUES (?, ?, ?)`,
		account.ID, externalID, contact.ID); err != nil {
		return "", err
	}
	return contact.ID, thisRef.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.UserAdded, User: &contact})
}

// handleOf makes a handle of text: its letters, digits, '.', '-', '_', at
// most 40.
func handleOf(text string) string {
	var out []rune
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(".-_", r) {
			out = append(out, unicode.ToLower(r))
		}
		if len(out) == 36 {
			break
		}
	}
	if len(out) == 0 {
		return "contact"
	}
	return string(out)
}

// queueOutbound queues a public message of a bridged channel: a reply to
// the post or the conversation its topic is, else a new post.
func (thisRef *tx) queueOutbound(ctx context.Context, channel chatapi.Channel, message chatapi.Message) error {
	var accountID string
	if err := thisRef.QueryRowContext(ctx, `SELECT id FROM bridge_accounts WHERE channel_id = ?`, channel.ID).Scan(&accountID); err != nil {
		return err
	}
	kind, parent := "post", ""
	err := thisRef.QueryRowContext(ctx, `SELECT external_id FROM external_refs WHERE account_id = ? AND topic_id = ? LIMIT 1`, accountID, message.TopicID).Scan(&parent)
	switch {
	case err == nil:
		kind = "reply"
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	_, err = thisRef.ExecContext(ctx, `INSERT INTO outbound (account_id, message_id, txn, kind, parent, created) VALUES (?, ?, ?, ?, ?, ?)`,
		accountID, message.ID, "ctx_"+randomx.SortableID(), kind, parent, millis(thisRef.now))
	if err == nil {
		thisRef.outbound = true
	}
	return err
}

// Outbound is a send to a platform.
type Outbound struct {
	ID       int64
	Txn      string
	Kind     string // "post" or "reply"
	Parent   string
	Text     string
	Attempts int
}

// NextOutbound returns the oldest send of an account due now. A reply
// waits while the post it answers is still on its way (its parent not
// known yet).
func (thisRef *Core) NextOutbound(ctx context.Context, accountID string) (Outbound, bool, error) {
	var job Outbound
	var topicID string
	err := thisRef.db.QueryRowContext(ctx, `
SELECT o.id, o.txn, o.kind, o.parent, m.text, o.attempts, COALESCE(m.topic_id, '') FROM outbound o JOIN messages m ON m.id = o.message_id
WHERE o.account_id = ? AND o.state = 'pending' AND o.not_before <= ? AND m.deleted = 0
ORDER BY o.id LIMIT 1`, accountID, millis(thisRef.now())).Scan(&job.ID, &job.Txn, &job.Kind, &job.Parent, &job.Text, &job.Attempts, &topicID)
	if errors.Is(err, sql.ErrNoRows) {
		return job, false, nil
	}
	if err != nil {
		return job, false, err
	}
	if job.Kind == "reply" && job.Parent == "" {
		return job, false, nil
	}
	// A message queued as a post in a topic whose post went out meanwhile
	// replies to it.
	if job.Kind == "post" {
		var parent string
		if err := thisRef.db.QueryRowContext(ctx, `SELECT external_id FROM external_refs WHERE account_id = ? AND topic_id = ? LIMIT 1`, accountID, topicID).Scan(&parent); err == nil {
			job.Kind, job.Parent = "reply", parent
		}
		// A post earlier in the same topic still going: wait for it.
		var earlier int
		if err := thisRef.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM outbound o JOIN messages m ON m.id = o.message_id
WHERE o.account_id = ? AND o.state = 'pending' AND o.id < ? AND m.topic_id = ?`, accountID, job.ID, topicID).Scan(&earlier); err != nil {
			return job, false, err
		}
		if earlier > 0 && job.Kind == "post" {
			return job, false, nil
		}
	}
	return job, true, nil
}

// OutboundSent records that a send went out: the platform's ID mapped to
// the message (and, for a post, its topic), so its echo changes nothing.
func (thisRef *Core) OutboundSent(ctx context.Context, accountID, txn string, published bridgeapi.Published) error {
	return thisRef.update(ctx, func(t *tx) error { return t.sent(ctx, accountID, txn, published) })
}

func (thisRef *tx) sent(ctx context.Context, accountID, txn string, published bridgeapi.Published) error {
	var messageID, kind, state, parent string
	if err := thisRef.QueryRowContext(ctx, `SELECT message_id, kind, state, parent FROM outbound WHERE account_id = ? AND txn = ?`, accountID, txn).Scan(&messageID, &kind, &state, &parent); err != nil {
		return notFound(err, "send")
	}
	message, err := messageByID(ctx, thisRef, messageID)
	if err != nil {
		return err
	}
	if _, err := thisRef.ExecContext(ctx, `UPDATE outbound SET state = 'sent', last_error = '' WHERE account_id = ? AND txn = ?`, accountID, txn); err != nil {
		return err
	}
	// A post that went out as one maps its topic; a reply only its message.
	topicID := ""
	if kind == "post" && parent == "" {
		var mapped int
		if err := thisRef.QueryRowContext(ctx, `SELECT COUNT(*) FROM external_refs WHERE account_id = ? AND topic_id = ?`, accountID, message.TopicID).Scan(&mapped); err != nil {
			return err
		}
		if mapped == 0 {
			topicID = message.TopicID
		}
	}
	if err := thisRef.mapRef(ctx, accountID, published.ID, topicID, message.ID); err != nil {
		return err
	}
	if state == "sent" || message.ExternalURL == published.URL {
		return nil
	}
	message.ExternalURL = published.URL
	if _, err := thisRef.ExecContext(ctx, `UPDATE messages SET external_url = ? WHERE id = ?`, published.URL, message.ID); err != nil {
		return err
	}
	if err := withReactions(ctx, thisRef, []*chatapi.Message{&message}); err != nil {
		return err
	}
	return thisRef.emit(ctx, audience{channelID: message.ChannelID}, chatapi.Event{Kind: chatapi.MessageEdited, Message: &message})
}

// OutboundFailed records a send that did not go out: tried again at retry,
// or, refused for good, failed.
func (thisRef *Core) OutboundFailed(ctx context.Context, id int64, problem string, retry time.Time, refused bool) error {
	return thisRef.update(ctx, func(t *tx) error {
		state := "pending"
		if refused {
			state = "failed"
		}
		_, err := t.ExecContext(ctx, `UPDATE outbound SET attempts = attempts + 1, last_error = ?, not_before = ?, state = ? WHERE id = ?`,
			problem, millis(retry), state, id)
		return err
	})
}
