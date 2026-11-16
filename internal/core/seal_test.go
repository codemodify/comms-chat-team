package core

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	totp "goframework.io/auth-totp"
)

// TestTwoStepKeysSealed: the two-step keys are kept sealed under the
// secrets key: no otpauth:// URI in the database; one kept plain before is
// sealed at the next Open; a sealed key opens under its key and its user
// only.
func TestTwoStepKeysSealed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "server.db")
	clock := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	open := func(key string) *Core {
		t.Helper()
		var secret []byte
		if key != "" {
			secret = []byte(key)
		}
		c, err := Open(path, Options{Now: func() time.Time { return clock }, Passwords: cheapPasswords, SecretsKey: secret})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	stored := func(c *Core, userID string) (key, pending string) {
		t.Helper()
		if err := c.db.QueryRowContext(ctx, `SELECT totp_key, totp_pending FROM users WHERE id = ?`, userID).Scan(&key, &pending); err != nil {
			t.Fatal(err)
		}
		return key, pending
	}

	// Before: no key given, the key is kept plain (as up to 2026-11-13).
	c := open("")
	owner, _, err := c.Init(ctx, "Acme", NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := c.AddUser(ctx, NewUser{Handle: "bob"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	ana := Actor{UserID: owner.ID, DeviceID: "x"}
	if err := c.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	started, err := c.StartTwoStep(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := totp.ParseURI(started.URI)
	code, _ := key.Code(clock)
	if _, err := c.ConfirmTwoStep(ctx, ana, code); err != nil {
		t.Fatal(err)
	}
	if plain, _ := stored(c, owner.ID); !strings.HasPrefix(plain, "otpauth://") {
		t.Fatalf("without a key the key is kept as it was: %q", plain)
	}
	c.Close()

	// Opened with a key: sealed, and the sign-in still takes the code.
	const secret = "a secrets key of the test, 32 b."
	c = open(secret)
	sealed, _ := stored(c, owner.ID)
	if !strings.HasPrefix(sealed, sealedPrefix) || strings.Contains(sealed, "otpauth") {
		t.Fatalf("not sealed at Open: %q", sealed)
	}
	clock = clock.Add(time.Minute)
	code, _ = key.Code(clock)
	if _, err := c.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse", Code: code, Device: "phone"}); err != nil {
		t.Fatalf("signing in with the sealed key: %v", err)
	}
	// A key begun is sealed too, and confirms.
	if err := c.ResetPassword(ctx, "bob", "battery staple"); err != nil {
		t.Fatal(err)
	}
	bobActor := Actor{UserID: bob.ID, DeviceID: "x"}
	begun, err := c.StartTwoStep(ctx, bobActor)
	if err != nil {
		t.Fatal(err)
	}
	if _, pending := stored(c, bob.ID); !strings.HasPrefix(pending, sealedPrefix) {
		t.Fatalf("a key begun is kept plain: %q", pending)
	}
	bobKey, _ := totp.ParseURI(begun.URI)
	bobCode, _ := bobKey.Code(clock)
	if _, err := c.ConfirmTwoStep(ctx, bobActor, bobCode); err != nil {
		t.Fatalf("confirming a sealed key begun: %v", err)
	}
	// Bound to its user: ana's sealed key in bob's row does not open.
	if _, err := c.db.ExecContext(ctx, `UPDATE users SET totp_key = ? WHERE id = ?`, sealed, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SignIn(ctx, chatapi.SignIn{Handle: "bob", Password: "battery staple", Code: code, Device: "phone"}); !errors.Is(err, errUnsealed) {
		t.Fatalf("another user's sealed key: %v", err)
	}
	c.Close()

	// Another key: nothing opens, and it says why.
	c = open("another secrets key, 32 bytes...")
	defer c.Close()
	clock = clock.Add(time.Minute)
	code, _ = key.Code(clock)
	if _, err := c.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse", Code: code, Device: "phone"}); !errors.Is(err, errUnsealed) {
		t.Fatalf("under another key: %v", err)
	}
}

func TestSealerRefusesAShortKey(t *testing.T) {
	if _, err := newSealer([]byte("short"), twoStepPurpose); err == nil {
		t.Fatal("a 5-byte key taken")
	}
}
