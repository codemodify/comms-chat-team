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

	// Ana registers one while signed in.
	start := must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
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
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.member))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, passkey, start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a passkey registered twice: %v", err)
	}
	passkey.UserHandle = anas
	// Nor finished by another user.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
	if _, err := o.core.FinishPasskey(ctx, o.member, chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: register(t, newAuthenticator(t), start.Options)}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("another user's ceremony: %v", err)
	}

	// A client without a token signs in with it, as ana.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	signedIn, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}})
	if err != nil {
		t.Fatal(err)
	}
	if actor, err := o.core.Authenticate(ctx, signedIn.Token); err != nil || actor.UserID != o.owner.UserID {
		t.Fatalf("the new token: %+v, %v", actor, err)
	}
	// A registration's ceremony does not sign in.
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, &o.owner))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a registration's ceremony signing in: %v", err)
	}
	// A count that goes back is refused (a copied authenticator?).
	passkey.Count = 0
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a count gone back: %v", err)
	}
	passkey.Count = 10
	// A passkey of nobody's is refused.
	stranger := newAuthenticator(t)
	stranger.UserHandle = passkey.UserHandle
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, stranger, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey not registered: %v", err)
	}

	// With two-step sign-in on, the code is wanted after the passkey.
	key := turnTwoStepOn(t, o)
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	answer := chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &answer}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("without the code: %v", err)
	}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Code: "000000", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong code: %v", err)
	}
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	answer = chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &answer}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("without the code: %v", err)
	}
	*o.clock = o.clock.Add(60e9)
	code := must[string](t)(key.Code(*o.clock))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Code: code, Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony}}); err != nil {
		t.Fatalf("with the code: %v", err)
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
	start = must[chatapi.PasskeyStart](t)(o.core.BeginPasskey(ctx, nil))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Passkey: &chatapi.PasskeyAnswer{Ceremony: start.Ceremony, Response: answerSignIn(t, passkey, start.Options)}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a passkey removed: %v", err)
	}
}

func TestPasskeysOff(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.BeginPasskey(ctx, nil); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("passkeys not set up: %v", err)
	}
	if _, err := Open(":memory:", Options{Passkeys: &PasskeySettings{ID: "example.com", Origins: []string{"http://example.com"}}}); err == nil {
		t.Fatal("an http origin that is not localhost was taken")
	}
}
