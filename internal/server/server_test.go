package server

import (
	"context"
	"errors"
	"iter"
	"path/filepath"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
)

// serve starts a server for a new org over a Unix socket, and returns its
// address and the tokens of its owner and of a member.
func serve(t *testing.T) (address, ownerToken, memberToken string, c *core.Core) {
	t.Helper()
	return serveWith(t, core.Options{}, Options{})
}

// serveWith is serve with the core's options and the server's.
func serveWith(t *testing.T, coreOptions core.Options, options Options) (address, ownerToken, memberToken string, c *core.Core) {
	t.Helper()
	ctx := context.Background()
	wake := &Wake{}
	coreOptions.Appended = wake.Appended
	c, err := core.Open(":memory:", coreOptions)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, ownerToken, err = c.Init(ctx, "Acme", core.NewUser{Handle: "ana"}, "laptop"); err != nil {
		t.Fatal(err)
	}
	if _, memberToken, err = c.AddUser(ctx, core.NewUser{Handle: "bob"}, "laptop"); err != nil {
		t.Fatal(err)
	}
	address = "unix://" + filepath.ToSlash(filepath.Join(t.TempDir(), "server.sock"))
	served := NewWith(c, options)
	live := served.Live()
	clients := clienthost.NewClients(clienthost.ClientsConfig{Listen: []string{address}, Admit: Admit(c), Kept: Kept(c),
		Connected: live.Connected, Disconnected: live.Disconnected},
		protocol.Implement[chatapi.Server](served, chatapi.Version))
	wake.Follow(clients)
	live.Follow(clients)
	if err := clients.Start(ctx, protocol.Info{Name: "comms-chat-team-server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clients.Stop(context.Background()) })
	return address, ownerToken, memberToken, c
}

// connect connects a client taking the server's events into received,
// following on from a snapshot.
func connect(t *testing.T, address, token string, received chan<- chatapi.Event) (chatapi.Server, *client.Connection, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var parts []client.Part
	for _, kind := range chatapi.EventKinds {
		parts = append(parts, client.OnEvent(string(kind), func(ctx context.Context, event chatapi.Event) {
			cursor, _ := protocol.KeptOf(ctx)
			event.ID = int64(cursor.ID)
			received <- event
		}))
	}
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "test", Version: "test", Token: token,
		Reload: func(ctx context.Context, connection *client.Connection) (protocol.Cursor, error) {
			snapshot, err := chatapi.NewServer(connection).Snapshot(ctx)
			return protocol.Cursor{ID: uint64(snapshot.LastEventID)}, err
		}}, parts...)
	if err != nil {
		return nil, nil, err
	}
	t.Cleanup(func() { connection.Close() })
	return chatapi.NewServer(connection), connection, nil
}

