package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/auth-oidc/oidctest"
	totp "goframework.io/auth-totp"
	jose "goframework.io/cryptography-jose"
)

// browse follows the address a sign-in began at, as a browser would, to
// where the provider sends it back: the answer the redirect takes.
func browse(t *testing.T, start chatapi.SignInWithStart) chatapi.SignInWithAnswer {
	t.Helper()
	query, err := oidctest.Browse(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	return chatapi.SignInWithAnswer{State: start.State, Query: query}
}

// newOrgWithProvider is an org whose users may sign in with an OpenID
// provider on loopback (auth-oidc's oidctest).
func newOrgWithProvider(t *testing.T) (org, *oidctest.Provider) {
	t.Helper()
	provider := oidctest.New(t, oidctest.Settings{ClientID: "chat", ClientSecret: "not a secret"})
	o := newOrgWith(t, Options{SignInWith: []Provider{{Name: "Example", Issuer: provider.Issuer, ClientID: provider.ClientID, ClientSecret: provider.ClientSecret}}})
	return o, provider
}

const redirect = "http://127.0.0.1:41999/callback"

func TestSignInWith(t *testing.T) {
	o, provider := newOrgWithProvider(t)
	ctx := context.Background()
	signIn := func(start chatapi.SignInWithStart) (chatapi.SignedIn, error) {
		return o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", With: ptr(browse(t, start))})
	}

	// Nobody is linked: the provider's account signs no one in.
	provider.As("subject-ana")
	start := must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if _, err := signIn(start); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("an account linked to no one: %v", err)
	}

	// Ana links hers while signed in, then signs in with it.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, &o.owner, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if err := o.core.LinkSignInWith(ctx, o.owner, browse(t, start)); err != nil {
		t.Fatal(err)
	}
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	signedIn, err := signIn(start)
	if err != nil {
		t.Fatal(err)
	}
	if actor, err := o.core.Authenticate(ctx, signedIn.Token); err != nil || actor.UserID != o.owner.UserID {
		t.Fatalf("the new token: %+v, %v", actor, err)
	}
	// An answer is good once.
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", With: &chatapi.SignInWithAnswer{State: start.State}}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("the same answer again: %v", err)
	}
	// A link flow does not sign in, nor a sign-in flow link.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, &o.owner, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if _, err := signIn(start); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a link's flow signing in: %v", err)
	}
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if err := o.core.LinkSignInWith(ctx, o.owner, browse(t, start)); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a sign-in's flow linking: %v", err)
	}
	// Bob cannot take ana's account.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, &o.member, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if err := o.core.LinkSignInWith(ctx, o.member, browse(t, start)); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("another user's account linked: %v", err)
	}
	// Nor finish her link.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, &o.owner, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if err := o.core.LinkSignInWith(ctx, o.member, browse(t, start)); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("another user's link finished: %v", err)
	}

	// An ID token not the flow's (another nonce) is refused.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	provider.Change(func(_ *jose.Claims, extra map[string]any) { extra["nonce"] = "another" })
	if _, err := signIn(start); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("another nonce: %v", err)
	}
	// An answer of another state is not the flow's.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	answer := browse(t, start)
	answer.Query["state"] = []string{"forged"}
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", With: &answer}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("an answer of another state: %v", err)
	}

	methods := must[chatapi.SignInMethods](t)(o.core.SignInMethods(ctx, o.owner))
	if len(methods.Providers) != 1 || len(methods.Linked) != 1 || methods.Linked[0].Provider != "Example" {
		t.Fatalf("the methods: %+v", methods)
	}
	// Unlinked, it signs in no one again.
	if err := o.core.UnlinkSignInWith(ctx, o.owner, "Example"); err != nil {
		t.Fatal(err)
	}
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if _, err := signIn(start); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("an account unlinked: %v", err)
	}
}

func TestSignInWithChecks(t *testing.T) {
	o, _ := newOrgWithProvider(t)
	ctx := context.Background()
	for _, address := range []string{"https://127.0.0.1:4000/cb", "http://example.com:4000/cb", "http://127.0.0.1/cb", "http://127.0.0.1:4000/cb?x=1", "http://10.0.0.1:4000/cb"} {
		if _, err := o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: address}); !errors.Is(err, chatapi.ErrInvalid) {
			t.Errorf("the redirect %s: %v", address, err)
		}
	}
	if _, err := o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Nobody", RedirectURL: redirect}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Errorf("a provider the server does not have: %v", err)
	}
	if _, err := o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: "http://[::1]:4000/cb"}); err != nil {
		t.Errorf("an IPv6 loopback redirect: %v", err)
	}
}

