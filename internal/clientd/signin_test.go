package clientd

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	password "goframework.io/auth-password"
	"goframework.io/auth-oidc/oidctest"
	totp "goframework.io/auth-totp"
	client "goframework.io/app-plugin/client"
)

var cheapPasswords = password.Policy{Memory: 1024, Passes: 1, Lanes: 1}

// saved records what the daemon keeps of its sign-ins (Options.Save).
type saved struct {
	lock          sync.Mutex
	server, token string
	times         int
}

func (thisRef *saved) save(server, token string) error {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.server, thisRef.token, thisRef.times = server, token, thisRef.times+1
	return nil
}

func (thisRef *saved) get() (string, string) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.server, thisRef.token
}

// signedOutDaemon is a daemon for the server, with no token: signed out.
func signedOutDaemon(t *testing.T, s *testServer, options Options) *Daemon {
	t.Helper()
	options.Cache, options.Server, options.Version = filepath.Join(t.TempDir(), "client.db"), s.address, "test"
	options.Warnf = func(format string, args ...any) { t.Logf(format, args...) }
	d, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	d.Start()
	return d
}

func connectionIs(t *testing.T, d *Daemon, want clientapi.ConnectionState) func() bool {
	return func() bool { return state(t, d).Connection.State == want }
}

// TestSignInFromAUI: a daemon signed out signs in for a UI (a password
// and the two-step code), keeps the token, connects; signs out (the
// token revoked, the cache emptied); a second user signs in on the same
// daemon and sees their org, not the first one's.
func TestSignInFromAUI(t *testing.T) {
	s := newServerWith(t, core.Options{Passwords: cheapPasswords})
	ctx := context.Background()
	ana, _, err := s.core.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.core.AddUser(ctx, core.NewUser{Handle: "bob"}, "laptop"); err != nil {
		t.Fatal(err)
	}
	for handle, pw := range map[string]string{"ana": "correct horse", "bob": "battery staple"} {
		if err := s.core.ResetPassword(ctx, handle, pw); err != nil {
			t.Fatal(err)
		}
	}
	anaActor := core.Actor{UserID: ana.ID, DeviceID: "x"}
	if _, err := s.core.CreateChannel(ctx, anaActor, chatapi.NewChannel{Name: "ana-only", Private: true}); err != nil {
		t.Fatal(err)
	}
	started, err := s.core.StartTwoStep(ctx, anaActor)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := totp.ParseURI(started.URI)
	code, _ := key.Code(time.Now())
	if _, err := s.core.ConfirmTwoStep(ctx, anaActor, code); err != nil {
		t.Fatal(err)
	}

	keep := &saved{}
	d := signedOutDaemon(t, s, Options{Save: keep.save, Device: "desk"})
	if got := state(t, d).Connection; got.State != clientapi.SignedOut || !got.SignInWanted() {
		t.Fatalf("with no token: %+v", got)
	}
	if options, err := d.SignInOptions(ctx, ""); err != nil || options.Passkeys {
		t.Fatalf("the sign-in options: %+v, %v", options, err)
	}
	if _, err := d.SignIn(ctx, clientapi.SignIn{Handle: "ana", Password: "wrong horse"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong password: %v", err)
	}
	if _, err := d.SignIn(ctx, clientapi.SignIn{Handle: "ana", Password: "correct horse"}); !errors.Is(err, chatapi.ErrCodeNeeded) {
		t.Fatalf("no code: %v", err)
	}
	time.Sleep(time.Until(time.Now().Truncate(30 * time.Second).Add(30 * time.Second))) // a code of the next step: each is taken once
	code, _ = key.Code(time.Now())
	user, err := d.SignIn(ctx, clientapi.SignIn{Handle: "ana", Password: "correct horse", Code: code})
	if err != nil || user.Handle != "ana" {
		t.Fatalf("signing in: %+v, %v", user, err)
	}
	if server, token := keep.get(); server != s.address || token == "" {
		t.Fatalf("kept %q %q", server, token)
	}
	waitFor(t, "online as ana", online(t, d))
	if got := state(t, d); got.Me.Handle != "ana" || len(got.Channels) != 1 {
		t.Fatalf("ana's state: %+v", got)
	}
	// The key for the web UI comes as a QR code too (a PNG data: URI).
	begun, err := d.StartTwoStep(ctx)
	if err != nil || !strings.HasPrefix(begun.QR, "data:image/png;base64,") {
		t.Fatalf("the key's QR code: %.40q, %v", begun.QR, err)
	}
	devices, err := d.Devices(ctx)
	if err != nil || len(devices) != 2 || !devices[0].Current || devices[0].Name != "desk" {
		t.Fatalf("the devices: %+v, %v", devices, err)
	}

	if err := d.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	if got := state(t, d); got.Connection.State != clientapi.SignedOut || got.Known || len(got.Channels) != 0 {
		t.Fatalf("signed out: %+v", got)
	}
	if _, token := keep.get(); token != "" {
		t.Fatalf("the token kept after signing out: %q", token)
	}
	if left, _ := s.core.Devices(ctx, anaActor); len(left) != 1 {
		t.Fatalf("the device was not revoked: %+v", left)
	}

	if _, err := d.SignIn(ctx, clientapi.SignIn{Handle: "bob", Password: "battery staple"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "online as bob", online(t, d))
	if got := state(t, d); got.Me.Handle != "bob" || len(got.Channels) != 0 {
		t.Fatalf("bob's state holds ana's: %+v", got)
	}
}

// TestSignedOutWhenRefused: a device revoked elsewhere is signed out at
// its next connection, and says why.
func TestSignedOutWhenRefused(t *testing.T) {
	s, d, _, ana := setup(t)
	ctx := context.Background()
	devices, err := s.core.Devices(ctx, ana)
	if err != nil || len(devices) != 1 {
		t.Fatalf("%+v, %v", devices, err)
	}
	if err := s.core.RevokeDevice(ctx, ana, devices[0].ID); err != nil {
		t.Fatal(err)
	}
	s.stop()
	s.start()
	waitFor(t, "signed out", connectionIs(t, d, clientapi.SignedOut))
	if got := state(t, d).Connection; got.Error == "" {
		t.Fatalf("no reason told: %+v", got)
	}
}

// TestProviderFromAUI: a provider's sign-in begun from a UI, the browser
// (the test's) coming back to the daemon's port; linking first, while
// signed in.
func TestProviderFromAUI(t *testing.T) {
	provider := oidctest.New(t, oidctest.Settings{ClientID: "chat", ClientSecret: "not a secret"})
	s := newServerWith(t, core.Options{Passwords: cheapPasswords,
		SignInWith: []core.Provider{{Name: "Example", Issuer: provider.Issuer, ClientID: provider.ClientID, ClientSecret: provider.ClientSecret}}})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, token, err := s.core.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	provider.As("subject-ana")
	// No test opens a browser: the test's follows the provider's page and
	// comes back to the redirect, as a browser would.
	opened := 0
	browser := func(address string) bool {
		opened++
		go func() {
			query, err := oidctest.Browse(address)
			if err != nil {
				t.Error(err)
				return
			}
			parsed, _ := url.Parse(address)
			if response, err := http.Get(parsed.Query().Get("redirect_uri") + "?" + query.Encode()); err == nil {
				response.Body.Close()
			}
		}()
		return true
	}
	keep := &saved{}
	d := signedOutDaemon(t, s, Options{Save: keep.save, OpenBrowser: browser})
	// An admin's token, as the sign-in screen takes one.
	if user, err := d.SignIn(ctx, clientapi.SignIn{Token: token}); err != nil || user.Handle != "ana" {
		t.Fatalf("an admin's token: %+v, %v", user, err)
	}
	waitFor(t, "online", online(t, d))
	if _, err := d.StartProvider(ctx, clientapi.ProviderStart{Provider: "Example", Link: true, Open: true, Reauth: &chatapi.Reauth{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.FinishProvider(ctx, ""); err != nil {
		t.Fatalf("linking: %v", err)
	}
	if err := d.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	start, err := d.StartProvider(ctx, clientapi.ProviderStart{Provider: "Example", Open: true})
	if err != nil || start.URL == "" {
		t.Fatalf("%+v, %v", start, err)
	}
	user, err := d.FinishProvider(ctx, "")
	if err != nil || user.Handle != "ana" {
		t.Fatalf("signing in through the provider: %+v, %v", user, err)
	}
	waitFor(t, "online after the provider", online(t, d))
	if opened != 2 {
		t.Fatalf("the browser opened %d times", opened)
	}
	if _, err := d.FinishProvider(ctx, ""); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a flow finished twice: %v", err)
	}
}

// TestPresenceAndTypingToUIs: the daemon passes the server's presence and
// others' typing on to its UIs as states; it is away while no UI is
// connected.
func TestPresenceAndTypingToUIs(t *testing.T) {
	s, d, general, ana := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, bobToken, _ := s.core.AddUser(ctx, core.NewUser{Handle: "bob"}, "phone")
	bob, _ := s.core.Authenticate(ctx, bobToken)
	s.core.JoinChannel(ctx, bob, general.ID)
	bobs, err := client.Connect(ctx, client.Options{Address: s.address, Name: "bob", Version: "test", Token: bobToken})
	if err != nil {
		t.Fatal(err)
	}
	defer bobs.Close()

	var lock sync.Mutex
	var presence []chatapi.Presence
	var typing []chatapi.Typing
	address := serveUIs(t, d)
	stateOf := func(user string) chatapi.PresenceState {
		lock.Lock()
		defer lock.Unlock()
		for _, p := range presence {
			if p.UserID == user {
				return p.State
			}
		}
		return chatapi.PresenceOffline
	}
	uiConnection, err := client.Connect(ctx, client.Options{Address: address, Name: "ui", Version: "test"},
		client.OnState(chatapi.PresenceStateName, func(_ context.Context, list []chatapi.Presence) {
			lock.Lock()
			presence = list
			lock.Unlock()
		}),
		client.OnState(clientapi.TypingStateName, func(_ context.Context, list []chatapi.Typing) {
			lock.Lock()
			typing = list
			lock.Unlock()
		}))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ana online, a UI looking", func() bool { return stateOf(ana.UserID) == chatapi.PresenceOnline })
	waitFor(t, "bob online", func() bool { return stateOf(bob.UserID) == chatapi.PresenceOnline })

	if err := chatapi.NewServer(bobs).Typing(ctx, chatapi.Typing{ChannelID: general.ID}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "bob typing", func() bool {
		lock.Lock()
		defer lock.Unlock()
		return len(typing) == 1 && typing[0].UserID == bob.UserID && typing[0].ChannelID == general.ID
	})
	// Ana's own typing is not shown to her.
	if err := d.Typing(ctx, chatapi.Typing{ChannelID: general.ID}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	lock.Lock()
	if len(typing) != 1 {
		t.Errorf("ana's own typing shown: %+v", typing)
	}
	lock.Unlock()
	waitFor(t, "bob's typing over", func() bool {
		lock.Lock()
		defer lock.Unlock()
		return len(typing) == 0
	})

	if err := d.SetAway(ctx, true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ana away", func() bool { return stateOf(ana.UserID) == chatapi.PresenceAway })
	d.SetAway(ctx, false)
	waitFor(t, "ana back", func() bool { return stateOf(ana.UserID) == chatapi.PresenceOnline })
	uiConnection.Close()
	waitFor(t, "ana away with no UI", d.live.isAway)
}

// TestNotifyLevels: a channel muted calls for nothing, one set to all for
// every message; do-not-disturb silences everything.
func TestNotifyLevels(t *testing.T) {
	s, d, general, _ := setup(t)
	ctx := context.Background()
	_, bobToken, _ := s.core.AddUser(ctx, core.NewUser{Handle: "bob", Name: "Bob"}, "phone")
	bob, _ := s.core.Authenticate(ctx, bobToken)
	s.core.JoinChannel(ctx, bob, general.ID)
	n := 0
	notified := func(text string) bool {
		t.Helper()
		from := state(t, d).LastUpdateID
		n++
		sent, err := s.core.Send(ctx, bob, chatapi.Outgoing{ChannelID: general.ID, Text: text, ClientMsgID: "m" + string(rune('a'+n))})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the message", func() bool { return state(t, d).Channels[0].LastSeq >= sent.Seq })
		updates, _ := d.cache.updates(ctx, from, 100)
		for _, update := range updates {
			if update.Kind == clientapi.Notify {
				return true
			}
		}
		return false
	}
	level := func(l chatapi.NotifyLevel) {
		t.Helper()
		if err := d.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: general.ID, Level: l}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the level", func() bool { return state(t, d).Prefs.Level(general.ID) == l })
	}
	if notified("plain") || !notified("@ana look") {
		t.Fatal("the default: mentions only")
	}
	level(chatapi.NotifyNone)
	if notified("@ana look") {
		t.Fatal("muted, yet called for")
	}
	level(chatapi.NotifyAll)
	if !notified("plain") {
		t.Fatal("all, yet not called for")
	}
	if err := d.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{On: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "do-not-disturb", func() bool { return state(t, d).Prefs.DoNotDisturb.On })
	if notified("@ana look") {
		t.Fatal("do-not-disturb, yet called for")
	}
}
