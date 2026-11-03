package core

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/app-spec/protocol"
)

func TestKeptLog(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	log := o.core.KeptLog()
	start := must[protocol.Cursor](t)(log.Newest(ctx))
	if start.Log == "" || start.ID == 0 {
		t.Fatalf("the newest: %+v", start)
	}
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "inner", Private: true}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "only us", ClientMsgID: "1"}))
	newest := must[protocol.Cursor](t)(log.Newest(ctx))

	// The owner reads both; through is the newest.
	events, through, err := log.Read(ctx, start.ID, 10, readerOf(o.owner))
	if err != nil || len(events) != 2 || through != newest.ID || events[1].Event != string(chatapi.MessagePosted) {
		t.Fatalf("the owner's: %+v through %d: %v", events, through, err)
	}
	var event chatapi.Event
	if err := json.Unmarshal(events[1].Params, &event); err != nil || event.Message.Text != "only us" || event.ID != 0 {
		t.Fatalf("its payload: %+v: %v", event, err)
	}
	// One at a time: through is the one read.
	if events, through, _ := log.Read(ctx, start.ID, 1, readerOf(o.owner)); len(events) != 1 || through != events[0].ID {
		t.Fatalf("one: %+v through %d", events, through)
	}
	// The member is told neither, and moved over both.
	if events, through, err := log.Read(ctx, start.ID, 10, readerOf(o.member)); err != nil || len(events) != 0 || through != newest.ID {
		t.Fatalf("the member's: %+v through %d: %v", events, through, err)
	}
	if _, err := log.Append(ctx, "x", nil); err == nil {
		t.Fatal("appended from outside")
	}
	if _, err := o.core.PruneEvents(ctx, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := log.Read(ctx, start.ID, 10, readerOf(o.owner)); !errors.Is(err, protocol.ErrNotKept) {
		t.Fatalf("after pruning: %v", err)
	}
	if after := must[protocol.Cursor](t)(log.Newest(ctx)); after != newest {
		t.Fatalf("the newest after pruning: %+v, was %+v", after, newest)
	}
}

func TestKeptLogIdentity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "org.db")
	identity := func() string {
		c, err := Open(path, Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return must[protocol.Cursor](t)(c.KeptLog().Newest(ctx)).Log
	}
	first := identity()
	if again := identity(); first == "" || again != first {
		t.Fatalf("the identity: %q, then %q", first, again)
	}
	other, err := Open(":memory:", Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if must[protocol.Cursor](t)(other.KeptLog().Newest(ctx)).Log == first {
		t.Fatal("two databases with one identity")
	}
}

// readerOf is the reader the clients' host gives: "user/device".
func readerOf(actor Actor) string { return actor.UserID + "/" + actor.DeviceID }
