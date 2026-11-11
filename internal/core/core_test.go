package core

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/app-spec/protocol"
)

// org is a test org: an owner, a member and a guest, each on a device.
type org struct {
	core                 *Core
	owner, member, guest Actor
	clock                *time.Time
	appended             *atomic.Int64
}

func newOrg(t *testing.T) org {
	t.Helper()
	return newOrgWith(t, Options{})
}

// newOrgWith is newOrg with options (the clock, events and passwords
// being the test's).
func newOrgWith(t *testing.T, options Options) org {
	t.Helper()
	clock := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	appended := &atomic.Int64{}
	options.Now, options.Appended, options.Passwords = func() time.Time { return clock }, func(id int64) { appended.Store(id) }, cheapPasswords
	core, err := Open(":memory:", options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	ctx := context.Background()
	owner, ownerToken, err := core.Init(ctx, "Acme", NewUser{Handle: "ana", Name: "Ana"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, memberToken, err := core.AddUser(ctx, NewUser{Handle: "bob", Name: "Bob"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	_, guestToken, err := core.AddUser(ctx, NewUser{Handle: "cy", Name: "Cy", Role: chatapi.RoleGuest}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	o := org{core: core, clock: &clock, appended: appended}
	for token, actor := range map[string]*Actor{ownerToken: &o.owner, memberToken: &o.member, guestToken: &o.guest} {
		if *actor, err = core.Authenticate(ctx, token); err != nil {
			t.Fatal(err)
		}
	}
	if o.owner.UserID != owner.ID {
		t.Fatalf("the owner's token names %s, not %s", o.owner.UserID, owner.ID)
	}
	return o
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func TestAuthenticate(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.Authenticate(ctx, "not a token"); !errors.Is(err, ErrBadToken) {
		t.Fatalf("a wrong token: %v", err)
	}
	if _, _, err := o.core.Init(ctx, "Again", NewUser{Handle: "zed"}, ""); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a second Init: %v", err)
	}
	if _, _, err := o.core.AddUser(ctx, NewUser{Handle: "ANA"}, ""); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a taken handle, in other case: %v", err)
	}
}

func TestSendIsIdempotent(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	out := chatapi.Outgoing{ChannelID: channel.ID, Text: "hello", ClientMsgID: "m1"}
	first := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, out))
	again := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, out))
	if first.ID != again.ID || again.Seq != 1 {
		t.Fatalf("sent twice: %+v then %+v", first, again)
	}
	second := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "again", ClientMsgID: "m2"}))
	if second.Seq != 2 {
		t.Fatalf("the second message's seq: %d", second.Seq)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: channel.ID}))
	if len(page.Messages) != 2 || page.Messages[0].Text != "hello" || page.Messages[1].Text != "again" {
		t.Fatalf("history: %+v", page.Messages)
	}
}

func TestTopicModes(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	required := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired}))
	if _, err := o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: required.ID, Text: "loose", ClientMsgID: "a"}); !errors.Is(err, chatapi.ErrTopicRequired) {
		t.Fatalf("a loose message in a topics-required channel: %v", err)
	}
	first := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: required.ID, TopicTitle: "Login fails", Text: "since 9:00", ClientMsgID: "b"}))
	second := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: required.ID, TopicTitle: "login FAILS", Text: "fixed", ClientMsgID: "c"}))
	if first.TopicID == "" || first.TopicID != second.TopicID {
		t.Fatalf("one title, in either case, is one topic: %q and %q", first.TopicID, second.TopicID)
	}
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: required.ID}))
	if len(topics) != 1 || topics[0].Replies != 2 || topics[0].LastSeq != 2 {
		t.Fatalf("topics: %+v", topics)
	}
	resolved := true
	topic := must[chatapi.Topic](t)(o.core.UpdateTopic(ctx, o.owner, chatapi.TopicUpdate{ID: first.TopicID, Resolved: &resolved}))
	if !topic.Resolved {
		t.Fatal("not resolved")
	}
}

