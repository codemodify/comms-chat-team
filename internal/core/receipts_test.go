package core

import (
	"context"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestReceipts(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: channel.ID, UserIDs: []string{o.member.UserID}}))
	first := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "one", ClientMsgID: "1"}))
	second := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "two", ClientMsgID: "2"}))

	seenBy := func(m chatapi.Message) []string {
		t.Helper()
		var who []string
		for _, receipt := range must[[]chatapi.Receipt](t)(o.core.Receipts(ctx, o.owner, channel.ID)) {
			if receipt.Seen(m) {
				who = append(who, receipt.UserID)
			}
		}
		return who
	}
	if who := seenBy(first); len(who) != 0 {
		t.Fatalf("seen before anyone read: %v", who)
	}
	before := o.appended.Load()
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: channel.ID, Seq: first.Seq}))
	if who := seenBy(first); len(who) != 1 || who[0] != o.member.UserID {
		t.Fatalf("the first, seen by: %v", who)
	}
	if who := seenBy(second); len(who) != 0 {
		t.Fatalf("the second, seen by: %v", who)
	}
	if o.appended.Load() != before+2 {
		t.Fatalf("a read is told to the reader and, as a receipt, to the channel: %d events", o.appended.Load()-before)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.owner, before, 10))
	if len(events) != 1 || events[0].Kind != chatapi.ReceiptMoved || events[0].Receipt.UserID != o.member.UserID {
		t.Fatalf("the owner's events: %+v", events)
	}

	// The reader switches theirs off: none shown, none told.
	must[struct{}](t)(struct{}{}, o.core.SendReceipts(ctx, o.member, false))
	if who := seenBy(first); len(who) != 0 {
		t.Fatalf("receipts switched off, seen by: %v", who)
	}
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: channel.ID, Seq: second.Seq}))
	for _, event := range must[[]chatapi.Event](t)(o.core.Events(ctx, o.owner, before, 10)) {
		if event.Kind == chatapi.ReceiptMoved && event.Receipt.Seq == second.Seq {
			t.Fatal("a receipt told while switched off")
		}
	}
	must[struct{}](t)(struct{}{}, o.core.SendReceipts(ctx, o.member, true))

	// The channel's, by an admin only; then the org's.
	off := true
	if _, err := o.core.UpdateChannel(ctx, o.member, chatapi.ChannelUpdate{ID: channel.ID, NoReceipts: &off}); err == nil {
		t.Fatal("a member switched a channel's receipts")
	}
	must[chatapi.Channel](t)(o.core.UpdateChannel(ctx, o.owner, chatapi.ChannelUpdate{ID: channel.ID, NoReceipts: &off}))
	if who := seenBy(second); len(who) != 0 {
		t.Fatalf("the channel's receipts off, seen by: %v", who)
	}
	on := false
	must[chatapi.Channel](t)(o.core.UpdateChannel(ctx, o.owner, chatapi.ChannelUpdate{ID: channel.ID, NoReceipts: &on}))
	if who := seenBy(second); len(who) != 1 {
		t.Fatalf("the channel's receipts on again, seen by: %v", who)
	}
	must[struct{}](t)(struct{}{}, o.core.SetOrgReceipts(ctx, false))
	if who := seenBy(second); len(who) != 0 {
		t.Fatalf("the org's receipts off, seen by: %v", who)
	}
	if org := must[chatapi.Org](t)(o.core.Org(ctx)); !org.NoReceipts {
		t.Fatalf("the org: %+v", org)
	}
}
