package clientd

import (
	"context"
	"errors"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
)

// cachedIn reports where the daemon's cache holds a message: its channel,
// or "" when it holds none.
func cachedIn(t *testing.T, d *Daemon, messageID string) string {
	t.Helper()
	var channelID string
	err := d.cache.db.QueryRowContext(context.Background(), `SELECT channel_id FROM messages WHERE id = ?`, messageID).Scan(&channelID)
	if err != nil {
		return ""
	}
	return channelID
}

// TestMoveToTopicThroughTheDaemon: a message and its thread moved from a
// UI; the mover's cache holds them in the target's topic, the thread gone
// from the source; a member of the source only drops them; a refusal
// passes on; a delete tells the UIs whether a thread survives.
func TestMoveToTopicThroughTheDaemon(t *testing.T) {
	s, ana, general, anaActor := setup(t)
	ctx := context.Background()
	_, bobToken, err := s.core.AddUser(ctx, core.NewUser{Handle: "bob"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	bobActor, _ := s.core.Authenticate(ctx, bobToken)
	if err := s.core.JoinChannel(ctx, bobActor, general.ID); err != nil {
		t.Fatal(err)
	}
	support, err := s.core.CreateChannel(ctx, anaActor, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired})
	if err != nil {
		t.Fatal(err)
	}
	bob := newDaemon(t, s, bobToken)
	waitFor(t, "bob online", online(t, bob))

	root, err := s.core.Send(ctx, bobActor, chatapi.Outgoing{ChannelID: general.ID, Text: "printer on fire", ClientMsgID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := s.core.Send(ctx, anaActor, chatapi.Outgoing{ChannelID: general.ID, ThreadOf: root.ID, Text: "on it", ClientMsgID: "2"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both cached in #general", func() bool {
		return cachedIn(t, ana, reply.ID) == general.ID && cachedIn(t, bob, reply.ID) == general.ID
	})
	// Bob is the author, but not in #support: refused, passed on.
	if _, err := bob.MoveToTopic(ctx, chatapi.TopicMove{ChannelID: general.ID, MessageID: root.ID, TargetID: support.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob moving into a channel he is not in: %v", err)
	}
	topic, err := ana.MoveToTopic(ctx, chatapi.TopicMove{ChannelID: general.ID, MessageID: root.ID, TargetID: support.ID, Title: "Printer"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ana's cache: both in #support", func() bool {
		return cachedIn(t, ana, root.ID) == support.ID && cachedIn(t, ana, reply.ID) == support.ID
	})
	waitFor(t, "bob's cache: both gone", func() bool { return cachedIn(t, bob, root.ID) == "" && cachedIn(t, bob, reply.ID) == "" })
	page, err := ana.History(ctx, chatapi.HistoryQuery{ChannelID: support.ID, TopicID: topic.ID})
	if err != nil || len(page.Messages) != 2 || page.Messages[0].ID != root.ID {
		t.Fatalf("the topic from ana's daemon: %+v, %v", page.Messages, err)
	}
	topics, err := ana.Topics(ctx, chatapi.TopicQuery{ChannelID: general.ID})
	if err != nil || len(topics) != 0 {
		t.Fatalf("#general's threads after: %+v, %v", topics, err)
	}

	// A delete, as a UI is told it: a lone message's names no thread.
	address := serveUIs(t, ana)
	told, _ := followUI(t, address)
	lone, err := s.core.Send(ctx, anaActor, chatapi.Outgoing{ChannelID: general.ID, Text: "oops", ClientMsgID: "3"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ana.Delete(ctx, lone.ID); err != nil {
		t.Fatal(err)
	}
	for update := range told {
		if update.Kind == clientapi.ServerEvent && update.Event.Kind == chatapi.MessageDeleted && update.Event.Message.ID == lone.ID {
			if update.Event.Topic != nil {
				t.Fatalf("a lone message's delete names a thread: %+v", update.Event.Topic)
			}
			break
		}
	}
}