func TestThreads(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	root := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "Deploy at 5?\nDetails follow", ClientMsgID: "r"}))
	reply := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, ThreadOf: root.ID, Text: "yes", ClientMsgID: "1"}))
	replyToReply := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, ThreadOf: reply.ID, Text: "ok", ClientMsgID: "2"}))
	if root.TopicID != "" || reply.TopicID == "" || replyToReply.TopicID != reply.TopicID {
		t.Fatalf("the thread: root %q, reply %q, reply to the reply %q", root.TopicID, reply.TopicID, replyToReply.TopicID)
	}
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: channel.ID}))
	if len(topics) != 1 || topics[0].RootID != root.ID || topics[0].Title != "Deploy at 5?" {
		t.Fatalf("the thread's topic: %+v", topics)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: channel.ID, TopicID: reply.TopicID}))
	if len(page.Messages) != 2 {
		t.Fatalf("the thread's history: %+v", page.Messages)
	}
}

func TestVisibility(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	public := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	private := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "board", Private: true}))

	if err := o.core.JoinChannel(ctx, o.member, private.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("joining a private channel: %v", err)
	}
	if err := o.core.JoinChannel(ctx, o.guest, public.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest joining a public channel: %v", err)
	}
	if _, err := o.core.History(ctx, o.member, chatapi.HistoryQuery{ChannelID: private.ID}); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("reading a private channel one is not in: %v", err)
	}
	if _, err := o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: public.ID, Text: "hi", ClientMsgID: "x"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("posting to a channel one has not joined: %v", err)
	}
	if _, err := o.core.CreateGroup(ctx, o.member, chatapi.NewGroup{Name: "Customers"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member making a group: %v", err)
	}

	names := func(actor Actor) []string {
		snapshot := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, actor))
		var names []string
		for _, channel := range snapshot.Channels {
			names = append(names, channel.Name)
		}
		return names
	}
	if got := names(o.member); !slices.Equal(got, []string{"general"}) {
		t.Fatalf("the member sees %v", got)
	}
	if got := names(o.guest); len(got) != 0 {
		t.Fatalf("the guest sees %v", got)
	}
	if err := o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: private.ID, UserIDs: []string{o.guest.UserID}}); err != nil {
		t.Fatal(err)
	}
	if got := names(o.guest); !slices.Equal(got, []string{"board"}) {
		t.Fatalf("the guest, added to board, sees %v", got)
	}
}

func TestGroupsAndMoving(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "acme-support"}))
	group := must[chatapi.Group](t)(o.core.CreateGroup(ctx, o.owner, chatapi.NewGroup{Name: "Acme Corp"}))
	moved := must[chatapi.Channel](t)(o.core.UpdateChannel(ctx, o.owner, chatapi.ChannelUpdate{ID: channel.ID, GroupID: &group.ID}))
	if moved.GroupID != group.ID {
		t.Fatalf("moved into %q", moved.GroupID)
	}
	top := ""
	back := must[chatapi.Channel](t)(o.core.UpdateChannel(ctx, o.owner, chatapi.ChannelUpdate{ID: channel.ID, GroupID: &top}))
	if back.GroupID != "" {
		t.Fatalf("moved back out into %q", back.GroupID)
	}
	if _, err := o.core.UpdateChannel(ctx, o.member, chatapi.ChannelUpdate{ID: channel.ID, GroupID: &group.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member moving someone else's channel: %v", err)
	}
}

