package core

import (
	"context"
	"errors"
	"testing"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestBridges(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	social := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "fake-social"}))
	if _, err := o.core.AddBridge(ctx, o.member, NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member adding a bridge: %v", err)
	}
	account := must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake", Settings: map[string]string{"folder": "x"}}))
	social = must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner)).Channels[0]
	if social.Bridge != "bridge-fake" || social.Topics != chatapi.TopicsRequired || social.BridgePublic {
		t.Fatalf("the bridged channel: %+v", social)
	}

	alice := bridgeapi.Author{ID: "u-alice", Handle: "alice", Name: "Alice A."}
	batch := bridgeapi.Batch{Cursor: "3", Events: []bridgeapi.Inbound{
		{Kind: bridgeapi.KindPost, ID: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "We launched v2 today!", URL: "https://fake.example/p1"},
		{Kind: bridgeapi.KindComment, ID: "c1", Parent: "p1", Author: alice, Text: "Congrats! Does it import from v1?"},
		{Kind: bridgeapi.KindDM, ID: "d1", Parent: "conv-9", Author: bridgeapi.Author{ID: "u-bob", Handle: "bobby"}, Text: "my invoice is wrong"},
	}}
	must[struct{}](t)(struct{}{}, o.core.ApplyInbound(ctx, account.ID, batch))
	must[struct{}](t)(struct{}{}, o.core.ApplyInbound(ctx, account.ID, batch)) // again: nothing new
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: social.ID}))
	if len(topics) != 2 {
		t.Fatalf("topics: %+v", topics)
	}
	byTitle := map[string]chatapi.Topic{}
	for _, topic := range topics {
		byTitle[topic.Title] = topic
	}
	post, dm := byTitle["We launched v2 today!"], byTitle["DM · @bobby"]
	if post.Replies != 2 || dm.Replies != 1 {
		t.Fatalf("the post's and the conversation's topics: %+v", topics)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID, TopicID: post.ID}))
	alicesComment := page.Messages[1]
	contact := must[chatapi.User](t)(userByID(ctx, o.core.db, alicesComment.AuthorID))
	if contact.Role != chatapi.RoleContact || contact.Handle != "fake.alice" || contact.Name != "Alice A." || !alicesComment.Public {
		t.Fatalf("alice: %+v; her comment: %+v", contact, alicesComment)
	}
	if account := must[[]BridgeAccount](t)(o.core.BridgeAccounts(ctx))[0]; account.Cursor != "3" {
		t.Fatalf("the cursor: %q", account.Cursor)
	}

	// The channel is support-like (internal by default): a note stays,
	// a public reply goes out, answering the post.
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: social.ID, TopicID: post.ID, Text: "internal: ask product", ClientMsgID: "n1"}))
	if _, found, _ := o.core.NextOutbound(ctx, account.ID); found {
		t.Fatal("an internal note was queued")
	}
	yes := true
	reply := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: social.ID, TopicID: post.ID, Text: "Yes, it does!", ClientMsgID: "r1", Public: &yes}))
	job, found, err := o.core.NextOutbound(ctx, account.ID)
	if err != nil || !found || job.Kind != "reply" || job.Parent != "p1" || job.Text != "Yes, it does!" || !reply.Public {
		t.Fatalf("the reply's send: %+v %v %v", job, found, err)
	}
	must[struct{}](t)(struct{}{}, o.core.OutboundSent(ctx, account.ID, job.Txn, bridgeapi.Published{ID: "r-77", URL: "https://fake.example/r-77"}))
	// Its echo changes nothing.
	echo := bridgeapi.Batch{Cursor: "4", Events: []bridgeapi.Inbound{{Kind: bridgeapi.KindComment, ID: "r-77", Parent: "p1", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "Yes, it does!", Txn: job.Txn}}}
	must[struct{}](t)(struct{}{}, o.core.ApplyInbound(ctx, account.ID, echo))
	page = must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID, TopicID: post.ID}))
	if len(page.Messages) != 4 || page.Messages[3].ExternalURL != "https://fake.example/r-77" {
		t.Fatalf("after the echo: %+v", page.Messages)
	}

	// A public message in a new topic is a new post; its echo, read before
	// the send is recorded, maps it too.
	post2 := must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: social.ID, TopicTitle: "Black Friday", Text: "50% off this week", ClientMsgID: "p2", Public: &yes}))
	job, found, _ = o.core.NextOutbound(ctx, account.ID)
	if !found || job.Kind != "post" {
		t.Fatalf("the post's send: %+v", job)
	}
	must[struct{}](t)(struct{}{}, o.core.ApplyInbound(ctx, account.ID, bridgeapi.Batch{Cursor: "5", Events: []bridgeapi.Inbound{
		{Kind: bridgeapi.KindPost, ID: "p2", Author: bridgeapi.Author{ID: "self", Self: true}, Text: "50% off this week", Txn: job.Txn},
		{Kind: bridgeapi.KindComment, ID: "c2", Parent: "p2", Author: alice, Text: "Does it include v2?"},
	}}))
	topics = must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: social.ID}))
	if len(topics) != 3 {
		t.Fatalf("the echo made a topic of its own: %+v", topics)
	}
	page = must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID, TopicID: post2.TopicID}))
	if len(page.Messages) != 2 || page.Messages[1].Text != "Does it include v2?" {
		t.Fatalf("the comment on our post: %+v", page.Messages)
	}
	if _, found, _ := o.core.NextOutbound(ctx, account.ID); found {
		t.Fatal("a send still queued after its echo")
	}

	// The platform's edits and deletes.
	must[struct{}](t)(struct{}{}, o.core.ApplyInbound(ctx, account.ID, bridgeapi.Batch{Cursor: "7", Events: []bridgeapi.Inbound{
		{Kind: bridgeapi.KindEdit, ID: "c1", Text: "Congrats!! Does it import from v1?"},
		{Kind: bridgeapi.KindDelete, ID: "c2"},
	}}))
	page = must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID, TopicID: post.ID}))
	if page.Messages[1].Text != "Congrats!! Does it import from v1?" || page.Messages[1].Edited == nil {
		t.Fatalf("the edit: %+v", page.Messages[1])
	}
	page = must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID, TopicID: post2.TopicID}))
	if !page.Messages[1].Deleted {
		t.Fatalf("the delete: %+v", page.Messages[1])
	}
}

