package core

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/auth-webauthn/webauthntest"
)

// testOrigin and testRPID are the passkeys' settings in the tests: the
// web UI of the user's machine.
const (
	testOrigin = "http://localhost:7482"
	testRPID   = "localhost"
)

// newAuthenticator is a passkey for the web UI's origin (auth-webauthn's
// webauthntest: an ES256 authenticator and the browser together).
func newAuthenticator(t *testing.T) *webauthntest.Authenticator {
	t.Helper()
	made, err := webauthntest.New(testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// register answers a registration's options with passkey.
func register(t *testing.T, passkey *webauthntest.Authenticator, options string) string {
	t.Helper()
	response, err := passkey.Register([]byte(options))
	if err != nil {
		t.Fatal(err)
	}
	return string(response)
}

// answerSignIn answers a sign-in's options with passkey, its count raised
// by one.
func answerSignIn(t *testing.T, passkey *webauthntest.Authenticator, options string) string {
	t.Helper()
	response, err := passkey.SignIn([]byte(options))
	if err != nil {
		t.Fatal(err)
	}
	return string(response)
}

var b64 = base64.RawURLEncoding

func newOrgWithPasskeys(t *testing.T) org {
	return newOrgWith(t, Options{Passkeys: &PasskeySettings{ID: testRPID, Name: "Acme", Origins: []string{testOrigin}}})
}

func TestPasskeys(t *testing.T) {
	o := newOrgWithPasskeys(t)
	ctx := context.Background()
	passkey := newAuthenticator(t)

	// Ana registers one while signed in, her password asked again first.
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	anaProves := chatapi.Reauth{Password: "correct horse"}
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner, anaProves))
	registered := must[chatapi.Passkey](t)(o.core.FinishPasskey(ctx, o.owner, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, passkey, start.Options), Name: "laptop"}))
	if registered.Name != "laptop" || registered.ID != b64.EncodeToString(passkey.ID) {
		t.Fatalf("registered %+v", registered)
	}
	// A ceremony is good once.
	if _, err := o.core.FinishPasskey(ctx, o.owner, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, passkey, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a ceremony again: %v", err)
	}
	// The same credential is not registered twice, to anyone.
	anas := passkey.UserHandle
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.member, chatapi.Reauth{}))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, passkey, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a passkey registered twice: %v", err)
	}
	passkey.UserHandle = anas
	// Nor finished by another user.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner, anaProves))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, newAuthenticator(t), start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("another user's ceremony: %v", err)
	}

	// A client without a token signs in with it, as ana.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	signedIn, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}})
	if err != nil {
		t.Fatal(err)
	}
	if actor, err := o.core.Authenticate(ctx, signedIn.Token); err != nil || actor.UserID != o.owner.UserID {
		t.Fatalf("the new token: %+v, %v", actor, err)
	}
	// A registration's ceremony does not sign in.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner, anaProves))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a registration's ceremony signing in: %v", err)
	}
	// A count that goes back is refused (a copied authenticator?).
	passkey.Count = 0
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a count gone back: %v", err)
	}
	passkey.Count = 10
	// A passkey of nobody's is refused.
	stranger := newAuthenticator(t)
	stranger.UserHandle = passkey.UserHandle
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, stranger, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey not registered: %v", err)
	}

	// With two-step sign-in on, a passkey still signs in alone: it is two
	// steps on its own (the owner's decision, 2026-11-12).
	turnTwoStepOn(t, o)
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	signedIn, err = o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}})
	if err != nil || signedIn.User.ID != o.owner.UserID {
		t.Fatalf("two-step on, a passkey: %+v, %v", signedIn, err)
	}
	// The password still asks the code.
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse", Device: "phone"}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("two-step on, a password: %v", err)
	}

	methods := must[chatapi.SignInMethods](t)(o.core.SignInMethods(ctx, o.owner))
	if !methods.PasskeysOn || len(methods.Passkeys) != 1 || methods.Passkeys[0].LastUsed.IsZero() || !methods.TwoStep || !methods.Password {
		t.Fatalf("the methods: %+v", methods)
	}
	// Removed, it signs in no one.
	if err := o.core.RemovePasskey(ctx, o.member, registered.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("another user's passkey removed: %v", err)
	}
	if err := o.core.RemovePasskey(ctx, o.owner, registered.ID); err != nil {
		t.Fatal(err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey removed: %v", err)
	}
}

func TestPasskeysOff(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("passkeys not set up: %v", err)
	}
	if _, err := Open(":memory:", Options{Passkeys: &PasskeySettings{ID: "example.com", Origins: []string{"http://example.com"}}}); err == nil {
		t.Fatal("an http origin that is not localhost was taken")
	}
}

// addPasskey registers a new passkey for actor, proved by reauth.
func addPasskey(t *testing.T, o org, actor Actor, reauth chatapi.Reauth) *webauthntest.Authenticator {
	t.Helper()
	ctx := context.Background()
	passkey := newAuthenticator(t)
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &actor, reauth))
	must[chatapi.Passkey](t)(o.core.FinishPasskey(ctx, actor, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, passkey, start.Options)}))
	return passkey
}

// check proves actor is themselves with passkey (BeginPasskeyCheck).
func check(t *testing.T, o org, actor Actor, passkey *webauthntest.Authenticator) chatapi.Reauth {
	t.Helper()
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskeyCheck(context.Background(), actor))
	return chatapi.Reauth{Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}
}

