package core

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
)

const mattermostExport = `{"type":"version","version":1}
{"type":"team","team":{"name":"eng","display_name":"Engineering","description":"Builders"}}
{"type":"team","team":{"name":"ops","display_name":"Operations"}}
{"type":"channel","channel":{"team":"eng","name":"town-square","display_name":"Town Square","type":"O","purpose":"Everyone"}}
{"type":"channel","channel":{"team":"eng","name":"secret","display_name":"Secret","type":"P"}}
{"type":"channel","channel":{"team":"ops","name":"town-square","display_name":"Town Square","type":"O"}}
{"type":"user","user":{"username":"ana","first_name":"Ana"}}
{"type":"user","user":{"username":"dave","first_name":"Dave","last_name":"Doe","roles":"system_user system_admin","teams":[{"name":"eng","channels":[{"name":"town-square"},{"name":"secret"}]}]}}
{"type":"user","user":{"username":"erin","nickname":"E","teams":[{"name":"eng","channels":[{"name":"town-square"}]},{"name":"ops","channels":[{"name":"town-square"}]}]}}
{"type":"post","post":{"team":"eng","channel":"town-square","user":"dave","message":"Deploy **today** at 5","create_at":1700000000000,"reactions":[{"user":"erin","emoji_name":"rocket"}],"replies":[{"user":"erin","message":"I'll watch it","create_at":1700000060000},{"user":"dave","message":"thanks @erin","create_at":1700000030000}]}}
{"type":"post","post":{"team":"eng","channel":"secret","user":"dave","message":"the plan","create_at":1700000100000}}
{"type":"post","post":{"team":"ops","channel":"town-square","user":"erin","message":"pager is quiet","create_at":1700000200000}}
{"type":"post","post":{"team":"eng","channel":"gone","user":"erin","message":"in a channel not listed","create_at":1700000300000}}
{"type":"direct_channel","direct_channel":{"members":["dave","erin"]}}
{"type":"direct_post","direct_post":{"channel_members":["erin","dave"],"user":"erin","message":"lunch?","create_at":1700000400000}}
`

func TestImportMattermost(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	if _, err := o.core.ImportMattermost(ctx, o.member, strings.NewReader(mattermostExport)); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member importing: %v", err)
	}
	report, err := o.core.ImportMattermost(ctx, o.owner, strings.NewReader(mattermostExport))
	if err != nil {
		t.Fatal(err)
	}
	if report.Users != 2 || report.Channels != 3 || report.Messages != 6 || report.Reactions != 1 || report.Skipped != 1 {
		t.Fatalf("the report: %+v", report)
	}
	again, err := o.core.ImportMattermost(ctx, o.owner, strings.NewReader(mattermostExport))
	if err != nil || again.Users != 0 || again.Channels != 0 || again.Messages != 0 {
		t.Fatalf("imported again: %+v %v", again, err)
	}

	snapshot := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner))
	byName := map[string]chatapi.Channel{}
	for _, c := range snapshot.Channels {
		byName[c.Name] = c
	}
	groups := map[string]string{}
	for _, g := range snapshot.Groups {
		groups[g.ID] = g.Name
	}
	general, secret, ops := byName["eng-town-square"], byName["eng-secret"], byName["ops-town-square"]
	if groups[general.GroupID] != "Engineering" || general.Purpose != "Everyone" || !secret.Private || groups[ops.GroupID] != "Operations" {
		t.Fatalf("the channels: %+v", byName)
	}
	var dave, erin chatapi.User
	for _, u := range snapshot.Users {
		switch u.Handle {
		case "dave":
			dave = u
		case "erin":
			erin = u
		}
	}
	if dave.Name != "Dave Doe" || dave.Role != chatapi.RoleAdmin || erin.Name != "E" || erin.Role != chatapi.RoleMember {
		t.Fatalf("the users: %+v %+v", dave, erin)
	}
	if !slices.Contains(secret.Members, dave.ID) || slices.Contains(secret.Members, erin.ID) {
		t.Fatalf("#eng-secret's members: %v", secret.Members)
	}

	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID}))
	if len(page.Messages) != 3 || page.Messages[0].Text != "Deploy **today** at 5" || page.Messages[0].AuthorID != dave.ID ||
		page.Messages[0].Created.UnixMilli() != 1700000000000 || len(page.Messages[0].Reactions) != 1 || page.Messages[0].Reactions[0].Emoji != ":rocket:" {
		t.Fatalf("#eng-town-square: %+v", page.Messages)
	}
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: general.ID}))
	if len(topics) != 1 || topics[0].RootID != page.Messages[0].ID || topics[0].Replies != 2 {
		t.Fatalf("the thread: %+v", topics)
	}
	thread := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID, TopicID: topics[0].ID}))
	if len(thread.Messages) != 2 || thread.Messages[0].Text != "thanks @erin" || thread.Messages[1].Text != "I'll watch it" {
		t.Fatalf("the replies, in order: %+v", thread.Messages)
	}
	if !slices.Contains(thread.Messages[0].Mentions, erin.ID) {
		t.Fatalf("the mention: %+v", thread.Messages[0])
	}

	erinActor := Actor{UserID: erin.ID, DeviceID: "x"}
	direct := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, erinActor, []string{dave.ID}))
	dms := must[chatapi.HistoryPage](t)(o.core.History(ctx, erinActor, chatapi.HistoryQuery{ChannelID: direct.ID}))
	if len(dms.Messages) != 1 || dms.Messages[0].Text != "lunch?" {
		t.Fatalf("the direct conversation: %+v", dms.Messages)
	}
	// Imported is read.
	for _, read := range must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, erinActor)).Reads {
		if read.ChannelID == general.ID && read.TopicID == "" && read.LastReadSeq != general.LastSeq {
			t.Fatalf("erin's read pointer in #eng-town-square: %d of %d", read.LastReadSeq, general.LastSeq)
		}
	}

	if _, err := o.core.ImportMattermost(ctx, o.owner, strings.NewReader("{not json\n")); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a broken line: %v", err)
	}
}