func TestEditDeleteAndLimits(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, channel.ID))
	message := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: channel.ID, Text: "teh plan", ClientMsgID: "1"}))

	edited := must[chatapi.Message](t)(o.core.Edit(ctx, o.member, chatapi.MessageEdit{ID: message.ID, Text: "the plan"}))
	if edited.Text != "the plan" || edited.Edited == nil {
		t.Fatalf("edited: %+v", edited)
	}
	revisions := must[[]chatapi.Revision](t)(o.core.EditHistory(ctx, o.owner, message.ID))
	if len(revisions) != 1 || revisions[0].Text != "teh plan" {
		t.Fatalf("revisions: %+v", revisions)
	}
	if _, err := o.core.Edit(ctx, o.owner, chatapi.MessageEdit{ID: message.ID, Text: "mine now"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("editing someone else's message: %v", err)
	}

	if err := o.core.SetLimits(ctx, time.Minute, time.Minute); err != nil {
		t.Fatal(err)
	}
	*o.clock = o.clock.Add(2 * time.Minute)
	if _, err := o.core.Edit(ctx, o.member, chatapi.MessageEdit{ID: message.ID, Text: "too late"}); !errors.Is(err, chatapi.ErrTooLate) {
		t.Fatalf("editing past the limit: %v", err)
	}
	if err := o.core.Delete(ctx, o.member, message.ID); !errors.Is(err, chatapi.ErrTooLate) {
		t.Fatalf("deleting past the limit: %v", err)
	}
	if err := o.core.Delete(ctx, o.owner, message.ID); err != nil {
		t.Fatalf("an admin deleting past the limit: %v", err)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: channel.ID}))
	if len(page.Messages) != 1 || !page.Messages[0].Deleted || page.Messages[0].Text != "" {
		t.Fatalf("the tombstone: %+v", page.Messages)
	}
	if revisions := must[[]chatapi.Revision](t)(o.core.EditHistory(ctx, o.owner, message.ID)); len(revisions) != 0 {
		t.Fatalf("a deleted message's revisions are kept: %+v", revisions)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.owner, 0, 1000))
	last := events[len(events)-1]
	if last.Kind != chatapi.MessageDeleted || last.Message.Text != "" {
		t.Fatalf("the delete event carries content: %+v", last)
	}
}

func TestReads(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	channel := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, channel.ID))
	for _, id := range []string{"1", "2", "3"} {
		must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: channel.ID, Text: "m" + id, ClientMsgID: id}))
	}
	readOf := func(actor Actor) int64 {
		for _, read := range must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, actor)).Reads {
			if read.ChannelID == channel.ID && read.TopicID == "" {
				return read.LastReadSeq
			}
		}
		return 0
	}
	if got := readOf(o.owner); got != 3 {
		t.Fatalf("the author's own messages are read: %d", got)
	}
	if got := readOf(o.member); got != 0 {
		t.Fatalf("the member read %d", got)
	}
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: channel.ID, Seq: 2}))
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: channel.ID, Seq: 1}))
	must[struct{}](t)(struct{}{}, o.core.MarkRead(ctx, o.member, chatapi.ReadMark{ChannelID: channel.ID, Seq: 99}))
	if got := readOf(o.member); got != 3 {
		t.Fatalf("read pointers go forward only, up to the last message: %d", got)
	}
}

func TestEvents(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	start := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.member)).LastEventID
	public := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	private := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "board", Private: true}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: private.ID, Text: "secret", ClientMsgID: "s"}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, public.ID))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: public.ID, Text: "hi", ClientMsgID: "h"}))
	if o.appended.Load() == 0 {
		t.Fatal("Appended was never called")
	}

	kinds := func(events []chatapi.Event) []chatapi.EventKind {
		var kinds []chatapi.EventKind
		for _, event := range events {
			kinds = append(kinds, event.Kind)
		}
		return kinds
	}
	memberEvents := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, start, 100))
	if got, want := kinds(memberEvents), []chatapi.EventKind{chatapi.ChannelCreated, chatapi.MemberJoined, chatapi.MessagePosted}; !slices.Equal(got, want) {
		t.Fatalf("the member is told %v, not %v", got, want)
	}
	// Resuming from any event gives the rest, in order.
	rest := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, memberEvents[0].ID, 100))
	if !slices.Equal(kinds(rest), kinds(memberEvents[1:])) {
		t.Fatalf("resumed: %v", kinds(rest))
	}
	if guestEvents := must[[]chatapi.Event](t)(o.core.Events(ctx, o.guest, start, 100)); len(guestEvents) != 0 {
		t.Fatalf("the guest is told %v", kinds(guestEvents))
	}

	if _, err := o.core.Events(ctx, o.member, 1_000_000, 100); !errors.Is(err, protocol.ErrNotKept) {
		t.Fatalf("events after one newer than any: %v", err)
	}

	*o.clock = o.clock.Add(time.Hour)
	must[int64](t)(o.core.PruneEvents(ctx, o.clock.Add(-time.Minute)))
	if _, err := o.core.Events(ctx, o.member, start, 100); !errors.Is(err, protocol.ErrNotKept) {
		t.Fatalf("after pruning: %v", err)
	}
	snapshot := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.member))
	if events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, snapshot.LastEventID, 100)); len(events) != 0 {
		t.Fatalf("after a new snapshot: %v", kinds(events))
	}
}
