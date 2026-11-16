package clientd

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/core"
)

// TestDeleteThroughTheDaemon: a topic and a channel deleted from a UI;
// every daemon's cache drops them at once; the channel's delete wants a
// grant, a member who did not make it is refused.
func TestDeleteThroughTheDaemon(t *testing.T) {
	s, ana, _, anaActor := setupWith(t, core.Options{Passwords: cheapPasswords})
	ctx := context.Background()
	_, bobToken, err := s.core.AddUser(ctx, core.NewUser{Handle: "bob"}, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	bobActor, _ := s.core.Authenticate(ctx, bobToken)
	support, err := s.core.CreateChannel(ctx, anaActor, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.JoinChannel(ctx, bobActor, support.ID); err != nil {
		t.Fatal(err)
	}
	bob := newDaemon(t, s, bobToken)
	waitFor(t, "bob online", online(t, bob))
	gone, err := s.core.Send(ctx, bobActor, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Gone", Text: "to go", ClientMsgID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := s.core.Send(ctx, bobActor, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Kept", Text: "to keep", ClientMsgID: "2"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both cached", func() bool { return cachedIn(t, ana, kept.ID) == support.ID && cachedIn(t, bob, gone.ID) == support.ID })

	if err := bob.DeleteTopic(ctx, gone.TopicID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the topic's message gone from both caches", func() bool { return cachedIn(t, ana, gone.ID) == "" && cachedIn(t, bob, gone.ID) == "" })
	if topics, err := ana.Topics(ctx, chatapi.TopicQuery{ChannelID: support.ID}); err != nil || len(topics) != 1 || topics[0].Title != "Kept" {
		t.Fatalf("topics after: %+v, %v", topics, err)
	}

	if err := bob.DeleteChannel(ctx, chatapi.ChannelDelete{ID: support.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("bob deleting ana's channel: %v", err)
	}
	if err := ana.DeleteChannel(ctx, chatapi.ChannelDelete{ID: support.ID}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("a delete without a grant: %v", err)
	}
	if err := s.core.ResetPassword(ctx, "ana", "correct horse"); err != nil {
		t.Fatal(err)
	}
	grant, err := ana.Reauthenticate(ctx, chatapi.Reauth{Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ana.DeleteChannel(ctx, chatapi.ChannelDelete{ID: support.ID, Reauth: grant.Token}); err != nil {
		t.Fatal(err)
	}
	hasSupport := func(d *Daemon) bool {
		return slices.ContainsFunc(state(t, d).Channels, func(c clientapi.Channel) bool { return c.ID == support.ID })
	}
	waitFor(t, "the channel gone from both daemons", func() bool {
		return !hasSupport(ana) && !hasSupport(bob) && cachedIn(t, ana, kept.ID) == "" && cachedIn(t, bob, kept.ID) == ""
	})
}
