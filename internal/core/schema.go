package core

import (
	"context"
	"fmt"

	datasql "goframework.io/data-sql"
)

// migrations are the schema's versions, in order; migrate applies those a
// database lacks. A released migration is never changed: a change is a new
// one.
var migrations = []string{
	// 1: the org, users and devices, groups, channels, topics, messages,
	// read pointers, events.
	`
CREATE TABLE org (
	id               INTEGER PRIMARY KEY CHECK (id = 1),
	name             TEXT NOT NULL,
	edit_limit_ms    INTEGER NOT NULL DEFAULT 0,
	delete_limit_ms  INTEGER NOT NULL DEFAULT 0,
	created          INTEGER NOT NULL
);

CREATE TABLE users (
	id           TEXT PRIMARY KEY,
	handle       TEXT NOT NULL UNIQUE COLLATE NOCASE,
	name         TEXT NOT NULL,
	role         TEXT NOT NULL,
	deactivated  INTEGER NOT NULL DEFAULT 0,
	created      INTEGER NOT NULL
);

-- A device is one place a user signs in from; its token is kept as a
-- SHA-256 hash only.
CREATE TABLE devices (
	id          TEXT PRIMARY KEY,
	user_id     TEXT NOT NULL REFERENCES users(id),
	name        TEXT NOT NULL,
	token_hash  BLOB NOT NULL UNIQUE,
	created     INTEGER NOT NULL,
	last_seen   INTEGER,
	revoked     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX devices_user ON devices(user_id);

CREATE TABLE chat_groups (
	id           TEXT PRIMARY KEY,
	name         TEXT NOT NULL UNIQUE COLLATE NOCASE,
	description  TEXT NOT NULL DEFAULT '',
	created      INTEGER NOT NULL
);

CREATE TABLE channels (
	id          TEXT PRIMARY KEY,
	group_id    TEXT REFERENCES chat_groups(id),
	name        TEXT NOT NULL UNIQUE COLLATE NOCASE,
	purpose     TEXT NOT NULL DEFAULT '',
	private     INTEGER NOT NULL,
	topics      TEXT NOT NULL,
	archived    INTEGER NOT NULL DEFAULT 0,
	created_by  TEXT NOT NULL REFERENCES users(id),
	created     INTEGER NOT NULL,
	last_seq    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX channels_group ON channels(group_id);

CREATE TABLE members (
	channel_id  TEXT NOT NULL REFERENCES channels(id),
	user_id     TEXT NOT NULL REFERENCES users(id),
	joined      INTEGER NOT NULL,
	PRIMARY KEY (channel_id, user_id)
) WITHOUT ROWID;
CREATE INDEX members_user ON members(user_id);

-- A topic is named (root_id NULL), or a thread started from a message.
CREATE TABLE topics (
	id           TEXT PRIMARY KEY,
	channel_id   TEXT NOT NULL REFERENCES channels(id),
	title        TEXT NOT NULL,
	root_id      TEXT,
	resolved     INTEGER NOT NULL DEFAULT 0,
	created_by   TEXT NOT NULL REFERENCES users(id),
	created      INTEGER NOT NULL,
	last_seq     INTEGER NOT NULL DEFAULT 0,
	replies      INTEGER NOT NULL DEFAULT 0,
	last_active  INTEGER NOT NULL
);
CREATE UNIQUE INDEX topics_title ON topics(channel_id, title COLLATE NOCASE) WHERE root_id IS NULL;
CREATE UNIQUE INDEX topics_root ON topics(root_id) WHERE root_id IS NOT NULL;
CREATE INDEX topics_active ON topics(channel_id, last_seq DESC);

-- (device_id, client_msg_id) is unique: a send repeated by a device that
-- did not hear the answer finds the message it already posted.
CREATE TABLE messages (
	id             TEXT PRIMARY KEY,
	channel_id     TEXT NOT NULL REFERENCES channels(id),
	topic_id       TEXT REFERENCES topics(id),
	seq            INTEGER NOT NULL,
	author_id      TEXT NOT NULL REFERENCES users(id),
	device_id      TEXT NOT NULL,
	client_msg_id  TEXT NOT NULL,
	text           TEXT NOT NULL,
	created        INTEGER NOT NULL,
	edited         INTEGER,
	deleted        INTEGER NOT NULL DEFAULT 0,
	UNIQUE (channel_id, seq),
	UNIQUE (device_id, client_msg_id)
);
CREATE INDEX messages_topic ON messages(topic_id, seq) WHERE topic_id IS NOT NULL;

CREATE TABLE revisions (
	message_id  TEXT NOT NULL REFERENCES messages(id),
	text        TEXT NOT NULL,
	replaced    INTEGER NOT NULL
);
CREATE INDEX revisions_message ON revisions(message_id, replaced);

-- topic_id '' is the channel's pointer.
CREATE TABLE reads (
	user_id        TEXT NOT NULL REFERENCES users(id),
	channel_id     TEXT NOT NULL REFERENCES channels(id),
	topic_id       TEXT NOT NULL DEFAULT '',
	last_read_seq  INTEGER NOT NULL,
	PRIMARY KEY (user_id, channel_id, topic_id)
) WITHOUT ROWID;

-- Who is told an event: everyone (channel_id and user_id NULL; guests
-- only when guests is 1), a channel's members (channel_id), one user
-- (user_id), or a channel's members and one more user (both).
CREATE TABLE events (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	kind        TEXT NOT NULL,
	channel_id  TEXT,
	user_id     TEXT,
	guests      INTEGER NOT NULL DEFAULT 0,
	at          INTEGER NOT NULL,
	payload     BLOB NOT NULL
);
CREATE INDEX events_channel ON events(channel_id, id) WHERE channel_id IS NOT NULL;
CREATE INDEX events_user ON events(user_id, id) WHERE user_id IS NOT NULL;

-- pruned_through: events up to this ID were deleted; a client asking for
-- events after an older one must take a new snapshot.
CREATE TABLE event_log (
	id              INTEGER PRIMARY KEY CHECK (id = 1),
	pruned_through  INTEGER NOT NULL
);
INSERT INTO event_log (id, pruned_through) VALUES (1, 0);
`,
	// 2: full-text search over the messages' text, kept by triggers: an
	// edit replaces a message's words, a delete (its text emptied) takes
	// them out.
	`
CREATE VIRTUAL TABLE messages_fts USING fts5(
	text,
	content='messages', content_rowid='rowid',
	tokenize='unicode61 remove_diacritics 2'
);
INSERT INTO messages_fts(rowid, text) SELECT rowid, text FROM messages WHERE deleted = 0;
CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
	INSERT INTO messages_fts(rowid, text) VALUES (new.rowid, new.text);
END;
CREATE TRIGGER messages_fts_update AFTER UPDATE OF text ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
	INSERT INTO messages_fts(rowid, text) VALUES (new.rowid, new.text);
END;
CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
END;
`,
	// 3: mentions: the users a message mentions, on the message, and a
	// row each for counting the mentions a user has not read.
	`
ALTER TABLE messages ADD COLUMN mentions TEXT NOT NULL DEFAULT '';
CREATE TABLE mentions (
	user_id     TEXT NOT NULL REFERENCES users(id),
	message_id  TEXT NOT NULL REFERENCES messages(id),
	channel_id  TEXT NOT NULL,
	topic_id    TEXT NOT NULL DEFAULT '',
	seq         INTEGER NOT NULL,
	PRIMARY KEY (user_id, message_id)
) WITHOUT ROWID;
CREATE INDEX mentions_unread ON mentions(user_id, channel_id, seq);
`,
	// 4: direct messages: a private channel of a fixed set of people, its
	// name the set (sorted user IDs), so there is one for each set.
	`
ALTER TABLE channels ADD COLUMN direct INTEGER NOT NULL DEFAULT 0;
`,
	// 5: reactions: an emoji, once per person, on a message.
	`
CREATE TABLE reactions (
	message_id  TEXT NOT NULL REFERENCES messages(id),
	user_id     TEXT NOT NULL REFERENCES users(id),
	emoji       TEXT NOT NULL,
	created     INTEGER NOT NULL,
	PRIMARY KEY (message_id, emoji, user_id)
) WITHOUT ROWID;
`,
	// 6: bridges: a channel bound to an account on a platform, through a
	// connector; the platform's IDs mapped to messages and topics; its
	// people as contacts; what goes out, queued.
	`
ALTER TABLE channels ADD COLUMN bridge TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN public INTEGER NOT NULL DEFAULT 0;
ALTER TABLE messages ADD COLUMN external_url TEXT NOT NULL DEFAULT '';
CREATE TABLE bridge_accounts (
	id              TEXT PRIMARY KEY,
	channel_id      TEXT NOT NULL UNIQUE REFERENCES channels(id),
	connector       TEXT NOT NULL,
	settings        TEXT NOT NULL DEFAULT '{}',
	credentials     TEXT NOT NULL DEFAULT '{}',
	cursor          TEXT NOT NULL DEFAULT '',
	public_default  INTEGER NOT NULL DEFAULT 0,
	created         INTEGER NOT NULL,
	last_error      TEXT NOT NULL DEFAULT ''
);
-- The platform's IDs: a post or a conversation (its topic, and its first
-- message, if any), a comment or a message (its message).
CREATE TABLE external_refs (
	account_id   TEXT NOT NULL REFERENCES bridge_accounts(id),
	external_id  TEXT NOT NULL,
	topic_id     TEXT NOT NULL DEFAULT '',
	message_id   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (account_id, external_id)
) WITHOUT ROWID;
CREATE INDEX external_refs_message ON external_refs(message_id) WHERE message_id != '';
CREATE INDEX external_refs_topic ON external_refs(topic_id) WHERE topic_id != '';
CREATE TABLE external_identities (
	account_id        TEXT NOT NULL REFERENCES bridge_accounts(id),
	external_user_id  TEXT NOT NULL,
	user_id           TEXT NOT NULL REFERENCES users(id),
	PRIMARY KEY (account_id, external_user_id)
) WITHOUT ROWID;
-- A send to the platform: a post (a topic's first public message) or a
-- reply (to the post or the conversation its topic is).
CREATE TABLE outbound (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id  TEXT NOT NULL REFERENCES bridge_accounts(id),
	message_id  TEXT NOT NULL UNIQUE REFERENCES messages(id),
	txn         TEXT NOT NULL UNIQUE,
	kind        TEXT NOT NULL,
	parent      TEXT NOT NULL DEFAULT '',
	state       TEXT NOT NULL DEFAULT 'pending',
	attempts    INTEGER NOT NULL DEFAULT 0,
	not_before  INTEGER NOT NULL DEFAULT 0,
	last_error  TEXT NOT NULL DEFAULT '',
	created     INTEGER NOT NULL
);
CREATE INDEX outbound_pending ON outbound(account_id, state, id);
`,
	// 7: files: uploaded to a channel, kept by their content's SHA-256 in
	// the blob store, attached to messages.
	`
CREATE TABLE files (
	id            TEXT PRIMARY KEY,
	sha256        TEXT NOT NULL,
	name          TEXT NOT NULL,
	content_type  TEXT NOT NULL,
	size          INTEGER NOT NULL,
	uploader_id   TEXT NOT NULL REFERENCES users(id),
	channel_id    TEXT NOT NULL REFERENCES channels(id),
	created       INTEGER NOT NULL
);
CREATE INDEX files_sha256 ON files(sha256);
CREATE TABLE message_files (
	message_id  TEXT NOT NULL REFERENCES messages(id),
	file_id     TEXT NOT NULL REFERENCES files(id),
	position    INTEGER NOT NULL,
	PRIMARY KEY (message_id, file_id)
) WITHOUT ROWID;
CREATE INDEX message_files_file ON message_files(file_id);
`,

	// 8: an agent's public message in a bridged channel waits, internal,
	// for a person to approve it.
	`ALTER TABLE messages ADD COLUMN awaiting_approval INTEGER NOT NULL DEFAULT 0;`,

	// 9: read receipts, on unless the org, the channel or the reader
	// switches them off.
	`
ALTER TABLE org ADD COLUMN no_receipts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE channels ADD COLUMN no_receipts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN no_receipts INTEGER NOT NULL DEFAULT 0;
`,

	// 10: the event log's identity, which a client's cursor names (kept
	// events): a database made again has another, and its clients read the
	// org again rather than following on from a place in another log.
	`
ALTER TABLE event_log ADD COLUMN identity TEXT NOT NULL DEFAULT '';
UPDATE event_log SET identity = lower(hex(randomblob(8)));
`,

	// 11: signing in. A user's password as auth-password's hash (PHC, "" for
	// none); two-step sign-in's key (an otpauth:// URI, "" while off; kept
	// sealed since 2026-11-13, seal.go), the last step a code was used at,
	// the recovery codes' stored form; and a key begun, not yet confirmed.
	`
ALTER TABLE users ADD COLUMN password TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_key TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_step INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN recovery TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN totp_pending TEXT NOT NULL DEFAULT '';
`,

	// 12: signing in through a provider (OpenID Connect) and with
	// passkeys. A linked account is its issuer and subject (never its
	// email), the provider's name as the settings said it when linked. A
	// user's passkey handle is random (WebAuthn's user.id, nothing
	// personal), made at their first passkey; each passkey is
	// auth-webauthn's Credential as JSON, by its credential ID.
	`
CREATE TABLE linked_accounts (
	issuer    TEXT NOT NULL,
	subject   TEXT NOT NULL,
	user_id   TEXT NOT NULL REFERENCES users(id),
	provider  TEXT NOT NULL,
	added     INTEGER NOT NULL,
	PRIMARY KEY (issuer, subject)
);
CREATE INDEX linked_accounts_user ON linked_accounts(user_id);

ALTER TABLE users ADD COLUMN passkey_handle BLOB;
CREATE UNIQUE INDEX users_passkey_handle ON users(passkey_handle) WHERE passkey_handle IS NOT NULL;

CREATE TABLE passkeys (
	id          BLOB PRIMARY KEY,
	user_id     TEXT NOT NULL REFERENCES users(id),
	name        TEXT NOT NULL,
	credential  TEXT NOT NULL,
	added       INTEGER NOT NULL,
	last_used   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX passkeys_user ON passkeys(user_id);
`,

	// 13: a user's preferences, which every device of theirs follows: how
	// they hear of a channel (a level other than the default), and
	// do-not-disturb (on, and until when: 0 until switched off).
	`
CREATE TABLE notify_levels (
	user_id     TEXT NOT NULL REFERENCES users(id),
	channel_id  TEXT NOT NULL REFERENCES channels(id),
	level       TEXT NOT NULL,
	PRIMARY KEY (user_id, channel_id)
) WITHOUT ROWID;

ALTER TABLE users ADD COLUMN dnd INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN dnd_until INTEGER NOT NULL DEFAULT 0;
`,

	// 14: the admins' round. A bridge paused, its failures in a row, when
	// it last read, when an admin last changed it (its session starts
	// again); its credentials sealed since (seal.go). Invites: a code's
	// SHA-256 (the code itself shown once), the role and the handle and name
	// it gives, how long and for how many accounts; who a user came in by.
	`
ALTER TABLE bridge_accounts ADD COLUMN paused INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bridge_accounts ADD COLUMN failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bridge_accounts ADD COLUMN last_read INTEGER NOT NULL DEFAULT 0;
ALTER TABLE bridge_accounts ADD COLUMN updated INTEGER NOT NULL DEFAULT 0;

CREATE TABLE invites (
	id          TEXT PRIMARY KEY,
	code_hash   BLOB NOT NULL UNIQUE,
	role        TEXT NOT NULL,
	handle      TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL DEFAULT '',
	created_by  TEXT NOT NULL REFERENCES users(id),
	created     INTEGER NOT NULL,
	expires     INTEGER NOT NULL,
	uses        INTEGER NOT NULL,
	used        INTEGER NOT NULL DEFAULT 0,
	revoked     INTEGER NOT NULL DEFAULT 0
);

ALTER TABLE users ADD COLUMN invited_by TEXT NOT NULL DEFAULT '';
`,

	// 15: the audit of what is deleted for good: who, what (its kind and
	// ID only, never its content), when.
	`
CREATE TABLE audit (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	at         INTEGER NOT NULL,
	user_id    TEXT NOT NULL,
	device_id  TEXT NOT NULL,
	action     TEXT NOT NULL,
	target_id  TEXT NOT NULL
);
`,
}

// migrate applies the migrations the database lacks, each in its own
// transaction, as data-sql records them. A database made before it did
// kept its version in user_version: that is its baseline.
func (thisRef *Core) migrate(ctx context.Context) error {
	var list []datasql.Migration
	for i, statements := range migrations {
		list = append(list, datasql.Migration{Version: int64(i + 1), Name: fmt.Sprintf("schema %d", i+1), SQL: statements})
	}
	_, err := thisRef.db.Migrate(ctx, list, datasql.Baseline(func(ctx context.Context, t *datasql.Tx) (int64, error) {
		var version int64
		return version, t.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	}))
	if err != nil {
		return fmt.Errorf("core: migrating the schema: %w", err)
	}
	return nil
}
