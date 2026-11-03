package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/codemodify/comms-chat-team/chatapi"
	randomx "goframework.io/xtend-random"
)

// ErrNoOrg: the database holds no org yet; Init makes it.
var ErrNoOrg = errors.New("core: the org is not set up yet")

// TokenPrefix starts every device token.
const TokenPrefix = "cct_"

// ErrBadToken: a token that is no device's, or a revoked device's, or a
// deactivated user's.
var ErrBadToken = errors.New("core: unknown or revoked token")

// Init makes the org and its owner, and returns the owner and a token for
// their first device. It fails when the org exists.
func (thisRef *Core) Init(ctx context.Context, orgName string, owner NewUser, deviceName string) (chatapi.User, string, error) {
	orgName = strings.TrimSpace(orgName)
	if orgName == "" {
		return chatapi.User{}, "", invalid("the org needs a name")
	}
	owner.Role = chatapi.RoleOwner
	var user chatapi.User
	var token string
	err := thisRef.update(ctx, func(t *tx) error {
		var exists int
		if err := t.QueryRowContext(ctx, `SELECT COUNT(*) FROM org`).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return fmt.Errorf("%w: the org is set up already", chatapi.ErrInvalid)
		}
		if _, err := t.ExecContext(ctx, `INSERT INTO org (id, name, created) VALUES (1, ?, ?)`, orgName, millis(t.now)); err != nil {
			return err
		}
		var err error
		if user, err = t.addUser(ctx, owner); err != nil {
			return err
		}
		token, err = t.addDevice(ctx, user.ID, deviceName)
		return err
	})
	return user, token, err
}

// Org returns the org.
func (thisRef *Core) Org(ctx context.Context) (chatapi.Org, error) {
	return orgOf(ctx, thisRef.db)
}

func orgOf(ctx context.Context, q querier) (chatapi.Org, error) {
	var org chatapi.Org
	var editLimit, deleteLimit int64
	err := q.QueryRowContext(ctx, `SELECT name, edit_limit_ms, delete_limit_ms, no_receipts FROM org WHERE id = 1`).
		Scan(&org.Name, &editLimit, &deleteLimit, &org.NoReceipts)
	if errors.Is(err, sql.ErrNoRows) {
		return org, ErrNoOrg
	}
	org.EditLimit = time.Duration(editLimit) * time.Millisecond
	org.DeleteLimit = time.Duration(deleteLimit) * time.Millisecond
	return org, err
}

