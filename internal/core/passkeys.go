package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/chatapi"
	webauthn "goframework.io/auth-webauthn"
	randomx "goframework.io/xtend-random"
)

// PasskeySettings set passkeys up (WebAuthn's relying party): ID, the
// domain passkeys are bound to; Name, which authenticators may show;
// Origins, the pages' origins the ceremonies run in, exactly
// ("https://chat.example.com", or "http://localhost:7482" for the web UI
// of the user's machine, when ID is "localhost").
type PasskeySettings struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Origins []string `json:"origins"`
}

// passkeyCeremony is a ceremony begun: for a user registering a passkey
// (userID, a registration), for a client signing in (no userID, a
// login), or for a user proving it is them with one of their own (userID,
// a login).
type passkeyCeremony struct {
	ceremony webauthn.Ceremony
	userID   string
}

// newParty makes the relying party settings describe; nil when there are
// none. User verification is required: a passkey stands for something the
// user has and something they know or are.
func newParty(settings *PasskeySettings) (*webauthn.Party, error) {
	if settings == nil {
		return nil, nil
	}
	name := settings.Name
	if name == "" {
		name = "comms-chat-team"
	}
	party, err := webauthn.New(webauthn.Settings{ID: settings.ID, Name: name, Origins: settings.Origins, UserVerification: "required"})
	if err != nil {
		return nil, fmt.Errorf("core: the passkeys' settings: %w", err)
	}
	return party, nil
}

var passkeyEncoding = base64.RawURLEncoding

// BeginPasskey begins a passkey ceremony: a sign-in for a client without a
// token (actor nil), else a registration of actor's new passkey, once
// reauth proved it is them.
func (thisRef *Core) BeginPasskey(ctx context.Context, actor *Actor, reauth chatapi.Reauth) (chatapi.PasskeyStart, error) {
	if thisRef.party == nil {
		return chatapi.PasskeyStart{}, invalid("this server's settings set up no passkeys")
	}
	if actor != nil {
		if err := thisRef.reauthenticate(ctx, *actor, reauth); err != nil {
			return chatapi.PasskeyStart{}, err
		}
	}
	var options []byte
	var ceremony webauthn.Ceremony
	var err error
	pending := passkeyCeremony{}
	if actor == nil {
		if !thisRef.tries.server() {
			return chatapi.PasskeyStart{}, chatapi.ErrTooManyTries
		}
		options, ceremony, err = thisRef.party.BeginLogin(nil)
	} else {
		pending.userID = actor.UserID
		var user webauthn.User
		var existing []webauthn.Credential
		if user, existing, err = thisRef.passkeyUser(ctx, actor.UserID); err != nil {
			return chatapi.PasskeyStart{}, err
		}
		options, ceremony, err = thisRef.party.BeginRegistration(user, existing)
	}
	if err != nil {
		return chatapi.PasskeyStart{}, err
	}
	pending.ceremony = ceremony
	return thisRef.keepCeremony(pending, options)
}

// keepCeremony keeps a ceremony begun, under a new ID, for its answer.
func (thisRef *Core) keepCeremony(pending passkeyCeremony, options []byte) (chatapi.PasskeyStart, error) {
	id := randomx.Token(128)
	if err := thisRef.ceremonies.put(id, pending, pending.ceremony.Expires); err != nil {
		return chatapi.PasskeyStart{}, err
	}
	return chatapi.PasskeyStart{Ceremony: id, Options: string(options)}, nil
}

// BeginPasskeyCheck begins a ceremony over actor's own passkeys, whose
// answer proves it is them (chatapi.Reauth's Passkey).
func (thisRef *Core) BeginPasskeyCheck(ctx context.Context, actor Actor) (chatapi.PasskeyStart, error) {
	if thisRef.party == nil {
		return chatapi.PasskeyStart{}, invalid("this server's settings set up no passkeys")
	}
	_, existing, err := thisRef.passkeyUser(ctx, actor.UserID)
	if err != nil {
		return chatapi.PasskeyStart{}, err
	}
	if len(existing) == 0 {
		return chatapi.PasskeyStart{}, invalid("you have no passkeys")
	}
	options, ceremony, err := thisRef.party.BeginLogin(existing)
	if err != nil {
		return chatapi.PasskeyStart{}, err
	}
	return thisRef.keepCeremony(passkeyCeremony{ceremony: ceremony, userID: actor.UserID}, options)
}

// errCloned is a passkey whose count went back: perhaps a copy of the
// authenticator. WebAuthn leaves refusing to the party; this one refuses.
var errCloned = errors.New("the passkey's counter went back (a copied authenticator?): remove it and register it again")

