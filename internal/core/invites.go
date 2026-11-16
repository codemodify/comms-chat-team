package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	datasql "goframework.io/data-sql"
	randomx "goframework.io/xtend-random"
)

// Invites: how people come in (the owner, 2026-11-15: invite codes replace
// the device tokens an admin printed; tokens stay for bots). An admin makes
// one with a role, an expiry and a number of uses; its code is shown once
// and kept as a SHA-256 hash only, as device tokens are (a code is 130
// random bits: a fast hash is enough). The person redeems it without a
// token, picking their handle (unless the invite names one), name and
// password, and is signed in on a new device.

// inviteCode makes a code: the prefix and 26 characters of base32
// (lowercase, which a person may type in either case).
func inviteCode() string {
	return chatapi.InvitePrefix + strings.ToLower(randomx.TokenBase32(130))
}

// normalCode is a code as typed made the one hashed: trimmed, lowercase,
// its prefix added when left out.
func normalCode(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if !strings.HasPrefix(code, chatapi.InvitePrefix) {
		code = chatapi.InvitePrefix + code
	}
	return code
}

func codeHash(code string) []byte {
	sum := sha256.Sum256([]byte(normalCode(code)))
	return sum[:]
}

const inviteColumns = `id, role, handle, name, created_by, created, expires, uses, used, revoked`

func scanInvite(row interface{ Scan(...any) error }) (chatapi.Invite, error) {
	var invite chatapi.Invite
	var role string
	var created, expires int64
	err := row.Scan(&invite.ID, &role, &invite.Handle, &invite.Name, &invite.CreatedBy, &created, &expires, &invite.Uses, &invite.Used, &invite.Revoked)
	invite.Role, invite.Created, invite.Expires = chatapi.Role(role), fromMillis(created), fromMillis(expires)
	return invite, err
}

// CreateInvite makes an invite and returns it with its code, shown once;
// admins only, an admin's invite with invite.Reauth. Roles: admin, member
// (the default) or guest; an owner is made from an admin afterwards.
func (thisRef *Core) CreateInvite(ctx context.Context, actor Actor, invite chatapi.NewInvite) (chatapi.InviteCreated, error) {
	var created chatapi.InviteCreated
	if invite.Role == "" {
		invite.Role = chatapi.RoleMember
	}
	switch invite.Role {
	case chatapi.RoleAdmin, chatapi.RoleMember, chatapi.RoleGuest:
	default:
		return created, invalid("an invite gives the role admin, member or guest, not %q", invite.Role)
	}
	if invite.Expires == 0 {
		invite.Expires = chatapi.InviteFor
	}
	if invite.Expires < time.Minute || invite.Expires > chatapi.InviteMaxFor {
		return created, invalid("an invite is good for a minute to %s", chatapi.InviteMaxFor)
	}
	if invite.Uses == 0 {
		invite.Uses = 1
	}
	if invite.Uses < 1 || invite.Uses > chatapi.InviteMaxUses {
		return created, invalid("an invite makes 1 to %d accounts", chatapi.InviteMaxUses)
	}
	invite.Handle = strings.TrimPrefix(strings.TrimSpace(invite.Handle), "@")
	invite.Name = strings.TrimSpace(invite.Name)
	if invite.Handle != "" {
		if invite.Uses != 1 {
			return created, invalid("an invite naming a handle makes one account")
		}
		if err := validHandle(invite.Handle); err != nil {
			return created, err
		}
	}
	code := inviteCode()
	err := thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		if invite.Role == chatapi.RoleAdmin {
			if err := thisRef.mustReauth(actor, invite.Reauth); err != nil {
				return err
			}
		}
		if invite.Handle != "" {
			if _, err := userByHandle(ctx, t, invite.Handle); err == nil {
				return invalid("the handle @%s is taken", invite.Handle)
			}
		}
		created.Invite = chatapi.Invite{ID: newID(), Role: invite.Role, Handle: invite.Handle, Name: invite.Name, CreatedBy: actor.UserID,
			Created: t.now, Expires: t.now.Add(invite.Expires), Uses: invite.Uses}
		if actor.Local {
			created.Invite.CreatedBy = actor.UserID // the owner, for the command line
		}
		_, err := t.ExecContext(ctx, `INSERT INTO invites (id, code_hash, role, handle, name, created_by, created, expires, uses) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			created.Invite.ID, codeHash(code), string(invite.Role), invite.Handle, invite.Name, created.Invite.CreatedBy,
			millis(t.now), millis(created.Invite.Expires), invite.Uses)
		return err
	})
	if err != nil {
		return chatapi.InviteCreated{}, err
	}
	created.Code = code
	return created, nil
}

// Invites lists the invites, the newest first; admins only.
func (thisRef *Core) Invites(ctx context.Context, actor Actor) ([]chatapi.Invite, error) {
	invites := []chatapi.Invite{}
	err := thisRef.view(ctx, func(t *datasql.Tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		rows, err := t.QueryContext(ctx, `SELECT `+inviteColumns+` FROM invites ORDER BY created DESC, id DESC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			invite, err := scanInvite(rows)
			if err != nil {
				return err
			}
			invites = append(invites, invite)
		}
		return rows.Err()
	})
	return invites, err
}

