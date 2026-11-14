package server

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	client "goframework.io/app-plugin/client"
)

// watcher is a client taking the presence state and the typing events.
type watcher struct {
	server     chatapi.Server
	connection *client.Connection
	lock       sync.Mutex
	presence   []chatapi.Presence
	typing     chan chatapi.Typing
}

func watch(t *testing.T, address, token string) *watcher {
	t.Helper()
	w := &watcher{typing: make(chan chatapi.Typing, 16)}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "test", Version: "test", Token: token},
		client.OnState(chatapi.PresenceStateName, func(_ context.Context, list []chatapi.Presence) {
			w.lock.Lock()
			w.presence = list
			w.lock.Unlock()
		}),
		client.OnEvent(chatapi.TypingEvent, func(_ context.Context, typing chatapi.Typing) { w.typing <- typing }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	w.server, w.connection = chatapi.NewServer(connection), connection
	return w
}

// stateOf waits until the watcher sees userID in state.
func (thisRef *watcher) waitFor(t *testing.T, userID string, state chatapi.PresenceState) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		thisRef.lock.Lock()
		found := chatapi.PresenceOffline
		for _, p := range thisRef.presence {
			if p.UserID == userID {
				found = p.State
			}
		}
		list := thisRef.presence
		thisRef.lock.Unlock()
		if found == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is not %s: %+v", userID, state, list)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestPresence: a user is online while a device of theirs is connected,
// away when every one is, busy with do-not-disturb on, offline (left out)
// when none is.
func TestPresence(t *testing.T) {
	address, ownerToken, memberToken, c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ana := watch(t, address, ownerToken)
	bob := watch(t, address, memberToken)
	anaID, _ := c.Authenticate(ctx, ownerToken)
	bobID, _ := c.Authenticate(ctx, memberToken)
	ana.waitFor(t, bobID.UserID, chatapi.PresenceOnline)
	bob.waitFor(t, anaID.UserID, chatapi.PresenceOnline)

	if err := bob.server.SetAway(ctx, true); err != nil {
		t.Fatal(err)
	}
	ana.waitFor(t, bobID.UserID, chatapi.PresenceAway)
	// Another device of bob's, not away: online again.
	bobPhone := watch(t, address, memberToken)
	ana.waitFor(t, bobID.UserID, chatapi.PresenceOnline)
	bobPhone.connection.Close()
	ana.waitFor(t, bobID.UserID, chatapi.PresenceAway)

	if err := ana.server.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{On: true}); err != nil {
		t.Fatal(err)
	}
	bob.waitFor(t, anaID.UserID, chatapi.PresenceBusy)
	if err := ana.server.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{On: false}); err != nil {
		t.Fatal(err)
	}
	bob.waitFor(t, anaID.UserID, chatapi.PresenceOnline)

	bob.connection.Close()
	ana.waitFor(t, bobID.UserID, chatapi.PresenceOffline)
}

// TestTyping: a member's typing is told to the channel's members
// connected, by the server's word on who types; a non-member's is refused.
func TestTyping(t *testing.T) {
	address, ownerToken, memberToken, c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ana := watch(t, address, ownerToken)
	bob := watch(t, address, memberToken)
	anaID, _ := c.Authenticate(ctx, ownerToken)
	channel, err := ana.server.CreateChannel(ctx, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := bob.server.Typing(ctx, chatapi.Typing{ChannelID: channel.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a non-member typing: %v", err)
	}
	if err := bob.server.JoinChannel(ctx, channel.ID); err != nil {
		t.Fatal(err)
	}
	if err := ana.server.Typing(ctx, chatapi.Typing{ChannelID: channel.ID, TopicID: "t1", UserID: "someone else"}); err != nil {
		t.Fatal(err)
	}
	select {
	case typing := <-bob.typing:
		if typing.UserID != anaID.UserID || typing.ChannelID != channel.ID || typing.TopicID != "t1" {
			t.Fatalf("told %+v", typing)
		}
	case <-ctx.Done():
		t.Fatal("bob was not told ana types")
	}
}

// TestAccountOverTheProtocol: the profile, the devices and their
// revoking, the preferences, and the sign-in options a client without a
// token may ask.
func TestAccountOverTheProtocol(t *testing.T) {
	address, ownerToken, _, c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	received := make(chan chatapi.Event, 64)
	ana, connection, err := connect(t, address, ownerToken, received)
	if err != nil {
		t.Fatal(err)
	}
	signingIn, _, err := connect(t, address, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if options, err := signingIn.SignInOptions(ctx); err != nil || len(options.Providers) != 0 || options.Passkeys {
		t.Fatalf("the sign-in options: %+v, %v", options, err)
	}
	for name, call := range map[string]func() error{
		"Devices":         func() error { _, err := signingIn.Devices(ctx); return err },
		"RevokeDevice":    func() error { return signingIn.RevokeDevice(ctx, "x") },
		"UpdateProfile":   func() error { _, err := signingIn.UpdateProfile(ctx, chatapi.ProfileUpdate{}); return err },
		"Typing":          func() error { return signingIn.Typing(ctx, chatapi.Typing{ChannelID: "x"}) },
		"SetAway":         func() error { return signingIn.SetAway(ctx, true) },
		"SetNotify":       func() error { return signingIn.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: "x"}) },
		"SetDoNotDisturb": func() error { return signingIn.SetDoNotDisturb(ctx, chatapi.DoNotDisturb{}) },
	} {
		if err := call(); !errors.Is(err, chatapi.ErrForbidden) {
			t.Errorf("%s without a token: %v", name, err)
		}
	}

	name := "Ana Ionescu"
	if user, err := ana.UpdateProfile(ctx, chatapi.ProfileUpdate{Name: &name}); err != nil || user.Name != name {
		t.Fatalf("the profile: %+v, %v", user, err)
	}
	channel, err := ana.CreateChannel(ctx, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ana.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: channel.ID, Level: "loud"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("an unknown level: %v", err)
	}
	if err := ana.SetNotify(ctx, chatapi.ChannelNotify{ChannelID: channel.ID, Level: chatapi.NotifyNone}); err != nil {
		t.Fatal(err)
	}
	for told := false; !told; {
		select {
		case event := <-received:
			told = event.Kind == chatapi.PrefsChanged && event.Prefs.Level(channel.ID) == chatapi.NotifyNone
		case <-ctx.Done():
			t.Fatal("the preferences' change was not told")
		}
	}
	if snapshot, err := ana.Snapshot(ctx); err != nil || snapshot.Prefs.Level(channel.ID) != chatapi.NotifyNone {
		t.Fatalf("the snapshot's preferences: %+v, %v", snapshot.Prefs, err)
	}

	phone, err := c.IssueToken(ctx, "ana", "phone")
	if err != nil {
		t.Fatal(err)
	}
	devices, err := ana.Devices(ctx)
	if err != nil || len(devices) != 2 || devices[0].Name != "phone" || devices[0].Current || !devices[1].Current {
		t.Fatalf("the devices: %+v, %v", devices, err)
	}
	if err := ana.RevokeDevice(ctx, devices[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := connect(t, address, phone, nil); err == nil {
		t.Fatal("a revoked device's token was admitted")
	}
	// Revoking the device asking signs it out: its connection ends.
	if err := ana.RevokeDevice(ctx, devices[1].ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-connection.Done():
	case <-ctx.Done():
		t.Fatal("the revoked device stays connected")
	}
}
