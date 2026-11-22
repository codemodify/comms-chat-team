// Package core is the server daemon's model of the org: users and their
// devices, groups, channels, topics, messages, read pointers, and the log
// of events clients follow. It keeps them in SQLite, checks who may do
// what, and records every change together with its event in one
// transaction, so a client that follows the events misses nothing and sees
// nothing that did not happen.
//
// The database is goframework.io's data-sql's: writes go one at a time
// through its writer, retried when another process holds SQLite's lock;
// reads run at once beside them, on WAL's snapshots.
package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	password "goframework.io/auth-password"
	webauthn "goframework.io/auth-webauthn"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	seal "goframework.io/cryptography-seal"
	datasql "goframework.io/data-sql"
	"goframework.io/vfs"
	randomx "goframework.io/xtend-random"
	_ "modernc.org/sqlite"
)

// Core is the org, in one SQLite database.
type Core struct {
	db *datasql.DB

	// appended is told the newest event's ID after a transaction that
	// appended events commits.
	appended  func(lastEventID int64)
	outbound  func()
	blobs     vfs.FS
	maxFile   int64
	maxImport int64

	passwords  *password.Hasher
	tries      *tries
	sealer     *seal.Sealer // the two-step keys' (nil: kept plain)
	vault      *seal.Sealer // the bridges' credentials' (nil: kept plain)
	grants     pending[grant]
	authorized pending[bridgeCredentials]
	imports    pending[upload]
	// providers are the OpenID Connect providers users sign in through,
	// flows the sign-ins begun at them; party is passkeys' relying party
	// (nil: none), ceremonies their ceremonies begun.
	providers  *providers
	flows      pending[withFlow]
	party      *webauthn.Party
	ceremonies pending[passkeyCeremony]

	now func() time.Time
}

// Options configure Open.
type Options struct {
	// Appended is called after each commit that appended events, with the
	// newest event's ID; the server wakes its event streams with it.
	Appended func(lastEventID int64)
	// Now is the clock; time.Now by default (tests set their own).
	Now func() time.Time
	// Outbound is called after a commit that queued a send to a bridged
	// platform: the bridges' host sends it.
	Outbound func()
	// Blobs is where files are kept (a folder of the disk, an S3 bucket:
	// any vfs FS); nil keeps none. MaxFile bounds a file (DefaultMaxFile).
	Blobs   vfs.FS
	MaxFile int64
	// MaxImport bounds an export a client uploads (DefaultMaxImport).
	MaxImport int64
	// Passwords is how passwords are hashed: auth-password's policy, its
	// defaults when zero (Argon2id, 64 MiB, 3 passes); tests make it cheap.
	Passwords password.Policy
	// SignInWith are the OpenID Connect providers users may sign in
	// through, once each linked their account at one; none by default.
	SignInWith []Provider
	// Passkeys set passkeys up; nil: none.
	Passkeys *PasskeySettings
	// SecretsKey seals the two-step keys and the bridges' credentials at
	// rest (the server's secretsKeyFile: seal.KeyFile); its zero value
	// keeps them plain (tests). Those stored plain before are sealed at
	// Open.
	SecretsKey seal.Key
}

// Open opens the database at path, creating it, and brings its schema up
// to date. ":memory:" opens a private database in memory, for tests.
func Open(path string, options Options) (*Core, error) {
	address := "sqlite:" + path
	if path == ":memory:" {
		address = "sqlite::memory:"
	}
	db, err := datasql.Open(context.Background(), address, datasql.BusyTimeout(10*time.Second))
	if err != nil {
		return nil, fmt.Errorf("core: opening %s: %w", path, err)
	}
	passwords, err := password.New(options.Passwords)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("core: %w", err)
	}
	providers, err := newProviders(options.SignInWith)
	if err != nil {
		db.Close()
		return nil, err
	}
	party, err := newParty(options.Passkeys)
	if err != nil {
		db.Close()
		return nil, err
	}
	sealer, err := newSealer(options.SecretsKey, twoStepPurpose)
	if err != nil {
		db.Close()
		return nil, err
	}
	vault, err := newSealer(options.SecretsKey, credentialsPurpose)
	if err != nil {
		db.Close()
		return nil, err
	}
	core := &Core{db: db, sealer: sealer, vault: vault, appended: options.Appended, outbound: options.Outbound, now: options.Now, blobs: options.Blobs, maxFile: options.MaxFile,
		passwords: passwords, tries: newTries(), providers: providers, party: party}
	if core.maxFile <= 0 {
		core.maxFile = DefaultMaxFile
	}
	if core.maxImport = options.MaxImport; core.maxImport <= 0 {
		core.maxImport = DefaultMaxImport
	}
	if core.outbound == nil {
		core.outbound = func() {}
	}
	if core.appended == nil {
		core.appended = func(int64) {}
	}
	if core.now == nil {
		core.now = time.Now
	}
	if err := core.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := core.sealPlainKeys(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := core.sealPlainCredentials(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return core, nil
}

// Close closes the database.
func (thisRef *Core) Close() error { return thisRef.db.Close() }

// Actor is who does something: a user, from one of their devices.
type Actor struct {
	UserID   string
	DeviceID string
	// Local: the server's own command line, on its machine (Owner):
	// trusted as the machine's admin, never asked to re-authenticate. No
	// client is ever Local.
	Local bool
}

// tx is a write transaction: the changes and the events they append.
type tx struct {
	*datasql.Tx
	core     *Core
	now      time.Time
	appended int64
	outbound bool // a send to a bridged platform was queued
}

// update runs change in a write transaction, commits it, and tells
// Appended when it appended events. change runs again from the start when
// the database asks (another process held the lock): it changes nothing
// but the database.
func (thisRef *Core) update(ctx context.Context, change func(t *tx) error) error {
	return thisRef.db.Update(ctx, func(_ context.Context, dtx *datasql.Tx) error {
		t := &tx{Tx: dtx, core: thisRef, now: thisRef.now().UTC()}
		if err := change(t); err != nil {
			return err
		}
		dtx.AfterCommit(func() {
			if t.appended > 0 {
				thisRef.appended(t.appended)
			}
			if t.outbound {
				thisRef.outbound()
			}
		})
		return nil
	})
}

// view runs read in a read-only transaction: one consistent snapshot.
func (thisRef *Core) view(ctx context.Context, read func(t *datasql.Tx) error) error {
	return thisRef.db.View(ctx, func(_ context.Context, t *datasql.Tx) error { return read(t) })
}

// querier is what both kinds of transaction answer.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Times are kept as Unix milliseconds, UTC.
func millis(t time.Time) int64 { return t.UnixMilli() }

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

func fromNullMillis(ms sql.NullInt64) *time.Time {
	if !ms.Valid {
		return nil
	}
	t := fromMillis(ms.Int64)
	return &t
}

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// notFound maps sql.ErrNoRows to chatapi.ErrNotFound, naming what.
func notFound(err error, what string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", chatapi.ErrNotFound, what)
	}
	return err
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", chatapi.ErrInvalid, fmt.Sprintf(format, args...))
}

func forbidden(format string, args ...any) error {
	return fmt.Errorf("%w: %s", chatapi.ErrForbidden, fmt.Sprintf(format, args...))
}

// newID returns a new ID, sortable by the time it was made.
func newID() string { return randomx.SortableID() }