// finishLogin checks a passkey's answer to a login ceremony: of any user's
// passkey when userID is empty (a sign-in), else of one of userID's. The
// passkey's new count and last use are stored, and its owner returned;
// errCloned when its count went back.
func (thisRef *Core) finishLogin(ctx context.Context, ceremony webauthn.Ceremony, response, userID string) (string, error) {
	var owner string
	result, err := thisRef.party.FinishLogin(ceremony, []byte(response), func(id, handle []byte) (*webauthn.Credential, error) {
		var text string
		var err error
		if userID == "" {
			err = thisRef.db.QueryRowContext(ctx, `SELECT p.user_id, p.credential FROM passkeys p JOIN users u ON u.id = p.user_id
				WHERE p.id = ? AND u.passkey_handle = ?`, id, handle).Scan(&owner, &text)
		} else {
			// The handle may not come (the passkeys were named in the
			// options): the user is known.
			var stored []byte
			err = thisRef.db.QueryRowContext(ctx, `SELECT p.user_id, p.credential, u.passkey_handle FROM passkeys p JOIN users u ON u.id = p.user_id
				WHERE p.id = ? AND p.user_id = ?`, id, userID).Scan(&owner, &text, &stored)
			if err == nil && len(handle) > 0 && !bytes.Equal(handle, stored) {
				return nil, nil
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var credential webauthn.Credential
		return &credential, json.Unmarshal([]byte(text), &credential)
	})
	if err != nil {
		return "", err
	}
	// Its count, backup state and UV initialized, kept either way.
	stored, err := json.Marshal(result.Credential)
	if err != nil {
		return "", err
	}
	if err := thisRef.update(ctx, func(t *tx) error {
		_, err := t.ExecContext(ctx, `UPDATE passkeys SET credential = ?, last_used = ? WHERE id = ?`, string(stored), millis(t.now), result.Credential.ID)
		return err
	}); err != nil {
		return "", err
	}
	if result.Cloned {
		return "", errCloned
	}
	return owner, nil
}

// passkeyUser is userID as WebAuthn's user, its handle made the first
// time, and their passkeys.
func (thisRef *Core) passkeyUser(ctx context.Context, userID string) (webauthn.User, []webauthn.Credential, error) {
	user, err := userByID(ctx, thisRef.db, userID)
	if err != nil {
		return webauthn.User{}, nil, err
	}
	var handle []byte
	if err := thisRef.db.QueryRowContext(ctx, `SELECT passkey_handle FROM users WHERE id = ?`, userID).Scan(&handle); err != nil {
		return webauthn.User{}, nil, err
	}
	if len(handle) == 0 {
		handle = make([]byte, 32)
		rand.Read(handle)
		err := thisRef.update(ctx, func(t *tx) error {
			_, err := t.ExecContext(ctx, `UPDATE users SET passkey_handle = ? WHERE id = ? AND passkey_handle IS NULL`, handle, userID)
			if err != nil {
				return err
			}
			// Another ceremony may have made it first: take the one stored.
			return t.QueryRowContext(ctx, `SELECT passkey_handle FROM users WHERE id = ?`, userID).Scan(&handle)
		})
		if err != nil {
			return webauthn.User{}, nil, err
		}
	}
	var existing []webauthn.Credential
	rows, err := thisRef.db.QueryContext(ctx, `SELECT credential FROM passkeys WHERE user_id = ?`, userID)
	if err != nil {
		return webauthn.User{}, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		var credential webauthn.Credential
		if err := rows.Scan(&text); err != nil {
			return webauthn.User{}, nil, err
		}
		if err := json.Unmarshal([]byte(text), &credential); err != nil {
			return webauthn.User{}, nil, fmt.Errorf("core: a stored passkey: %w", err)
		}
		existing = append(existing, credential)
	}
	display := user.Name
	if display == "" {
		display = "@" + user.Handle
	}
	return webauthn.User{ID: handle, Name: "@" + user.Handle, DisplayName: display}, existing, rows.Err()
}

// FinishPasskey registers the passkey the browser made for actor's
// ceremony.
func (thisRef *Core) FinishPasskey(ctx context.Context, actor Actor, answer chatapi.PasskeyAnswer) (chatapi.Passkey, error) {
	if thisRef.party == nil {
		return chatapi.Passkey{}, invalid("this server's settings set up no passkeys")
	}
	pending, ok := thisRef.ceremonies.take(answer.Ceremony)
	if !ok || pending.userID != actor.UserID || pending.ceremony.Kind != "registration" {
		return chatapi.Passkey{}, invalid("no such passkey registration begun, or it took too long: begin again")
	}
	credential, err := thisRef.party.FinishRegistration(pending.ceremony, []byte(answer.Response))
	if err != nil {
		return chatapi.Passkey{}, fmt.Errorf("%w: the passkey: %v", chatapi.ErrInvalid, err)
	}
	stored, err := json.Marshal(credential)
	if err != nil {
		return chatapi.Passkey{}, err
	}
	name := strings.TrimSpace(answer.Name)
	if name == "" {
		name = "passkey"
	}
	if utf8.RuneCountInString(name) > 80 {
		return chatapi.Passkey{}, invalid("a passkey's name has 80 characters at most")
	}
	var added int64
	err = thisRef.update(ctx, func(t *tx) error {
		added = millis(t.now)
		// A credential ID registered already (to this user or another) is
		// refused: the primary key says so.
		_, err := t.ExecContext(ctx, `INSERT INTO passkeys (id, user_id, name, credential, added) VALUES (?, ?, ?, ?, ?)`,
			credential.ID, actor.UserID, name, string(stored), added)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "PRIMARY KEY") {
			return chatapi.Passkey{}, invalid("that passkey is registered already")
		}
		return chatapi.Passkey{}, err
	}
	return chatapi.Passkey{ID: passkeyEncoding.EncodeToString(credential.ID), Name: name, Added: fromMillis(added)}, nil
}

// signInWithPasskey signs in by a passkey's answer: the user it names. A
// passkey is two steps on its own (something the user has, verified by
// something they know or are): no two-step code is asked after it.
func (thisRef *Core) signInWithPasskey(ctx context.Context, in chatapi.SignIn) (chatapi.SignedIn, error) {
	if thisRef.party == nil {
		return chatapi.SignedIn{}, invalid("this server's settings set up no passkeys")
	}
	pending, ok := thisRef.ceremonies.take(in.Passkey.Ceremony)
	if !ok || pending.userID != "" || pending.ceremony.Kind != "login" {
		return chatapi.SignedIn{}, fmt.Errorf("%w: no such passkey sign-in begun, or it took too long: begin again", chatapi.ErrSignIn)
	}
	if !thisRef.tries.server() {
		return chatapi.SignedIn{}, chatapi.ErrTooManyTries
	}
	userID, err := thisRef.finishLogin(ctx, pending.ceremony, in.Passkey.Response, "")
	if err != nil {
		if ctx.Err() != nil {
			return chatapi.SignedIn{}, ctx.Err()
		}
		return chatapi.SignedIn{}, fmt.Errorf("%w: the passkey: %v", chatapi.ErrSignIn, err)
	}
	return thisRef.admit(ctx, userID, in, nil)
}

// checkPasskey proves actor is themselves by a passkey's answer to a
// ceremony BeginPasskeyCheck began.
func (thisRef *Core) checkPasskey(ctx context.Context, actor Actor, answer chatapi.PasskeyAnswer) error {
	if thisRef.party == nil {
		return invalid("this server's settings set up no passkeys")
	}
	pending, ok := thisRef.ceremonies.take(answer.Ceremony)
	if !ok || pending.userID != actor.UserID || pending.ceremony.Kind != "login" {
		return fmt.Errorf("%w: no such passkey check begun, or it took too long: begin again", chatapi.ErrForbidden)
	}
	if !thisRef.tries.allow("user:" + actor.UserID) {
		return chatapi.ErrTooManyTries
	}
	if _, err := thisRef.finishLogin(ctx, pending.ceremony, answer.Response, actor.UserID); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		thisRef.tries.failed("user:" + actor.UserID)
		return fmt.Errorf("%w: the passkey: %v", chatapi.ErrForbidden, err)
	}
	return nil
}

// MinPasskeys is how many passkeys a user without a password keeps at
// least: one lost still leaves a way in.
const MinPasskeys = 2

// RemovePasskey removes one of actor's passkeys, by its ID. An account
// never ends with no password and fewer than MinPasskeys passkeys: such a
// removal is refused.
func (thisRef *Core) RemovePasskey(ctx context.Context, actor Actor, id string) error {
	raw, err := passkeyEncoding.DecodeString(id)
	if err != nil {
		return invalid("not a passkey's ID")
	}
	return thisRef.update(ctx, func(t *tx) error {
		result, err := t.ExecContext(ctx, `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, raw, actor.UserID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = fmt.Errorf("%w: passkey %s", chatapi.ErrNotFound, id)
			}
			return err
		}
		var hashed string
		var left int
		if err := t.QueryRowContext(ctx, `SELECT u.password, (SELECT count(*) FROM passkeys p WHERE p.user_id = u.id) FROM users u WHERE u.id = ?`, actor.UserID).Scan(&hashed, &left); err != nil {
			return err
		}
		if hashed == "" && left < MinPasskeys {
			// Rolled back with the transaction.
			return invalid("you have no password: you keep %d passkeys at least (set a password, or add another passkey, first)", MinPasskeys)
		}
		return nil
	})
}

// passkeyCount is how many passkeys userID has.
func passkeyCount(ctx context.Context, q querier, userID string) (int, error) {
	var count int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM passkeys WHERE user_id = ?`, userID).Scan(&count)
	return count, err
}

// passkeysOf lists userID's passkeys.
func (thisRef *Core) passkeysOf(ctx context.Context, userID string) ([]chatapi.Passkey, error) {
	rows, err := thisRef.db.QueryContext(ctx, `SELECT id, name, added, last_used FROM passkeys WHERE user_id = ? ORDER BY added`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []chatapi.Passkey
	for rows.Next() {
		var id []byte
		var passkey chatapi.Passkey
		var added, used int64
		if err := rows.Scan(&id, &passkey.Name, &added, &used); err != nil {
			return nil, err
		}
		passkey.ID, passkey.Added = passkeyEncoding.EncodeToString(id), fromMillis(added)
		if used != 0 {
			passkey.LastUsed = fromMillis(used)
		}
		list = append(list, passkey)
	}
	return list, rows.Err()
}
