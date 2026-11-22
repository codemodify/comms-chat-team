package core

import (
	"context"
	"errors"
	"fmt"

	seal "goframework.io/cryptography-seal"
)

// The two-step keys (users.totp_key and totp_pending) are kept sealed
// (goframework's cryptography-seal, R215: AES-256-GCM under a key HKDF
// derives per purpose from the server's secretsKeyFile, made at its first
// start), each bound to its user, so a copy of the database alone tells
// no one's codes, and a sealed key moved to another user's row does not
// open.
//
// The bridges' credentials (bridge_accounts.credentials, a JSON object)
// are sealed the same way since schema 14, under a purpose of their own,
// each bound to its bridge's ID.
//
// The values sealed before R215, by this file's own code, are the same
// format and open as they are (TestTheValuesSealedBeforeOpen).

// errUnsealed is a sealed value that does not open under the key given: a
// key file replaced or lost (seal.ErrOpen, with what to look at).
var errUnsealed = fmt.Errorf("core: a sealed secret does not open with the server's secrets key (was secretsKeyFile replaced?): %w", seal.ErrOpen)

// The sealers' purposes: each derives a key of its own from the file.
const (
	twoStepPurpose     = "comms-chat-team two-step keys v1"
	credentialsPurpose = "comms-chat-team bridge credentials v1"
)

// newSealer is purpose's sealer under key; no key (its zero value), no
// sealer: the values stay plain (tests that give none: the server always
// gives one).
func newSealer(key seal.Key, purpose string) (*seal.Sealer, error) {
	sealer, err := seal.New(key, purpose)
	if errors.Is(err, seal.ErrShortKey) {
		return nil, nil // the zero Key: NewKey and KeyFile make none shorter
	}
	return sealer, err
}

// sealFor seals plain for binding (a user's or a bridge's ID); without a
// sealer plain stays as it is.
func sealFor(sealer *seal.Sealer, binding, plain string) string {
	if sealer == nil {
		return plain
	}
	return sealer.Seal([]byte(plain), binding)
}

// openFor opens a stored value of binding's. Without a sealer a plain
// value is as it is, a sealed one an error; with one a plain value is
// seal.ErrNotSealed (Open seals the plain ones first: sealPlainKeys,
// sealPlainCredentials), and one that does not open errUnsealed.
func openFor(sealer *seal.Sealer, binding, stored string) (string, error) {
	if sealer == nil {
		if seal.Sealed(stored) {
			return "", errors.New("core: a secret is sealed, and the server was given no secrets key")
		}
		return stored, nil
	}
	plain, err := sealer.Open(stored, binding)
	if errors.Is(err, seal.ErrOpen) {
		return "", errUnsealed
	}
	return string(plain), err
}

// sealPlainKeys seals the two-step keys stored plain (before the server
// had a secrets key), in one transaction.
func (thisRef *Core) sealPlainKeys(ctx context.Context) error {
	if thisRef.sealer == nil {
		return nil
	}
	return thisRef.update(ctx, func(t *tx) error {
		rows, err := t.QueryContext(ctx, `SELECT id, totp_key, totp_pending FROM users
WHERE (totp_key != '' AND totp_key NOT LIKE 'sealed1:%') OR (totp_pending != '' AND totp_pending NOT LIKE 'sealed1:%')`)
		if err != nil {
			return err
		}
		type plain struct{ id, key, pending string }
		var found []plain
		for rows.Next() {
			var p plain
			if err := rows.Scan(&p.id, &p.key, &p.pending); err != nil {
				rows.Close()
				return err
			}
			found = append(found, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, p := range found {
			key, pending := p.key, p.pending
			if !seal.Sealed(key) {
				key = sealFor(thisRef.sealer, p.id, key)
			}
			if !seal.Sealed(pending) {
				pending = sealFor(thisRef.sealer, p.id, pending)
			}
			if _, err := t.ExecContext(ctx, `UPDATE users SET totp_key = ?, totp_pending = ? WHERE id = ?`, key, pending, p.id); err != nil {
				return fmt.Errorf("core: sealing a two-step key: %w", err)
			}
		}
		return nil
	})
}

// sealPlainCredentials seals the bridges' credentials stored plain (before
// schema 14, or before the server had a secrets key), in one transaction.
func (thisRef *Core) sealPlainCredentials(ctx context.Context) error {
	if thisRef.vault == nil {
		return nil
	}
	return thisRef.update(ctx, func(t *tx) error {
		rows, err := t.QueryContext(ctx, `SELECT id, credentials FROM bridge_accounts WHERE credentials NOT LIKE 'sealed1:%'`)
		if err != nil {
			return err
		}
		type plain struct{ id, credentials string }
		var found []plain
		for rows.Next() {
			var p plain
			if err := rows.Scan(&p.id, &p.credentials); err != nil {
				rows.Close()
				return err
			}
			found = append(found, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, p := range found {
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET credentials = ? WHERE id = ?`, sealFor(thisRef.vault, p.id, p.credentials), p.id); err != nil {
				return fmt.Errorf("core: sealing a bridge's credentials: %w", err)
			}
		}
		return nil
	})
}