func TestOverTheProtocol(t *testing.T) {
	address, ownerToken, memberToken, c := serve(t)
	if _, _, err := connect(t, address, "a wrong token", nil); err == nil {
		t.Fatal("a wrong token was admitted")
	}
	owner, _, err := connect(t, address, ownerToken, make(chan chatapi.Event, 64))
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan chatapi.Event, 64)
	member, connection, err := connect(t, address, memberToken, received)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	snapshot, err := member.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Me.Handle != "bob" || snapshot.Org.Name != "Acme" {
		t.Fatalf("the snapshot: %+v", snapshot)
	}

	channel, err := owner.CreateChannel(ctx, chatapi.NewChannel{Name: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := member.JoinChannel(ctx, channel.ID); err != nil {
		t.Fatal(err)
	}
	sent, err := owner.Send(ctx, chatapi.Outgoing{ChannelID: channel.ID, Text: "hello **team**", ClientMsgID: "1"})
	if err != nil {
		t.Fatal(err)
	}

	// The member is told what it may see: the channel made public, its own
	// joining, the message; each once, in order.
	var kinds []chatapi.EventKind
	var last int64
	for len(kinds) < 3 {
		select {
		case event := <-received:
			kinds = append(kinds, event.Kind)
			if event.ID <= last {
				t.Fatalf("event %d after %d", event.ID, last)
			}
			last = event.ID
			if event.Kind == chatapi.MessagePosted && (event.Message.ID != sent.ID || event.Message.Text != "hello **team**") {
				t.Fatalf("the message told: %+v", event.Message)
			}
		case <-ctx.Done():
			t.Fatalf("events received: %v", kinds)
		}
	}
	if kinds[0] != chatapi.ChannelCreated || kinds[1] != chatapi.MemberJoined || kinds[2] != chatapi.MessagePosted {
		t.Fatalf("events: %v", kinds)
	}

	// The server's errors keep their identity across the protocol.
	if _, err := member.CreateGroup(ctx, chatapi.NewGroup{Name: "x"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member making a group: %v", err)
	}
	if _, err := c.PruneEvents(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var items iter.Seq2[protocol.KeptEvent, error]
	if err := connection.Invoke(ctx, protocol.KeptAPI+".Follow", protocol.Cursor{ID: 1}, &items); !errors.Is(err, protocol.ErrNotKept) {
		t.Fatalf("events after pruning: %v", err)
	}
}

// A client without a token comes in to sign in, and may do nothing else.
func TestSignInOverTheProtocol(t *testing.T) {
	address, _, _, c := serve(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.ResetPassword(ctx, "bob", "correct horse"); err != nil {
		t.Fatal(err)
	}
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "test", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	signingIn := chatapi.NewServer(connection)
	if _, err := signingIn.Snapshot(ctx); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a snapshot without a token: %v", err)
	}
	var items []protocol.KeptEvent
	if err := connection.Invoke(ctx, protocol.KeptAPI+".Follow", protocol.Cursor{}, &items); err == nil {
		t.Fatalf("events followed without a token: %d", len(items))
	}
	// It may begin a passkey's or a provider's sign-in (here none is set
	// up), and nothing else of theirs.
	if _, err := signingIn.BeginPasskey(ctx, chatapi.Reauth{}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a passkey's sign-in begun without a token: %v", err)
	}
	if _, err := signingIn.BeginSignInWith(ctx, chatapi.SignInWithBegin{Provider: "Example", RedirectURL: "http://127.0.0.1:4000/cb"}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a provider's sign-in begun without a token: %v", err)
	}
	for name, call := range map[string]func() error{
		"LinkSignInWith":    func() error { return signingIn.LinkSignInWith(ctx, chatapi.SignInWithAnswer{State: "x"}) },
		"UnlinkSignInWith":  func() error { return signingIn.UnlinkSignInWith(ctx, "Example") },
		"FinishPasskey":     func() error { _, err := signingIn.FinishPasskey(ctx, chatapi.PasskeyAnswer{Ceremony: "x"}); return err },
		"RemovePasskey":     func() error { return signingIn.RemovePasskey(ctx, "x") },
		"RemovePassword":    func() error { return signingIn.RemovePassword(ctx, "x") },
		"BeginPasskeyCheck": func() error { _, err := signingIn.BeginPasskeyCheck(ctx); return err },
		"SignInMethods":     func() error { _, err := signingIn.SignInMethods(ctx); return err },
	} {
		if err := call(); !errors.Is(err, chatapi.ErrForbidden) {
			t.Errorf("%s without a token: %v", name, err)
		}
	}
	if _, err := signingIn.SignIn(ctx, chatapi.SignIn{Handle: "bob", Password: "wrong horse"}); !errors.Is(err, chatapi.ErrSignIn) {
		t.Fatalf("a wrong password: %v", err)
	}
	signedIn, err := signingIn.SignIn(ctx, chatapi.SignIn{Handle: "bob", Password: "correct horse", Device: "phone"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := connect(t, address, signedIn.Token, make(chan chatapi.Event, 64))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := bob.Snapshot(ctx)
	if err != nil || snapshot.Me.Handle != "bob" {
		t.Fatalf("signed in: %+v, %v", snapshot.Me, err)
	}
	if methods, err := bob.SignInMethods(ctx); err != nil || !methods.Password || methods.PasskeysOn {
		t.Fatalf("bob's sign-in methods: %+v, %v", methods, err)
	}
}
