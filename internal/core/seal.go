package core

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// The two-step keys (users.totp_key and totp_pending) are kept sealed:
// AES-256-GCM under a key kept outside the database (the server's
// secretsKeyFile, made at its first start), each bound to its user, so a
// copy of the database alone tells no one's codes, and a sealed key moved
// to another user's row does not open. auth-totp leaves this to the
// application (its readme); the standard library has all it takes.
// goframework ledger R215 asks for a small seal-at-rest helper, which
// would replace this file.
//
// The bridges' credentials (bridge_accounts.credentials, a JSON object)
// are sealed the same way since schema 14, under a key of their own
// derived from the same file (another HKDF purpose), each bound to its
// bridge's ID.

// sealedPrefix starts a sealed value; a value without it is plain, as
// stored before the key was given (sealed at the next Open with one).
const sealedPrefix = "sealed1:"

// errUnsealed is a sealed value that does not open under the key given: a
// key file replaced or lost.
var errUnsealed = errors.New("core: a sealed secret does not open with the server's secrets key (was secretsKeyFile replaced?)")

// The sealers' purposes: each derives a key of its own from the file.
const (
	twoStepPurpose     = "comms-chat-team two-step keys v1"
	credentialsPurpose = "comms-chat-team bridge credentials v1"
)

// sealer seals the two-step keys, or the bridges' credentials; nil keeps
// them plain (tests that give no key: the server always gives one).
type sealer struct{ aead cipher.AEAD }

// newSealer derives the sealing key for purpose from secret (the key
// file's text) with HKDF-SHA256; nil secret, no sealer.
func newSealer(secret []byte, purpose string) (*sealer, error) {
	if len(secret) == 0 {
		return nil, nil
	}
	if len(secret) < 16 {
		return nil, errors.New("core: the secrets key is too short (16 bytes at least)")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, purpose, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead}, nil
}

// seal seals plain for userID; "" stays "", and without a sealer plain
// stays as it is.
func (thisRef *sealer) seal(userID, plain string) string {
	if thisRef == nil || plain == "" {
		return plain
	}
	nonce := make([]byte, thisRef.aead.NonceSize(), thisRef.aead.NonceSize()+len(plain)+thisRef.aead.Overhead())
	rand.Read(nonce) // never fails (crypto/rand, Go 1.24 on)
	sealed := thisRef.aead.Seal(nonce, nonce, []byte(plain), []byte(userID))
	return sealedPrefix + base64.RawStdEncoding.EncodeToString(sealed)
}

// open opens a stored value of userID's: a sealed one with the key, a
// plain one as it is.
func (thisRef *sealer) open(userID, stored string) (string, error) {
	text, sealed := strings.CutPrefix(stored, sealedPrefix)
	if !sealed {
		return stored, nil
	}
	if thisRef == nil {
		return "", errors.New("core: a secret is sealed, and the server was given no secrets key")
	}
	raw, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil || len(raw) < thisRef.aead.NonceSize() {
		return "", errUnsealed
	}
	nonce, data := raw[:thisRef.aead.NonceSize()], raw[thisRef.aead.NonceSize():]
	plain, err := thisRef.aead.Open(nil, nonce, data, []byte(userID))
	if err != nil {
		return "", errUnsealed
	}
	return string(plain), nil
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
			if !strings.HasPrefix(key, sealedPrefix) {
				key = thisRef.sealer.seal(p.id, key)
			}
			if !strings.HasPrefix(pending, sealedPrefix) {
				pending = thisRef.sealer.seal(p.id, pending)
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
			if _, err := t.ExecContext(ctx, `UPDATE bridge_accounts SET credentials = ? WHERE id = ?`, thisRef.vault.seal(p.id, p.credentials), p.id); err != nil {
				return fmt.Errorf("core: sealing a bridge's credentials: %w", err)
			}
		}
		return nil
	})
}
