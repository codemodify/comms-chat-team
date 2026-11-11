package core

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	totp "goframework.io/auth-totp"
	jose "goframework.io/cryptography-jose"
)

// fakeProvider is an OpenID Connect provider on loopback, for the tests
// alone: it signs in whoever the test says (subject), at once, as a
// browser that went through its pages would come back. auth-oidc ships no
// test provider an application can import (ledger R76): this is the
// smallest one, the code flow only.
type fakeProvider struct {
	server *httptest.Server
	signer *jose.Signer

	lock    sync.Mutex
	subject string            // who signs in next
	codes   map[string]string // code → nonce
	nonce   string            // set: the next ID token carries this nonce instead
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.ES256, key, "k1")
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{signer: signer, codes: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		issuer := p.server.URL
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"ES256"}, "code_challenge_methods_supported": []string{"S256"},
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.NewKeySet(signer.Public()))
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		code := "code-" + query.Get("state")
		p.lock.Lock()
		p.codes[code] = query.Get("nonce")
		p.lock.Unlock()
		back := url.Values{"code": {code}, "state": {query.Get("state")}}
		http.Redirect(w, r, query.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		p.lock.Lock()
		nonce, ok := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		subject := p.subject
		if p.nonce != "" {
			nonce, p.nonce = p.nonce, ""
		}
		p.lock.Unlock()
		if !ok || r.Form.Get("code_verifier") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		now := time.Now()
		nonceJSON, _ := json.Marshal(nonce)
		idToken, err := jose.SignJWT(signer, jose.Claims{Issuer: p.server.URL, Subject: subject, Audience: []string{"chat"},
			Expiry: now.Add(time.Hour), IssuedAt: now, Extra: map[string]json.RawMessage{"nonce": nonceJSON}}, nil, jose.Header{})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at-" + subject, "token_type": "Bearer", "expires_in": 3600, "id_token": idToken})
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

// as makes the next sign-in subject's.
func (thisRef *fakeProvider) as(subject string) {
	thisRef.lock.Lock()
	thisRef.subject = subject
	thisRef.lock.Unlock()
}

// browse follows the address a sign-in began at, as a browser would, to
// where the provider sends it back: the answer the redirect takes.
func browse(t *testing.T, start chatapi.SignInWithStart) chatapi.SignInWithAnswer {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	back, err := url.Parse(response.Header.Get("Location"))
	if err != nil || response.StatusCode != http.StatusFound {
		t.Fatalf("the provider answered %d, %q", response.StatusCode, response.Header.Get("Location"))
	}
	return chatapi.SignInWithAnswer{State: start.State, Query: back.Query()}
}

func newOrgWithProvider(t *testing.T) (org, *fakeProvider) {
	t.Helper()
	provider := newFakeProvider(t)
	o := newOrgWith(t, Options{SignInWith: []Provider{{Name: "Example", Issuer: provider.server.URL, ClientID: "chat", ClientSecret: "not a secret"}}})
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
	provider.as("subject-ana")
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
	provider.lock.Lock()
	provider.nonce = "another"
	provider.lock.Unlock()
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
	provider.as("subject-ana")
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
