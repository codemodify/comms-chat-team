package bridges

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
)

// Authorizers authorize connectors' accounts through OAuth from a client
// (server.Authorizers): the server registers its app at the platform for
// the client's loopback redirect and exchanges the code, so the account's
// tokens never reach the client. Only Mastodon's accounts are authorized
// so (Bluesky's OAuth needs a public https address: not built).
type Authorizers struct {
	lock  sync.Mutex
	flows map[string]authorizing
	// begin begins a Mastodon authorization (mastodon.Begin; tests set
	// their own).
	begin func(ctx context.Context, instance, redirect string) (*mastodon.Authorization, error)
}

// authorizing is an authorization begun: for whom, of which connector,
// until when.
type authorizing struct {
	userID        string
	connector     string
	authorization *mastodon.Authorization
	expires       time.Time
}

// authorizeFor is how long a browser may take; maxAuthorizing how many
// authorizations are begun at once at most.
const (
	authorizeFor   = 10 * time.Minute
	maxAuthorizing = 64
)

// NewAuthorizers returns the authorizers.
func NewAuthorizers() *Authorizers {
	return &Authorizers{flows: map[string]authorizing{}, begin: mastodon.Begin}
}

// Begin begins authorizing an account of connector, for userID, the
// browser coming back to redirect.
func (thisRef *Authorizers) Begin(ctx context.Context, userID, connector string, settings map[string]string, redirect string) (chatapi.SignInWithStart, error) {
	if connector != mastodon.Name {
		return chatapi.SignInWithStart{}, fmt.Errorf("%w: %s's accounts are not authorized in a browser", chatapi.ErrInvalid, connector)
	}
	authorization, err := thisRef.begin(ctx, settings["instance"], redirect)
	if err != nil {
		return chatapi.SignInWithStart{}, fmt.Errorf("%w: %v", chatapi.ErrInvalid, err)
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	now := time.Now()
	for state, flow := range thisRef.flows {
		if now.After(flow.expires) {
			delete(thisRef.flows, state)
		}
	}
	if len(thisRef.flows) >= maxAuthorizing {
		return chatapi.SignInWithStart{}, chatapi.ErrTooManyTries
	}
	thisRef.flows[authorization.State()] = authorizing{userID: userID, connector: connector, authorization: authorization, expires: now.Add(authorizeFor)}
	return chatapi.SignInWithStart{URL: authorization.URL(), State: authorization.State()}, nil
}

// Finish takes the browser's return to an authorization userID began, once.
func (thisRef *Authorizers) Finish(ctx context.Context, userID, state string, query url.Values) (string, map[string]string, error) {
	thisRef.lock.Lock()
	flow, ok := thisRef.flows[state]
	if ok && flow.userID == userID {
		delete(thisRef.flows, state)
	}
	thisRef.lock.Unlock()
	if !ok || flow.userID != userID || time.Now().After(flow.expires) {
		return "", nil, fmt.Errorf("%w: no authorization begun so, or it took too long: begin again", chatapi.ErrInvalid)
	}
	credentials, err := flow.authorization.Complete(ctx, query)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", chatapi.ErrInvalid, err)
	}
	return flow.connector, credentials, nil
}