// SetLimits sets how long after posting authors may edit and delete their
// messages; 0 is no limit.
func (thisRef *Core) SetLimits(ctx context.Context, edit, delete time.Duration) error {
	return thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE org SET edit_limit_ms = ?, delete_limit_ms = ? WHERE id = 1`, edit.Milliseconds(), delete.Milliseconds())
		return err
	})
}

// NewUser is a user to add.
type NewUser struct {
	Handle string
	Name   string
	Role   chatapi.Role
}

// AddUser adds a user and returns them with a token for their first
// device.
func (thisRef *Core) AddUser(ctx context.Context, user NewUser, deviceName string) (chatapi.User, string, error) {
	var added chatapi.User
	var token string
	err := thisRef.update(ctx, func(t *tx) error {
		if _, err := orgOf(ctx, t); err != nil {
			return err
		}
		var err error
		if added, err = t.addUser(ctx, user); err != nil {
			return err
		}
		token, err = t.addDevice(ctx, added.ID, deviceName)
		return err
	})
	return added, token, err
}

// IssueToken adds a device to the user with the handle given, and returns
// its token.
func (thisRef *Core) IssueToken(ctx context.Context, handle, deviceName string) (string, error) {
	var token string
	err := thisRef.update(ctx, func(t *tx) error {
		user, err := userByHandle(ctx, t, handle)
		if err != nil {
			return err
		}
		token, err = t.addDevice(ctx, user.ID, deviceName)
		return err
	})
	return token, err
}

// Authenticate returns who a device token is: the user and the device. It
// notes when the device was last seen.
func (thisRef *Core) Authenticate(ctx context.Context, token string) (Actor, error) {
	if token == "" {
		return Actor{}, ErrBadToken
	}
	hash := sha256.Sum256([]byte(token))
	var actor Actor
	err := thisRef.db.QueryRowContext(ctx, `
SELECT d.id, d.user_id FROM devices d JOIN users u ON u.id = d.user_id
WHERE d.token_hash = ? AND d.revoked = 0 AND u.deactivated = 0`, hash[:]).Scan(&actor.DeviceID, &actor.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return Actor{}, ErrBadToken
	}
	if err != nil {
		return Actor{}, err
	}
	// Last seen is advisory: it is not worth the write lock.
	thisRef.db.ExecContext(ctx, `UPDATE devices SET last_seen = ? WHERE id = ?`, millis(thisRef.now()), actor.DeviceID)
	return actor, nil
}

func (thisRef *tx) addUser(ctx context.Context, user NewUser) (chatapi.User, error) {
	user.Handle = strings.TrimPrefix(strings.TrimSpace(user.Handle), "@")
	user.Name = strings.TrimSpace(user.Name)
	if err := validHandle(user.Handle); err != nil {
		return chatapi.User{}, err
	}
	if user.Name == "" {
		user.Name = user.Handle
	}
	switch user.Role {
	case chatapi.RoleOwner, chatapi.RoleAdmin, chatapi.RoleMember, chatapi.RoleGuest, chatapi.RoleBot:
	case "":
		user.Role = chatapi.RoleMember
	default:
		return chatapi.User{}, invalid("unknown role %q", user.Role)
	}
	added := chatapi.User{ID: newID(), Handle: user.Handle, Name: user.Name, Role: user.Role}
	if _, err := thisRef.ExecContext(ctx, `INSERT INTO users (id, handle, name, role, created) VALUES (?, ?, ?, ?, ?)`,
		added.ID, added.Handle, added.Name, string(added.Role), millis(thisRef.now)); err != nil {
		if isUnique(err) {
			return chatapi.User{}, invalid("the handle @%s is taken", added.Handle)
		}
		return chatapi.User{}, err
	}
	return added, thisRef.emit(ctx, audience{guests: true}, chatapi.Event{Kind: chatapi.UserAdded, User: &added})
}

func (thisRef *tx) addDevice(ctx context.Context, userID, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "device"
	}
	// The prefix names what the secret is, for people and for secret
	// scanners, and keeps a token from starting with '-', which a command
	// line would take for a flag.
	token := TokenPrefix + randomx.Token(256)
	hash := sha256.Sum256([]byte(token))
	_, err := thisRef.ExecContext(ctx, `INSERT INTO devices (id, user_id, name, token_hash, created) VALUES (?, ?, ?, ?, ?)`,
		newID(), userID, name, hash[:], millis(thisRef.now))
	return token, err
}

// validHandle: 1 to 40 letters, digits, '.', '-' and '_'.
func validHandle(handle string) error {
	if handle == "" || len([]rune(handle)) > 40 {
		return invalid("a handle has 1 to 40 characters")
	}
	for _, r := range handle {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(".-_", r) {
			return invalid("a handle has letters, digits, '.', '-' and '_' only")
		}
	}
	return nil
}

const userColumns = `id, handle, name, role, deactivated, no_receipts`

func scanUser(row interface{ Scan(...any) error }) (chatapi.User, error) {
	var user chatapi.User
	var role string
	err := row.Scan(&user.ID, &user.Handle, &user.Name, &role, &user.Deactivated, &user.NoReceipts)
	user.Role = chatapi.Role(role)
	return user, err
}

func userByID(ctx context.Context, q querier, id string) (chatapi.User, error) {
	user, err := scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	return user, notFound(err, "user")
}

func userByHandle(ctx context.Context, q querier, handle string) (chatapi.User, error) {
	user, err := scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE handle = ?`, strings.TrimPrefix(handle, "@")))
	return user, notFound(err, "user @"+handle)
}

func allUsers(ctx context.Context, q querier) ([]chatapi.User, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY handle`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []chatapi.User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

// isUnique reports whether err is a UNIQUE constraint's.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Owner returns the org's owner as an actor, for the admin's commands run
// on the server's machine.
func (thisRef *Core) Owner(ctx context.Context) (Actor, error) {
	var actor Actor
	err := thisRef.db.QueryRowContext(ctx, `SELECT id FROM users WHERE role = 'owner' ORDER BY created LIMIT 1`).Scan(&actor.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return actor, ErrNoOrg
	}
	actor.DeviceID = "admin"
	return actor, err
}
