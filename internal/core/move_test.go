package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

// TestMoveToTopic: a message and its thread become a topic of a channel
// whose topics are required, keeping their authors, times, edits,
// reactions, files and read state; the source keeps nothing; both
// channels are told; who may, and where to, are checked.
func TestMoveToTopic(t *testing.T) {
	o := newOrgWith(t, Options{Blobs: memoryBlobs(t)})
	ctx := context.Background()
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	support := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired}))
	threads := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "threads"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, general.ID))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, support.ID))
	// Something already in #support, so the moved messages take numbers after it.
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Old", Text: "older", ClientMsgID: "s1"}))

	file := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: general.ID, Name: "log.txt"}, strings.NewReader("trace")))
	root := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: general.ID, Text: "Login fails since 9:00 @ana", ClientMsgID: "m1", Files: []string{file.ID}}))
	other := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "unrelated", ClientMsgID: "m2"}))
	reply1 := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, ThreadOf: root.ID, Text: "which browser?", ClientMsgID: "r1"}))
	reply2 := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: general.ID, ThreadOf: root.ID, Text: "all of them", ClientMsgID: "r2"}))
	must[chatapi.Message](t)(o.core.Edit(ctx, o.member, chatapi.MessageEdit{ID: root.ID, Text: "Login fails since 9:00, @ana"}))
	must[chatapi.Message](t)(o.core.React(ctx, o.owner, chatapi.Reaction{MessageID: root.ID, Emoji: "👀"}))
	thread := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: general.ID}))[0]
	_ = thread
	before := must[int64](t)(o.core.LastEventID(ctx))

	move := chatapi.TopicMove{ChannelID: general.ID, MessageID: root.ID, TargetID: support.ID, Title: "Login fails"}
	// Refused: a guest (not its author), a target whose topics are
	// optional, a reply, a moved-into channel the mover is not in.
	if _, err := o.core.MoveToTopic(ctx, o.guest, move); !errors.Is(err, chatapi.ErrNotFound) && !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest moving: %v", err)
	}
	for name, bad := range map[string]chatapi.TopicMove{
		"into a threads channel": {ChannelID: general.ID, MessageID: root.ID, TargetID: threads.ID},
		"a reply":                {ChannelID: general.ID, MessageID: reply1.ID, TargetID: support.ID},
		"into its own channel":   {ChannelID: general.ID, MessageID: root.ID, TargetID: general.ID},
		"both targets":           {ChannelID: general.ID, MessageID: root.ID, TargetID: support.ID, NewChannel: &chatapi.NewChannel{Name: "x"}},
		"a title taken":          {ChannelID: general.ID, MessageID: root.ID, TargetID: support.ID, Title: "old"},
	} {
		if _, err := o.core.MoveToTopic(ctx, o.owner, bad); !errors.Is(err, chatapi.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Bob is not the author of "unrelated", nor the channel's maker.
	if _, err := o.core.MoveToTopic(ctx, o.member, chatapi.TopicMove{ChannelID: general.ID, MessageID: other.ID, TargetID: support.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob moving ana's message: %v", err)
	}
	private := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "private", Private: true, Topics: chatapi.TopicsRequired}))
	if _, err := o.core.MoveToTopic(ctx, o.member, chatapi.TopicMove{ChannelID: general.ID, MessageID: root.ID, TargetID: private.ID}); err == nil {
		t.Fatal("bob moved into a channel he is not in")
	}

	// The author moves it.
	topic := must[chatapi.Topic](t)(o.core.MoveToTopic(ctx, o.member, move))
	if topic.ChannelID != support.ID || topic.Title != "Login fails" || topic.Replies != 3 || topic.RootID != "" {
		t.Fatalf("the topic: %+v", topic)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: support.ID, TopicID: topic.ID}))
	if len(page.Messages) != 3 || page.Messages[0].ID != root.ID || page.Messages[1].ID != reply1.ID || page.Messages[2].ID != reply2.ID {
		t.Fatalf("the topic's messages: %+v", page.Messages)
	}
	moved := page.Messages[0]
	if moved.Seq != 2 || moved.AuthorID != o.member.UserID || !moved.Created.Equal(root.Created) || moved.Edited == nil ||
		len(moved.Reactions) != 1 || len(moved.Files) != 1 || moved.Files[0].ID != file.ID || page.Messages[2].Seq != 4 {
		t.Fatalf("the message moved: %+v", moved)
	}
	if revisions := must[[]chatapi.Revision](t)(o.core.EditHistory(ctx, o.owner, root.ID)); len(revisions) != 1 {
		t.Fatalf("its edits: %+v", revisions)
	}
	if _, reader, err := o.core.Download(ctx, o.member, file.ID); err != nil {
		t.Fatalf("its file: %v", err)
	} else {
		reader.Close()
	}
	// The source keeps nothing: "unrelated" alone, no thread.
	left := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID}))
	if len(left.Messages) != 1 || left.Messages[0].ID != other.ID {
		t.Fatalf("left in #general: %+v", left.Messages)
	}
	if topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: general.ID})); len(topics) != 0 {
		t.Fatalf("threads left in #general: %+v", topics)
	}
	// The read state followed: ana had read through reply1 (hers), not
	// reply2 (bob's, after it): through reply1's new number; bob all.
	readIn := func(actor Actor) (read int64) {
		for _, r := range must[[]chatapi.ReadState](t)(readsOf(ctx, o.core.db, actor.UserID)) {
			if r.ChannelID == support.ID && r.TopicID == topic.ID {
				read = r.LastReadSeq
			}
		}
		return read
	}
	if readIn(o.owner) != 3 || readIn(o.member) != 4 {
		t.Fatalf("the read pointers in the topic: ana %d, bob %d", readIn(o.owner), readIn(o.member))
	}
	// Ana's mention moved with the message.
	if mentions := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner)).Mentions; len(mentions) != 1 || mentions[0].ChannelID != support.ID || mentions[0].TopicID != topic.ID {
		t.Fatalf("ana's mentions: %+v", mentions)
	}
	// Both channels told: moved out of #general, moved into #support.
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, before, 100))
	kinds := map[chatapi.EventKind]int{}
	for _, event := range events {
		kinds[event.Kind]++
		if event.Kind == chatapi.MessageMovedOut && (event.Message.Text != "" || event.Move.ToChannelID != support.ID || event.Move.FromChannelID != general.ID) {
			t.Fatalf("a move out: %+v %+v", event.Message, event.Move)
		}
	}
	if kinds[chatapi.MessageMovedOut] != 3 || kinds[chatapi.MessageMoved] != 3 || kinds[chatapi.TopicDeleted] != 1 || kinds[chatapi.TopicCreated] != 1 {
		t.Fatalf("events: %v", kinds)
	}
	// Cy (a guest in neither) hears nothing of it.
	for _, event := range must[[]chatapi.Event](t)(o.core.Events(ctx, o.guest, before, 100)) {
		if event.Move != nil {
			t.Fatalf("cy told a move: %+v", event)
		}
	}

	// Into a new channel, made on the spot, its topics required; by an
	// admin, the title the message's words.
	again := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: general.ID, Text: "Invoices are wrong", ClientMsgID: "m3"}))
	made := must[chatapi.Topic](t)(o.core.MoveToTopic(ctx, o.owner, chatapi.TopicMove{ChannelID: general.ID, MessageID: again.ID, NewChannel: &chatapi.NewChannel{Name: "billing"}}))
	billing := must[chatapi.Channel](t)(o.core.ChannelNamed(ctx, "billing"))
	if made.Title != "Invoices are wrong" || billing.Topics != chatapi.TopicsRequired || made.ChannelID != billing.ID {
		t.Fatalf("the new channel %+v, its topic %+v", billing, made)
	}

	// Bridged channels: neither way.
	social := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "social"}))
	must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}))
	last := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "to social?", ClientMsgID: "m4"}))
	if _, err := o.core.MoveToTopic(ctx, o.owner, chatapi.TopicMove{ChannelID: general.ID, MessageID: last.ID, TargetID: social.ID}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("into a bridged channel: %v", err)
	}
}

