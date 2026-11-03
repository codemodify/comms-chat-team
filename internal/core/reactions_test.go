package core

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestReactions(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, general.ID))
	message := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "shipped", ClientMsgID: "1"}))
	react := func(actor Actor, emoji string, remove bool) chatapi.Message {
		t.Helper()
		*o.clock = o.clock.Add(time.Second)
		return must[chatapi.Message](t)(o.core.React(ctx, actor, chatapi.Reaction{MessageID: message.ID, Emoji: emoji, Remove: remove}))
	}
	react(o.member, "🎉", false)
	react(o.owner, "👍", false)
	got := react(o.owner, "🎉", false)
	react(o.owner, "🎉", false) // once per person
	if len(got.Reactions) != 2 || got.Reactions[0].Emoji != "🎉" || !slices.Equal(got.Reactions[0].Users, []string{o.member.UserID, o.owner.UserID}) {
		t.Fatalf("reactions: %+v", got.Reactions)
	}
	got = react(o.owner, "👍", true)
	if len(got.Reactions) != 1 {
		t.Fatalf("after taking one away: %+v", got.Reactions)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.member, chatapi.HistoryQuery{ChannelID: general.ID}))
	if len(page.Messages[0].Reactions) != 1 || len(page.Messages[0].Reactions[0].Users) != 2 {
		t.Fatalf("history's reactions: %+v", page.Messages[0].Reactions)
	}
	if _, err := o.core.React(ctx, o.guest, chatapi.Reaction{MessageID: message.ID, Emoji: "👀"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a non-member reacting: %v", err)
	}
	if _, err := o.core.React(ctx, o.owner, chatapi.Reaction{MessageID: message.ID, Emoji: "two words"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("an emoji with a space: %v", err)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, 0, 1000))
	last := events[len(events)-1]
	if last.Kind != chatapi.MessageReacted || len(last.Message.Reactions) != 1 {
		t.Fatalf("the last event: %+v", last)
	}
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, message.ID))
	page = must[chatapi.HistoryPage](t)(o.core.History(ctx, o.member, chatapi.HistoryQuery{ChannelID: general.ID}))
	if len(page.Messages[0].Reactions) != 0 {
		t.Fatalf("a deleted message's reactions: %+v", page.Messages[0].Reactions)
	}
}
