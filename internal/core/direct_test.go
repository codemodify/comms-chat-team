package core

import (
	"context"
	"errors"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestDirect(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	dm := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, o.owner, []string{o.member.UserID}))
	if !dm.Direct || !dm.Private || len(dm.Members) != 2 {
		t.Fatalf("the conversation: %+v", dm)
	}
	// Either side opening it again finds the same one.
	again := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, o.member, []string{o.owner.UserID}))
	if again.ID != dm.ID {
		t.Fatalf("a second conversation: %s, %s", dm.ID, again.ID)
	}
	must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: dm.ID, Text: "psst", ClientMsgID: "1"}))
	// A third person neither sees nor reads it.
	if _, err := o.core.History(ctx, o.guest, chatapi.HistoryQuery{ChannelID: dm.ID}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a third person reading: %v", err)
	}
	// It keeps its people and its name.
	if err := o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: dm.ID, UserIDs: []string{o.guest.UserID}}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("adding to it: %v", err)
	}
	name := "renamed"
	if _, err := o.core.UpdateChannel(ctx, o.owner, chatapi.ChannelUpdate{ID: dm.ID, Name: &name}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("renaming it: %v", err)
	}
	if _, err := o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "dm:fake"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a channel named like one: %v", err)
	}
	// A group conversation is another one.
	group := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, o.owner, []string{o.member.UserID, o.guest.UserID}))
	if group.ID == dm.ID || len(group.Members) != 3 {
		t.Fatalf("the group conversation: %+v", group)
	}
	// A guest writes only to people they share a channel with.
	_, _, err := o.core.AddUser(ctx, NewUser{Handle: "dee"}, "")
	if err != nil {
		t.Fatal(err)
	}
	dee, _ := userByHandle(ctx, o.core.db, "dee")
	if _, err := o.core.OpenDirect(ctx, o.guest, []string{dee.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest to a stranger: %v", err)
	}
	support := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "acme-support", Private: true}))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: support.ID, UserIDs: []string{o.guest.UserID}}))
	if _, err := o.core.OpenDirect(ctx, o.guest, []string{o.owner.UserID}); err != nil {
		t.Fatalf("a guest to someone of their channel: %v", err)
	}
}