// TestDeletesAndTopics: a deleted thread root with replies left keeps its
// thread (the event names it, for a stub); without, the event names none
// and the empty thread goes; a topic whose last message is deleted goes.
func TestDeletesAndTopics(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	support := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired}))
	lastDeleted := func() chatapi.Event {
		events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.owner, 0, 1000))
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Kind == chatapi.MessageDeleted {
				return events[i]
			}
		}
		t.Fatal("no delete told")
		return chatapi.Event{}
	}
	topicsOf := func(channelID string) []chatapi.Topic {
		return must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: channelID}))
	}

	root := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "root", ClientMsgID: "1"}))
	reply := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, ThreadOf: root.ID, Text: "reply", ClientMsgID: "2"}))
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, root.ID))
	if event := lastDeleted(); event.Topic == nil || event.Topic.RootID != root.ID || event.Topic.Replies != 1 {
		t.Fatalf("a root with a reply deleted: %+v", event.Topic)
	}
	if len(topicsOf(general.ID)) != 1 {
		t.Fatal("the thread went with its root")
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID, TopicID: topicsOf(general.ID)[0].ID}))
	if len(page.Messages) != 1 || page.Messages[0].ID != reply.ID {
		t.Fatalf("the reply unreachable: %+v", page.Messages)
	}
	// The last reply deleted: the thread (and its stub) go.
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, reply.ID))
	if topics := topicsOf(general.ID); len(topics) != 0 {
		t.Fatalf("an empty thread kept: %+v", topics)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.owner, 0, 1000))
	if last := events[len(events)-1]; last.Kind != chatapi.TopicDeleted || last.Topic.RootID != root.ID {
		t.Fatalf("the last event: %+v", last)
	}

	// A root without replies: the event names no thread.
	lone := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "lone", ClientMsgID: "3"}))
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, lone.ID))
	if event := lastDeleted(); event.Topic != nil {
		t.Fatalf("a lone message's delete names a thread: %+v", event.Topic)
	}

	// A named topic emptied goes; another stays.
	a := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "A", Text: "a1", ClientMsgID: "4"}))
	a2 := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "A", Text: "a2", ClientMsgID: "5"}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "B", Text: "b1", ClientMsgID: "6"}))
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, a.ID))
	if len(topicsOf(support.ID)) != 2 {
		t.Fatal("a topic went with one message left")
	}
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, a2.ID))
	if topics := topicsOf(support.ID); len(topics) != 1 || topics[0].Title != "B" {
		t.Fatalf("topics after A emptied: %+v", topics)
	}
	// Its title is free again.
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "A", Text: "a again", ClientMsgID: "7"}))
}
