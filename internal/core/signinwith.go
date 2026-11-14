package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	oidc "goframework.io/auth-oidc"
)

// Provider is an OpenID Connect provider users may sign in through, once
// each has linked their account at it ("Sign in with ..."): its name, as
// the users call it, its issuer (discovered from there), and this server's
// client at it.
type Provider struct {
	Name         string
	Issuer       string
	ClientID     string
	ClientSecret string
	// Scopes are asked besides openid; none are needed: the account is its
	// issuer and subject.
	Scopes []string
}

// flowTime is how long a provider's sign-in may take in the browser;
// codeTime how long a sign-in the provider proved waits for its two-step
// code.
const (
	flowTime = 10 * time.Minute
	codeTime = 5 * time.Minute
)

// providers are the server's providers, each discovered when first used.
type providers struct {
	byName map[string]Provider
	names  []string

	lock       sync.Mutex
	discovered map[string]*oidc.Provider
}

func newProviders(list []Provider) (*providers, error) {
	p := &providers{byName: map[string]Provider{}, discovered: map[string]*oidc.Provider{}}
	for _, provider := range list {
		provider.Name = strings.TrimSpace(provider.Name)
		if provider.Name == "" || provider.Issuer == "" || provider.ClientID == "" {
			return nil, fmt.Errorf("core: a sign-in provider needs a name, an issuer and a client ID (%q)", provider.Name)
		}
		if _, ok := p.byName[provider.Name]; ok {
			return nil, fmt.Errorf("core: two sign-in providers named %q", provider.Name)
		}
		p.byName[provider.Name] = provider
		p.names = append(p.names, provider.Name)
	}
	return p, nil
}

// get returns the provider named, discovering it the first time.
func (thisRef *providers) get(ctx context.Context, name string) (Provider, *oidc.Provider, error) {
	settings, ok := thisRef.byName[name]
	if !ok {
		return Provider{}, nil, fmt.Errorf("%w: no sign-in provider %q on this server", chatapi.ErrNotFound, name)
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if found := thisRef.discovered[name]; found != nil {
		return settings, found, nil
	}
	found, err := oidc.Discover(ctx, nil, settings.Issuer)
	if err != nil {
		return Provider{}, nil, fmt.Errorf("core: discovering the sign-in provider %q: %w", name, err)
	}
	thisRef.discovered[name] = found
	return settings, found, nil
}

// withFlow is a provider's sign-in begun: for a client signing in, or for
// a user linking their account (linkFor). Once the provider proved who it
// is and their two-step code is wanted, verified names the user.
type withFlow struct {
	provider string
	login    *oidc.Login
	flow     *oidc.Flow
	linkFor  string
	verified string
}

// loopbackRedirect checks a redirect is a loopback address of the client's
// machine (RFC 8252 section 7.3), over http: the only redirect a client
// daemon has.
func loopbackRedirect(address string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return invalid("the redirect is http://127.0.0.1:PORT/PATH")
	}
	if ip := net.ParseIP(parsed.Hostname()); ip == nil || !ip.IsLoopback() || parsed.Port() == "" {
		return invalid("the redirect is http://127.0.0.1:PORT/PATH")
	}
	return nil
}

// BeginSignInWith begins a sign-in through a provider: for a client
// signing in (actor nil), or for actor to link their account at it, once
// begin's Reauth proved it is them.
func (thisRef *Core) BeginSignInWith(ctx context.Context, actor *Actor, begin chatapi.SignInWithBegin) (chatapi.SignInWithStart, error) {
	if actor == nil && !thisRef.tries.server() {
		return chatapi.SignInWithStart{}, chatapi.ErrTooManyTries
	}
	if err := loopbackRedirect(begin.RedirectURL); err != nil {
		return chatapi.SignInWithStart{}, err
	}
	settings, provider, err := thisRef.providers.get(ctx, strings.TrimSpace(begin.Provider))
	if err != nil {
		return chatapi.SignInWithStart{}, err
	}
	if actor != nil {
		reauth := chatapi.Reauth{}
		if begin.Reauth != nil {
			reauth = *begin.Reauth
		}
		if err := thisRef.reauthenticate(ctx, *actor, reauth); err != nil {
			return chatapi.SignInWithStart{}, err
		}
	}
	login := provider.Login(oidc.Client{ID: settings.ClientID, Secret: settings.ClientSecret, RedirectURL: begin.RedirectURL, Scopes: settings.Scopes})
	flow, err := login.Begin(ctx)
	if err != nil {
		return chatapi.SignInWithStart{}, fmt.Errorf("core: beginning the sign-in at %q: %w", settings.Name, err)
	}
	pending := withFlow{provider: settings.Name, login: login, flow: flow}
	if actor != nil {
		pending.linkFor = actor.UserID
	}
	if err := thisRef.flows.put(flow.State, pending, time.Now().Add(flowTime)); err != nil {
		return chatapi.SignInWithStart{}, err
	}
	return chatapi.SignInWithStart{URL: flow.URL, State: flow.State}, nil
}