// A user with two-step sign-in on gives their code after the provider:
// the sign-in waits for it, once.
func TestSignInWithTwoStep(t *testing.T) {
	o, provider := newOrgWithProvider(t)
	ctx := context.Background()
	provider.As("subject-ana")
	start := must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, &o.owner, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if err := o.core.LinkSignInWith(ctx, o.owner, browse(t, start)); err != nil {
		t.Fatal(err)
	}
	key := turnTwoStepOn(t, o)

	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", With: ptr(browse(t, start))}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("without the code: %v", err)
	}
	*o.clock = o.clock.Add(30 * time.Second) // the code confirming two-step was this step's
	code := must[string](t)(key.Code(*o.clock))
	signedIn, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", Code: code, With: &chatapi.SignInWithAnswer{State: start.State}})
	if err != nil || signedIn.User.ID != o.owner.UserID {
		t.Fatalf("with the code: %+v, %v", signedIn, err)
	}
}

func ptr[T any](value T) *T { return &value }

// turnTwoStepOn turns two-step sign-in on for the owner (a password set
// first), returning the app's key.
func turnTwoStepOn(t *testing.T, o org) totp.Key {
	t.Helper()
	ctx := context.Background()
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	begun := must[chatapi.TwoStepKey](t)(o.core.StartTwoStep(ctx, o.owner))
	key, err := totp.ParseURI(begun.URI)
	if err != nil {
		t.Fatal(err)
	}
	code := must[string](t)(key.Code(*o.clock))
	if _, err := o.core.ConfirmTwoStep(ctx, o.owner, code); err != nil {
		t.Fatal(err)
	}
	return key
}

// Linking a provider asks the password again; with none, one of the
// user's passkeys (the owner's decision, 2026-11-12).
func TestSignInWithLinkReauth(t *testing.T) {
	provider := oidctest.New(t, oidctest.Settings{ClientID: "chat", ClientSecret: "not a secret"})
	o := newOrgWith(t, Options{SignInWith: []Provider{{Name: "Example", Issuer: provider.Issuer, ClientID: provider.ClientID, ClientSecret: provider.ClientSecret}},
		Passkeys: &PasskeySettings{ID: testRPID, Name: "Acme", Origins: []string{testOrigin}}})
	ctx := context.Background()
	provider.As("subject-ana")
	if err := o.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	begin := func(reauth *chatapi.Reauth) (chatapi.SignInWithStart, error) {
		return o.core.BeginSignInWith(ctx, &o.owner, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect, Reauth: reauth})
	}
	for name, reauth := range map[string]*chatapi.Reauth{"none": nil, "empty": {}, "wrong": {Password: "wrong horse"}} {
		if _, err := begin(reauth); !errors.Is(err, chatapi.ErrForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	start := must[chatapi.SignInWithStart](t)(begin(&chatapi.Reauth{Password: "correct horse"}))
	if err := o.core.LinkSignInWith(ctx, o.owner, browse(t, start)); err != nil {
		t.Fatal(err)
	}
	// A client signing in proves nothing first: the provider does.
	start = must[chatapi.SignInWithStart](t)(o.core.BeginSignInWith(ctx, nil, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: redirect}))
	if _, err := o.core.SignIn(ctx, chatapi.SignIn{Device: "phone", With: ptr(browse(t, start))}); err != nil {
		t.Fatal(err)
	}

	// No password: a passkey of hers.
	ana := chatapi.Reauth{Password: "correct horse"}
	addPasskey(t, o, o.owner, ana)
	second := addPasskey(t, o, o.owner, ana)
	if err := o.core.RemovePassword(ctx, o.owner, "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := begin(&ana); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("the old password: %v", err)
	}
	if _, err := begin(ptr(check(t, o, o.owner, second))); err != nil {
		t.Fatalf("a passkey's check: %v", err)
	}
}
