package clientd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	client "goframework.io/app-plugin/client"
	oauth2 "goframework.io/auth-oauth2"
)

// Signing in from the UIs: the daemon reaches the server without a token
// (which lets it sign in, and nothing else), and once signed in keeps the
// device's token (Options.Save) and connects with it.

// dialTime bounds reaching a server to sign in.
const dialTime = 30 * time.Second

// serverFor is the server a sign-in goes to: the one given, else the one
// set up.
func (thisRef *Daemon) serverFor(given string) (string, error) {
	if given = strings.TrimSpace(given); given != "" {
		return given, nil
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.address == "" {
		return "", fmt.Errorf("%w: give the server's address (wss://chat.example.com/clients)", chatapi.ErrInvalid)
	}
	return thisRef.address, nil
}

// dial connects to a server with token (none: to sign in), not again
// when lost.
func (thisRef *Daemon) dial(ctx context.Context, server, token string) (*client.Connection, error) {
	dial, cancel := context.WithTimeout(ctx, dialTime)
	defer cancel()
	connection, err := client.Connect(dial, client.Options{Address: server, Name: "comms-chat-teamd", Version: thisRef.options.Version,
		Token: token, TLS: thisRef.options.TLS, Log: thisRef.log})
	if err != nil {
		return nil, fmt.Errorf("reaching the server at %s: %w", server, err)
	}
	return connection, nil
}

// device names this device at a sign-in.
func (thisRef *Daemon) device(given string) string {
	if given = strings.TrimSpace(given); given != "" {
		return given
	}
	if thisRef.options.Device != "" {
		return thisRef.options.Device
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		return name
	}
	return "device"
}

// adopt takes a sign-in: the token kept, the connection made again with
// it, the cache read again from the server when it held another user's
// org (or another server's).
func (thisRef *Daemon) adopt(ctx context.Context, server, token string, user chatapi.User) error {
	if thisRef.options.Save != nil {
		if err := thisRef.options.Save(server, token); err != nil {
			return fmt.Errorf("keeping this device's token: %w", err)
		}
	}
	thisRef.endCurrent()
	held, err := thisRef.cache.me(ctx)
	if err != nil {
		return err
	}
	thisRef.lock.Lock()
	same := thisRef.address == server && held.ID == user.ID
	thisRef.address, thisRef.token = server, token
	thisRef.lock.Unlock()
	if !same {
		if err := thisRef.cache.reset(ctx); err != nil {
			return err
		}
	}
	thisRef.live.lock.Lock()
	thisRef.live.me = user.ID
	thisRef.live.lock.Unlock()
	thisRef.startConnection()
	return nil
}

func (thisRef *Daemon) SignInOptions(ctx context.Context, server string) (chatapi.SignInOptions, error) {
	server, err := thisRef.serverFor(server)
	if err != nil {
		return chatapi.SignInOptions{}, err
	}
	connection, err := thisRef.dial(ctx, server, "")
	if err != nil {
		return chatapi.SignInOptions{}, err
	}
	defer connection.Close()
	return chatapi.NewServer(connection).SignInOptions(ctx)
}

func (thisRef *Daemon) SignIn(ctx context.Context, in clientapi.SignIn) (chatapi.User, error) {
	server, err := thisRef.serverFor(in.Server)
	if err != nil {
		return chatapi.User{}, err
	}
	if token := strings.TrimSpace(in.Token); token != "" {
		// An admin's token: who it names, from the server.
		connection, err := thisRef.dial(ctx, server, token)
		if err != nil {
			return chatapi.User{}, err
		}
		snapshot, err := chatapi.NewServer(connection).Snapshot(ctx)
		connection.Close()
		if err != nil {
			return chatapi.User{}, err
		}
		return snapshot.Me, thisRef.adopt(ctx, server, token, snapshot.Me)
	}
	connection, err := thisRef.dial(ctx, server, "")
	if err != nil {
		return chatapi.User{}, err
	}
	defer connection.Close()
	var signedIn chatapi.SignedIn
	if strings.TrimSpace(in.Invite) != "" {
		// An invite: the account made, and signed in.
		signedIn, err = chatapi.NewServer(connection).RedeemInvite(ctx, chatapi.Redeem{Code: in.Invite, Handle: in.Handle, Name: in.Name,
			Password: in.Password, Device: thisRef.device(in.Device)})
	} else {
		signedIn, err = chatapi.NewServer(connection).SignIn(ctx, chatapi.SignIn{Handle: in.Handle, Password: in.Password, Code: in.Code,
			Device: thisRef.device(in.Device), Passkey: in.Passkey})
	}
	if err != nil {
		return chatapi.User{}, err
	}
	return signedIn.User, thisRef.adopt(ctx, server, signedIn.Token, signedIn.User)
}

func (thisRef *Daemon) BeginPasskeySignIn(ctx context.Context, server string) (chatapi.PasskeyStart, error) {
	server, err := thisRef.serverFor(server)
	if err != nil {
		return chatapi.PasskeyStart{}, err
	}
	connection, err := thisRef.dial(ctx, server, "")
	if err != nil {
		return chatapi.PasskeyStart{}, err
	}
	defer connection.Close()
	return chatapi.NewServer(connection).BeginPasskey(ctx, chatapi.Reauth{})
}

// providerFlows holds the one provider's flow begun from a UI.
type providerFlows struct {
	lock    sync.Mutex
	current *providerFlow
}

// providerFlow is a provider's flow begun: where the browser comes back
// (loopback), the flow's start, and for a sign-in the server's connection
// without a token and the answer once taken (a code then wanted).
type providerFlow struct {
	start    clientapi.ProviderStart
	server   string
	device   string
	loopback *oauth2.Loopback
	begun    chatapi.SignInWithStart
	signIn   *client.Connection
	answer   *chatapi.SignInWithAnswer
	taken    bool // the provider's answer was taken: the state alone names it now
	finished chan struct{}
}

func (thisRef *providerFlow) close() {
	thisRef.loopback.Close()
	if thisRef.signIn != nil {
		thisRef.signIn.Close()
	}
}

// replace makes flow the current one (nil: none), closing the one before.
func (thisRef *providerFlows) replace(flow *providerFlow) {
	thisRef.lock.Lock()
	old := thisRef.current
	thisRef.current = flow
	thisRef.lock.Unlock()
	if old != nil {
		old.close()
	}
}

// providerTime is how long a provider's page may take in the browser.
const providerTime = 10 * time.Minute

func (thisRef *Daemon) StartProvider(ctx context.Context, start clientapi.ProviderStart) (chatapi.SignInWithStart, error) {
	loopback, err := oauth2.NewLoopback("/signed-in")
	if err != nil {
		return chatapi.SignInWithStart{}, err
	}
	flow := &providerFlow{start: start, loopback: loopback, device: thisRef.device(start.Device)}
	begin := chatapi.SignInWithBegin{Provider: start.Provider, RedirectURL: loopback.RedirectURL}
	if start.Link {
		begin.Reauth = start.Reauth
		flow.begun, err = call(thisRef, func(s chatapi.Server) (chatapi.SignInWithStart, error) { return s.BeginSignInWith(ctx, begin) })
	} else {
		if flow.server, err = thisRef.serverFor(start.Server); err == nil {
			// The connection outlives this call: the sign-in finishes on it.
			if flow.signIn, err = thisRef.dial(context.Background(), flow.server, ""); err == nil {
				flow.begun, err = chatapi.NewServer(flow.signIn).BeginSignInWith(ctx, begin)
			}
		}
	}
	if err != nil {
		flow.close()
		return chatapi.SignInWithStart{}, err
	}
	thisRef.flows.replace(flow)
	time.AfterFunc(providerTime, func() {
		thisRef.flows.lock.Lock()
		stale := thisRef.flows.current == flow
		thisRef.flows.lock.Unlock()
		if stale {
			thisRef.flows.replace(nil)
		}
	})
	if start.Open && thisRef.options.OpenBrowser != nil {
		thisRef.options.OpenBrowser(flow.begun.URL)
	}
	return flow.begun, nil
}

func (thisRef *Daemon) FinishProvider(ctx context.Context, code string) (chatapi.User, error) {
	thisRef.flows.lock.Lock()
	flow := thisRef.flows.current
	thisRef.flows.lock.Unlock()
	if flow == nil {
		return chatapi.User{}, fmt.Errorf("%w: no provider's sign-in begun, or it took too long: begin again", chatapi.ErrInvalid)
	}
	if flow.answer == nil {
		query, err := flow.loopback.Wait(ctx, &oauth2.Flow{State: flow.begun.State})
		if err != nil {
			return chatapi.User{}, fmt.Errorf("waiting for the browser: %w", err)
		}
		if reason := query.Get("error"); reason != "" {
			thisRef.flows.replace(nil)
			return chatapi.User{}, fmt.Errorf("%w: the provider did not sign you in: %s %s", chatapi.ErrSignIn, reason, query.Get("error_description"))
		}
		flow.answer = &chatapi.SignInWithAnswer{State: flow.begun.State, Query: query}
	}
	if flow.start.Link {
		err := callErr(thisRef, func(s chatapi.Server) error { return s.LinkSignInWith(ctx, *flow.answer) })
		thisRef.flows.replace(nil)
		if err != nil {
			return chatapi.User{}, err
		}
		state, err := thisRef.State(ctx)
		return state.Me, err
	}
	in := chatapi.SignIn{Device: flow.device, With: flow.answer}
	if flow.taken {
		in.With, in.Code = &chatapi.SignInWithAnswer{State: flow.answer.State}, code
	}
	signedIn, err := chatapi.NewServer(flow.signIn).SignIn(ctx, in)
	if errors.Is(err, chatapi.ErrCodeNeeded) {
		flow.taken = true
		return chatapi.User{}, err
	}
	if err != nil {
		if !flow.taken {
			thisRef.flows.replace(nil) // the answer is spent
		}
		return chatapi.User{}, err
	}
	thisRef.flows.replace(nil)
	return signedIn.User, thisRef.adopt(ctx, flow.server, signedIn.Token, signedIn.User)
}

func (thisRef *Daemon) SignOut(ctx context.Context) error {
	// This device's token revoked at the server, when it is reachable:
	// else the token lives there until an admin or another device of the
	// user's revokes it (Devices lists it).
	if server, ok := thisRef.online(); ok {
		devices, err := server.Devices(ctx)
		if err == nil {
			for _, device := range devices {
				if device.Current {
					err = server.RevokeDevice(ctx, device.ID)
				}
			}
		}
		if err != nil && thisRef.options.Warnf != nil {
			thisRef.options.Warnf("clientd: signing out at the server: %v", err)
		}
	}
	thisRef.lock.Lock()
	server := thisRef.address
	thisRef.lock.Unlock()
	if thisRef.options.Save != nil {
		if err := thisRef.options.Save(server, ""); err != nil {
			return fmt.Errorf("dropping this device's token: %w", err)
		}
	}
	thisRef.endCurrent()
	thisRef.lock.Lock()
	thisRef.token = ""
	thisRef.lock.Unlock()
	thisRef.live.lock.Lock()
	thisRef.live.me = ""
	thisRef.live.lock.Unlock()
	if err := thisRef.cache.reset(ctx); err != nil {
		return err
	}
	thisRef.startConnection()
	return nil
}

func (thisRef *Daemon) UpdateProfile(ctx context.Context, update chatapi.ProfileUpdate) (chatapi.User, error) {
	return call(thisRef, func(s chatapi.Server) (chatapi.User, error) { return s.UpdateProfile(ctx, update) })
}

func (thisRef *Daemon) Devices(ctx context.Context) ([]chatapi.Device, error) {
	return call(thisRef, func(s chatapi.Server) ([]chatapi.Device, error) { return s.Devices(ctx) })
}

func (thisRef *Daemon) RevokeDevice(ctx context.Context, id string) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.RevokeDevice(ctx, id) })
}

func (thisRef *Daemon) SetNotify(ctx context.Context, notify chatapi.ChannelNotify) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.SetNotify(ctx, notify) })
}

func (thisRef *Daemon) SetDoNotDisturb(ctx context.Context, dnd chatapi.DoNotDisturb) error {
	return callErr(thisRef, func(s chatapi.Server) error { return s.SetDoNotDisturb(ctx, dnd) })
}
