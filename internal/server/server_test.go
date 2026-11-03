package server

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/core"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	"goframework.io/events"
)

// serve starts a server for a new org over a Unix socket, and returns its
// address and the tokens of its owner and of a member.
func serve(t *testing.T) (address, ownerToken, memberToken string, c *core.Core) {
	t.Helper()
	ctx := context.Background()
	bus := events.New()
	t.Cleanup(func() { bus.Close(context.Background()) })
	c, err := core.Open(":memory:", core.Options{Appended: Appended(bus)})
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
	clients := clienthost.NewClients(clienthost.ClientsConfig{Listen: []string{address}, Admit: Admit(c)},
		protocol.Implement[chatapi.Server](New(c, bus), chatapi.Version))
	if err := clients.Start(ctx, protocol.Info{Name: "comms-chat-team-server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { clients.Stop(context.Background()) })
	return address, ownerToken, memberToken, c
}

func connect(t *testing.T, address, token string) (chatapi.Server, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "test", Version: "test", Token: token})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { connection.Close() })
	return chatapi.NewServer(connection), nil
}

func TestOverTheProtocol(t *testing.T) {
	address, ownerToken, memberToken, c := serve(t)
	if _, err := connect(t, address, "a wrong token"); err == nil {
		t.Fatal("a wrong token was admitted")
	}
	owner, err := connect(t, address, ownerToken)
	if err != nil {
		t.Fatal(err)
	}
	member, err := connect(t, address, memberToken)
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
	stream, err := member.Events(ctx, snapshot.LastEventID)
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan chatapi.Event, 16)
	go func() {
		for event, err := range stream {
			if err != nil {
				return
			}
			received <- event
		}
	}()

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

	var kinds []chatapi.EventKind
	for len(kinds) < 3 {
		select {
		case event := <-received:
			kinds = append(kinds, event.Kind)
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
	if _, err := member.Events(ctx, 1); !errors.Is(err, chatapi.ErrResync) {
		t.Fatalf("events after pruning: %v", err)
	}
}