// Adding a passkey asks the password again; with none, one of the user's
// passkeys (the owner's decisions, 2026-11-12).
func TestPasskeyReauth(t *testing.T) {
	o := newOrgWithPasskeys(t)
	ctx := context.Background()
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	for name, reauth := range map[string]chatapi.Reauth{"no password": {}, "a wrong one": {Password: "wrong horse"}} {
		if _, err := o.core.BeginPasskey(ctx, &o.owner, reauth); !errors.Is(err, chatapi.ErrForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	first := addPasskey(t, o, o.owner, chatapi.Reauth{Password: "correct horse"})
	// With a password, a passkey does not stand in for it.
	if _, err := o.core.BeginPasskey(ctx, &o.owner, check(t, o, o.owner, first)); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a passkey for a user with a password: %v", err)
	}
	second := addPasskey(t, o, o.owner, chatapi.Reauth{Password: "correct horse"})
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); err != nil {
		t.Fatal(err)
	}

	// No password: a passkey of hers proves it is her, once per check.
	if _, err := o.core.BeginPasskey(ctx, &o.owner, chatapi.Reauth{}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("no proof: %v", err)
	}
	if _, err := o.core.BeginPasskey(ctx, &o.owner, chatapi.Reauth{Password: "correct horse"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("the old password: %v", err)
	}
	proof := check(t, o, o.owner, second)
	third := addPasskey(t, o, o.owner, proof)
	if _, err := o.core.BeginPasskey(ctx, &o.owner, proof); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a check used twice: %v", err)
	}
	// Another user's passkey, or a check begun for another, proves nothing.
	bobs := addPasskey(t, o, o.member, chatapi.Reauth{})
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskeyCheck(ctx, o.member))
	if _, err := o.core.BeginPasskey(ctx, &o.owner, chatapi.Reauth{Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, bobs, start.Options)}}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob's check for ana: %v", err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskeyCheck(ctx, o.owner))
	bobs.UserHandle = third.UserHandle
	if _, err := bobs.SignIn([]byte(start.Options)); err == nil {
		t.Fatal("bob's passkey answered a check of ana's passkeys")
	}
	// Nor does a sign-in's ceremony, nor a check's sign in.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.BeginPasskey(ctx, &o.owner, chatapi.Reauth{Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, first, start.Options)}}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a sign-in's ceremony as a check: %v", err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskeyCheck(ctx, o.owner))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, first, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a check's ceremony signing in: %v", err)
	}
	// A counter gone back proves nothing.
	count := second.Count
	second.Count = 0
	if _, err := o.core.BeginPasskey(ctx, &o.owner, check(t, o, o.owner, second)); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a count gone back: %v", err)
	}
	second.Count = count + 10

	// Setting a password again wants a passkey too.
	if err := o.core.SetPassword(ctx, o.owner, chatapi.PasswordChange{New: "battery staple"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a password set without proof: %v", err)
	}
	if err := o.core.SetPassword(ctx, o.owner, chatapi.PasswordChange{New: "battery staple", Passkey: check(t, o, o.owner, second).Passkey}); err != nil {
		t.Fatal(err)
	}
}

// A password goes only when two passkeys at least stay; an account never
// ends with no password and fewer than two passkeys (the owner's decision,
// 2026-11-12).
func TestRemovePassword(t *testing.T) {
	o := newOrgWithPasskeys(t)
	ctx := context.Background()
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	ana := chatapi.Reauth{Password: "correct horse"}
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("no passkeys: %v", err)
	}
	first := addPasskey(t, o, o.owner, ana)
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("one passkey: %v", err)
	}
	second := addPasskey(t, o, o.owner, ana)
	if err := o.core.RemovePassword(ctx, o.owner, "wrong horse"); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a wrong password: %v", err)
	}
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("removed twice: %v", err)
	}
	methods := must[chatapi.SignInMethods](t)(o.core.SignInMethods(ctx, o.owner))
	if methods.Password || len(methods.Passkeys) != 2 {
		t.Fatalf("the methods: %+v", methods)
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Handle: "ana", Password: "correct horse", Device: "phone"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("the password removed signs in: %v", err)
	}
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, first, start.Options)}}); err != nil {
		t.Fatalf("a passkey after the password went: %v", err)
	}

	// Two passkeys and no password: neither may go.
	if err := o.core.RemovePasskey(ctx, o.owner, b64.EncodeToString(first.ID)); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("one passkey left without a password: %v", err)
	}
	third := addPasskey(t, o, o.owner, check(t, o, o.owner, second))
	if err := o.core.RemovePasskey(ctx, o.owner, b64.EncodeToString(first.ID)); err != nil {
		t.Fatalf("a third passkey removed: %v", err)
	}
	if err := o.core.RemovePasskey(ctx, o.owner, b64.EncodeToString(third.ID)); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("down to one without a password: %v", err)
	}
	// Refused, it is still there: it signs in.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil, chatapi.Reauth{}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, third, start.Options)}}); err != nil {
		t.Fatalf("a passkey whose removal was refused: %v", err)
	}
	// With a password again, they may go.
	if err := o.core.SetPassword(ctx, o.owner, chatapi.PasswordChange{New: "battery staple", Passkey: check(t, o, o.owner, third).Passkey}); err != nil {
		t.Fatal(err)
	}
	for _, passkey := range []*webauthntest.Authenticator{second, third} {
		if err := o.core.RemovePasskey(ctx, o.owner, b64.EncodeToString(passkey.ID)); err != nil {
			t.Fatalf("with a password: %v", err)
		}
	}
}
