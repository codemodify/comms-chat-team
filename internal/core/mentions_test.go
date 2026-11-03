package core

import (
	"context"
	"slices"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestMentions(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, general.ID))
	send := func(actor Actor, text string) chatapi.Message {
		t.Helper()
		return must[chatapi.Message](t)(o.core.Send(ctx, actor, chatapi.Outgoing{ChannelID: general.ID, Text: text, ClientMsgID: text}))
	}
	unread := func(actor Actor) int {
		t.Helper()
		return len(must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, actor)).Mentions)
	}

	// @handle, at the start, after punctuation, at a sentence's end; an
	// e-mail address is no mention; the author never; a non-member never.
	m := send(o.owner, "@bob can you look? Thanks, @bob. Mail ana@example.com, cc @cy and @ana")
	if !slices.Equal(m.Mentions, []string{o.member.UserID}) {
		t.Fatalf("mentions: %v", m.Mentions)
	}
	if got := unread(o.member); got != 1 {
		t.Fatalf("bob's unread mentions: %d", got)
	}
	// @channel mentions every member but the author.
	everyone := send(o.member, "@channel standup in 5")
	if !slices.Equal(everyone.Mentions, []string{o.owner.UserID}) {
		t.Fatalf("@channel: %v", everyone.Mentions)
	}
	// History carries them.
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID}))
	if !slices.Equal(page.Messages[0].Mentions, []string{o.member.UserID}) {
		t.Fatalf("history's mentions: %v", page.Messages[0].Mentions)
	}
	// Reading past a mention takes it from the unread ones.
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: general.ID, Seq: m.Seq}))
	if got := unread(o.member); got != 0 {
		t.Fatalf("after reading: %d", got)
	}
	// An edit that adds a mention counts; a delete takes it away.
	plain := send(o.owner, "no one here")
	must[chatapi.Message](t)(o.core.Edit(ctx, o.owner, chatapi.MessageEdit{ID: plain.ID, Text: "now @bob"}))
	if got := unread(o.member); got != 1 {
		t.Fatalf("after an edit that mentions: %d", got)
	}
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, plain.ID))
	if got := unread(o.member); got != 0 {
		t.Fatalf("after the delete: %d", got)
	}
}
