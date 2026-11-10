package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	password "goframework.io/auth-password"
	totp "goframework.io/auth-totp"
)

// cheapPasswords hashes in a moment: tests need no defence against guessing.
var cheapPasswords = password.Policy{Memory: 1024, Passes: 1, Lanes: 1}

func TestSignIn(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	signIn := func(handle, pw string) error {
		_, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: handle, Password: pw, Device: "phone"})
		return err
	}
	if err := signIn("ana", "anything at all"); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("without a password set: %v", err)
	}
	if err := o.core.ResetPassword(ctx, "ana", "short"); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a short password: %v", err)
	}
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	signedIn, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "@ANA", Password: "correct horse", Device: "phone"})
	if err != nil {
		t.Fatal(err)
	}
	if signedIn.User.ID != o.owner.UserID {
		t.Fatalf("signed in as %+v", signedIn.User)
	}
	actor, err := o.core.Authenticate(ctx, signedIn.Token)
	if err != nil || actor.UserID != o.owner.UserID || actor.DeviceID == o.owner.DeviceID {
		t.Fatalf("the new token: %+v, %v", actor, err)
	}
	if err := signIn("ana", "wrong horse"); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong password: %v", err)
	}
	if err := signIn("nobody", "correct horse"); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("an unknown handle: %v", err)
	}

	// The user's own change needs the current password.
	if err := o.core.SetPassword(ctx, o.owner, chatapi.PasswordChange{Current: "wrong horse", New: "battery staple"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a change with a wrong current password: %v", err)
	}
	if err := o.core.SetPassword(ctx, o.owner, chatapi.PasswordChange{Current: "correct horse", New: "battery staple"}); err != nil {
		t.Fatal(err)
	}
	if err := signIn("ana", "battery staple"); err != nil {
		t.Fatal(err)
	}
	// A user without one sets theirs without.
	if err := o.core.SetPassword(ctx, o.member, chatapi.PasswordChange{New: "bobs password"}); err != nil {
		t.Fatal(err)
	}
	if err := signIn("bob", "bobs password"); err != nil {
		t.Fatal(err)
	}
}

func TestSignInThrottled(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	// Sign-ins that pass count for nothing.
	for range 2 * tryBurst {
		if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse"}); err != nil {
			t.Fatal(err)
		}
	}
	for range tryBurst {
		if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "guess"}); !errors.Is(err, chatapi.ErrSignIn) {
			t.Fatal(err)
		}
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse"}); !errors.Is(err, chatapi.ErrTooManyTries) {
		t.Fatalf("after %d wrong tries: %v", tryBurst, err)
	}
	// Another handle is not held back.
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "bob", Password: "guess"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("another handle: %v", err)
	}
}

func TestTwoStep(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.StartTwoStep(ctx, o.owner); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("without a password: %v", err)
	}
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	started, err := o.core.StartTwoStep(ctx, o.owner)
	if err != nil {
		t.Fatal(err)
	}
	key, err := totp.ParseURI(started.URI)
	if err != nil || key.Issuer != "Acme" || key.Account != "@ana" || started.Secret == "" {
		t.Fatalf("the key: %+v, %v", key, err)
	}
	codeAt := func(at time.Time) string {
		code, err := key.Code(at)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	if _, err := o.core.ConfirmTwoStep(ctx, o.owner, "000000"+codeAt(*o.clock)[6:]); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a wrong code: %v", err)
	}
	recovery, err := o.core.ConfirmTwoStep(ctx, o.owner, codeAt(*o.clock))
	if err != nil {
		t.Fatal(err)
	}
	if len(recovery) != RecoveryCodes {
		t.Fatalf("recovery codes: %q", recovery)
	}

	signIn := func(code string) error {
		_, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse", Code: code, Device: "phone"})
		return err
	}
	if err := signIn(""); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("no code: %v", err)
	}
	if err := signIn(codeAt(*o.clock)); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("the code used to confirm, again: %v", err)
	}
	*o.clock = o.clock.Add(time.Minute)
	if err := signIn(codeAt(*o.clock)); err != nil {
		t.Fatalf("a new code: %v", err)
	}
	if err := signIn(codeAt(*o.clock)); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("the same code twice: %v", err)
	}
	if err := signIn(recovery[3]); err != nil {
		t.Fatalf("a recovery code: %v", err)
	}
	if err := signIn(recovery[3]); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a recovery code twice: %v", err)
	}

	if err := o.core.StopTwoStep(ctx, o.owner, "wrong horse"); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("stopping with a wrong password: %v", err)
	}
	if err := o.core.StopTwoStep(ctx, o.owner, "correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := signIn(""); err != nil {
		t.Fatalf("after stopping: %v", err)
	}
}
