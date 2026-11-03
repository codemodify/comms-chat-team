// Package core is the server daemon's model of the org: users and their
// devices, groups, channels, topics, messages, read pointers, and the log
// of events clients follow. It keeps them in SQLite, checks who may do
// what, and records every change together with its event in one
// transaction, so a client that follows the events misses nothing and sees
// nothing that did not happen.
//
// Writes are serialised by a lock of the Core (SQLite takes one writer at
// a time anyway; the lock keeps it from answering SQLITE_BUSY); reads run
// at once, on WAL's snapshots.
package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/vfs"
	randomx "goframework.io/xtend-random"
	_ "modernc.org/sqlite"
)

// Core is the org, in one SQLite database.
type Core struct {
	db *sql.DB

	write sync.Mutex
	// appended is told the newest event's ID after a transaction that
	// appended events commits.
	appended func(lastEventID int64)
	outbound func()
	blobs    vfs.FS
	maxFile  int64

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
}

// Open opens the database at path, creating it, and brings its schema up
// to date. ":memory:" opens a private database in memory, for tests.
func Open(path string, options Options) (*Core, error) {
	dsn := "file:" + path
	if path == ":memory:" {
		// One shared in-memory database, private to this Core.
		dsn = "file:" + randomx.Token(64) + "?mode=memory&cache=shared"
	}
	pragmas := url.Values{}
	for _, pragma := range []string{"busy_timeout(10000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(NORMAL)"} {
		pragmas.Add("_pragma", pragma)
	}
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	db, err := sql.Open("sqlite", dsn+separator+pragmas.Encode())
	if err != nil {
		return nil, fmt.Errorf("core: opening %s: %w", path, err)
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1) // shared cache tables lock across connections
	}
	core := &Core{db: db, appended: options.Appended, outbound: options.Outbound, now: options.Now, blobs: options.Blobs, maxFile: options.MaxFile}
	if core.maxFile <= 0 {
		core.maxFile = DefaultMaxFile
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
	return core, nil
}

// Close closes the database.
func (thisRef *Core) Close() error { return thisRef.db.Close() }

// Actor is who does something: a user, from one of their devices.
type Actor struct {
	UserID   string
	DeviceID string
}

// tx is a write transaction: the changes and the events they append.
type tx struct {
	*sql.Tx
	now      time.Time
	appended int64
	outbound bool // a send to a bridged platform was queued
}

// update runs change in a write transaction, commits it, and tells
// Appended when it appended events.
func (thisRef *Core) update(ctx context.Context, change func(t *tx) error) error {
	thisRef.write.Lock()
	defer thisRef.write.Unlock()
	sqlTx, err := thisRef.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	t := &tx{Tx: sqlTx, now: thisRef.now().UTC()}
	if err := change(t); err != nil {
		sqlTx.Rollback()
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		return err
	}
	if t.appended > 0 {
		thisRef.appended(t.appended)
	}
	if t.outbound {
		thisRef.outbound()
	}
	return nil
}

// view runs read in a read-only transaction: one consistent snapshot.
func (thisRef *Core) view(ctx context.Context, read func(t *sql.Tx) error) error {
	sqlTx, err := thisRef.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	return read(sqlTx)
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