// RevokeInvite ends an invite; admins only.
func (thisRef *Core) RevokeInvite(ctx context.Context, actor Actor, id string) error {
	return thisRef.update(ctx, func(t *tx) error {
		if err := mustBeAdmin(ctx, t, actor); err != nil {
			return err
		}
		result, err := t.ExecContext(ctx, `UPDATE invites SET revoked = 1 WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return fmt.Errorf("%w: invite %s", chatapi.ErrNotFound, id)
		}
		return nil
	})
}

// errBadInvite is every refused code alike: wrong, spent, revoked or
// expired (a guesser learns nothing from which).
var errBadInvite = fmt.Errorf("%w: the invite's code is wrong, spent or expired", chatapi.ErrSignIn)

// RedeemInvite makes an account from an invite's code and signs it in on
// a new device: a call without a token, slowed down as sign-ins are.
func (thisRef *Core) RedeemInvite(ctx context.Context, redeem chatapi.Redeem) (chatapi.SignedIn, error) {
	// The server's tries in all bound it (each try costs a password's
	// hash); a code's 130 random bits are what no guesser gets through.
	if !thisRef.tries.server() {
		return chatapi.SignedIn{}, chatapi.ErrTooManyTries
	}
	if strings.TrimSpace(redeem.Code) == "" {
		return chatapi.SignedIn{}, errBadInvite
	}
	// The password is hashed before the transaction (it is slow), checked
	// first so a bad one costs no code's use.
	if len([]rune(redeem.Password)) < MinPassword {
		return chatapi.SignedIn{}, invalid("a password needs %d characters at least", MinPassword)
	}
	stored, err := thisRef.passwords.Hash(ctx, redeem.Password)
	if err != nil {
		return chatapi.SignedIn{}, invalid("the password: %v", err)
	}
	var signedIn chatapi.SignedIn
	err = thisRef.update(ctx, func(t *tx) error {
		invite, err := scanInvite(t.QueryRowContext(ctx, `SELECT `+inviteColumns+` FROM invites WHERE code_hash = ?`, codeHash(redeem.Code)))
		if errors.Is(err, sql.ErrNoRows) {
			return errBadInvite
		}
		if err != nil {
			return err
		}
		if !invite.Open(t.now) {
			return errBadInvite
		}
		handle := firstOf(invite.Handle, strings.TrimPrefix(strings.TrimSpace(redeem.Handle), "@"))
		name := firstOf(strings.TrimSpace(redeem.Name), invite.Name)
		user, err := t.addUser(ctx, NewUser{Handle: handle, Name: name, Role: invite.Role})
		if err != nil {
			return err
		}
		if _, err := t.ExecContext(ctx, `UPDATE users SET password = ?, invited_by = ? WHERE id = ?`, stored, invite.CreatedBy, user.ID); err != nil {
			return err
		}
		// Taken with a compare-and-set: two redeeming at once take two uses.
		result, err := t.ExecContext(ctx, `UPDATE invites SET used = used + 1 WHERE id = ? AND used = ?`, invite.ID, invite.Used)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return errBadInvite
		}
		token, err := t.addDevice(ctx, user.ID, redeem.Device)
		if err != nil {
			return err
		}
		signedIn = chatapi.SignedIn{Token: token, User: user}
		return nil
	})
	return signedIn, err
}