func TestAgentsAwaitApproval(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	social := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "fake-social"}))
	account := must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}))
	_, token, err := o.core.AddUser(ctx, NewUser{Handle: "helper", Name: "Helper", Role: chatapi.RoleBot}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	agent := must[Actor](t)(o.core.Authenticate(ctx, token))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: social.ID, UserIDs: []string{agent.UserID, o.member.UserID}}))
	public := true
	draft := must[chatapi.Message](t)(o.core.Send(ctx, agent, chatapi.Outgoing{ChannelID: social.ID, TopicTitle: "Launch", Text: "We shipped!", Public: &public, ClientMsgID: "a1"}))
	if draft.Public || !draft.AwaitingApproval {
		t.Fatalf("the agent's public message: %+v", draft)
	}
	if _, found, _ := o.core.NextOutbound(ctx, account.ID); found {
		t.Fatal("an agent's message went out unapproved")
	}
	if _, err := o.core.Approve(ctx, agent, draft.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("an agent approving: %v", err)
	}
	if _, err := o.core.Approve(ctx, o.guest, draft.ID); !errors.Is(err, chatapi.ErrNotFound) {
		t.Fatalf("a guest outside the channel approving: %v", err)
	}
	approved := must[chatapi.Message](t)(o.core.Approve(ctx, o.member, draft.ID))
	if !approved.Public || approved.AwaitingApproval {
		t.Fatalf("approved: %+v", approved)
	}
	if out, found, _ := o.core.NextOutbound(ctx, account.ID); !found || out.Text != "We shipped!" {
		t.Fatalf("the approved message is not queued: %+v %v", out, found)
	}
	if _, err := o.core.Approve(ctx, o.member, draft.ID); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("approving twice: %v", err)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: social.ID}))
	if last := page.Messages[len(page.Messages)-1]; !last.Public || last.AwaitingApproval {
		t.Fatalf("in the history: %+v", last)
	}
}