// complete finishes a flow with the provider's answer: the account it
// names, verified (auth-oidc: the code exchanged, the ID token checked).
func (thisRef *Core) complete(ctx context.Context, pending withFlow, answer *chatapi.SignInWithAnswer) (*oidc.IDToken, error) {
	idToken, _, err := pending.login.Complete(ctx, pending.flow, url.Values(answer.Query))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// The provider's refusal, or an answer that is not this flow's:
		// the person tries again from the start.
		return nil, fmt.Errorf("%w: %q did not sign you in: %v", chatapi.ErrSignIn, pending.provider, err)
	}
	return idToken, nil
}

// signInWith signs in by a provider's answer: the user whose linked account
// it names, then their two-step code when it is on.
func (thisRef *Core) signInWith(ctx context.Context, in chatapi.SignIn) (chatapi.SignedIn, error) {
	pending, ok := thisRef.flows.take(in.With.State)
	if !ok || pending.linkFor != "" {
		return chatapi.SignedIn{}, fmt.Errorf("%w: no such sign-in begun, or it took too long: begin again", chatapi.ErrSignIn)
	}
	userID := pending.verified
	if userID == "" {
		if !thisRef.tries.server() {
			return chatapi.SignedIn{}, chatapi.ErrTooManyTries
		}
		idToken, err := thisRef.complete(ctx, pending, in.With)
		if err != nil {
			return chatapi.SignedIn{}, err
		}
		err = thisRef.db.QueryRowContext(ctx, `SELECT user_id FROM linked_accounts WHERE issuer = ? AND subject = ?`, idToken.Issuer, idToken.Subject).Scan(&userID)
		if err != nil {
			if err := notFound(err, ""); errors.Is(err, chatapi.ErrNotFound) {
				return chatapi.SignedIn{}, fmt.Errorf("%w: that %s account is linked to no one here: sign in another way, then link it", chatapi.ErrSignIn, pending.provider)
			}
			return chatapi.SignedIn{}, err
		}
	}
	return thisRef.admit(ctx, userID, in, func(user chatapi.User) error {
		pending.verified = user.ID
		return thisRef.flows.put(in.With.State, pending, time.Now().Add(codeTime))
	})
}

// LinkSignInWith links the account a provider's answer names to actor.
func (thisRef *Core) LinkSignInWith(ctx context.Context, actor Actor, answer chatapi.SignInWithAnswer) error {
	pending, ok := thisRef.flows.take(answer.State)
	if !ok || pending.linkFor != actor.UserID {
		return invalid("no such link begun, or it took too long: begin again")
	}
	idToken, err := thisRef.complete(ctx, pending, &answer)
	if err != nil {
		return err
	}
	return thisRef.update(ctx, func(t *tx) error {
		var owner string
		err := t.QueryRowContext(ctx, `SELECT user_id FROM linked_accounts WHERE issuer = ? AND subject = ?`, idToken.Issuer, idToken.Subject).Scan(&owner)
		switch {
		case err == nil && owner == actor.UserID:
			return nil
		case err == nil:
			return fmt.Errorf("%w: that %s account is linked to another user", chatapi.ErrForbidden, pending.provider)
		case !errors.Is(notFound(err, ""), chatapi.ErrNotFound):
			return err
		}
		_, err = t.ExecContext(ctx, `INSERT INTO linked_accounts (issuer, subject, user_id, provider, added) VALUES (?, ?, ?, ?, ?)`,
			idToken.Issuer, idToken.Subject, actor.UserID, pending.provider, millis(t.now))
		return err
	})
}

// UnlinkSignInWith forgets actor's accounts at the provider named.
func (thisRef *Core) UnlinkSignInWith(ctx context.Context, actor Actor, provider string) error {
	return thisRef.update(ctx, func(t *tx) error {
		result, err := t.ExecContext(ctx, `DELETE FROM linked_accounts WHERE user_id = ? AND provider = ?`, actor.UserID, strings.TrimSpace(provider))
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err == nil && n == 0 {
			return fmt.Errorf("%w: no account at %q linked", chatapi.ErrNotFound, provider)
		}
		return err
	})
}

// SignInMethods tells how actor may sign in.
func (thisRef *Core) SignInMethods(ctx context.Context, actor Actor) (chatapi.SignInMethods, error) {
	s, err := thisRef.secretsOf(ctx, thisRef.db, actor.UserID)
	if err != nil {
		return chatapi.SignInMethods{}, err
	}
	methods := chatapi.SignInMethods{Password: s.password != "", TwoStep: s.key != "", Providers: thisRef.providers.names,
		PasskeysOn: thisRef.party != nil}
	rows, err := thisRef.db.QueryContext(ctx, `SELECT provider, added FROM linked_accounts WHERE user_id = ? ORDER BY added`, actor.UserID)
	if err != nil {
		return methods, err
	}
	defer rows.Close()
	for rows.Next() {
		var linked chatapi.LinkedAccount
		var added int64
		if err := rows.Scan(&linked.Provider, &added); err != nil {
			return methods, err
		}
		linked.Added = fromMillis(added)
		methods.Linked = append(methods.Linked, linked)
	}
	if err := rows.Err(); err != nil {
		return methods, err
	}
	methods.Passkeys, err = thisRef.passkeysOf(ctx, actor.UserID)
	return methods, err
}
