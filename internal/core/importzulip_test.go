package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	disk "goframework.io/vfs-source-disk"
)

// zulipExport writes a small export as Zulip writes one: a folder of
// realm.json and messages-*.json, in a folder of its own.
func zulipExport(t *testing.T) string {
	folder := t.TempDir()
	files := map[string]string{
		"realm.json": `{
			"zerver_realm": [{"id": 2, "name": "Acme", "string_id": "acme"}],
			"zerver_userprofile": [
				{"id": 10, "email": "user10@acme.zulipchat.com", "delivery_email": "ana@acme.example", "full_name": "Ana Ionescu", "is_active": true, "role": 100},
				{"id": 11, "email": "dave@acme.example", "delivery_email": "dave@acme.example", "full_name": "Dave Doe", "is_active": true, "role": 200},
				{"id": 12, "email": "erin@acme.example", "full_name": "Erin", "is_active": true, "role": 400},
				{"id": 13, "email": "gus@acme.example", "full_name": "Gus", "is_active": false, "role": 600},
				{"id": 14, "email": "ci-bot@acme.zulipchat.com", "full_name": "CI", "is_active": true, "is_bot": true, "role": 400}],
			"zerver_userprofile_crossrealm": [{"id": 1, "email": "welcome-bot@zulip.com"}],
			"zerver_stream": [
				{"id": 1, "name": "engineering", "description": "Building things", "invite_only": false},
				{"id": 2, "name": "leads", "invite_only": true},
				{"id": 3, "name": "!DEACTIVATED:old-stuff", "deactivated": true}],
			"zerver_recipient": [
				{"id": 20, "type": 2, "type_id": 1}, {"id": 21, "type": 2, "type_id": 2}, {"id": 22, "type": 2, "type_id": 3},
				{"id": 30, "type": 1, "type_id": 10}, {"id": 31, "type": 1, "type_id": 11}, {"id": 32, "type": 1, "type_id": 12},
				{"id": 40, "type": 3, "type_id": 1}],
			"zerver_subscription": [
				{"user_profile": 10, "recipient": 20, "active": true}, {"user_profile": 11, "recipient": 20, "active": true},
				{"user_profile": 12, "recipient": 20, "active": true}, {"user_profile": 13, "recipient": 20, "active": false},
				{"user_profile": 11, "recipient": 21, "active": true},
				{"user_profile": 10, "recipient": 40}, {"user_profile": 11, "recipient": 40}, {"user_profile": 12, "recipient": 40}],
			"zerver_reaction": [
				{"user_profile": 12, "message": 100, "emoji_name": "+1", "emoji_code": "1f44d", "reaction_type": "unicode_emoji"},
				{"user_profile": 10, "message": 100, "emoji_name": "party_parrot", "emoji_code": "7", "reaction_type": "realm_emoji"}]
		}`,
		"messages-000001.json": `{"zerver_message": [
			{"id": 102, "sender": 12, "recipient": 20, "subject": "deploys", "content": "@**Dave Doe|11** watching it\n` + "```quote\\nDeploy at 5\\n```" + `", "date_sent": 1700000060.5},
			{"id": 100, "sender": 11, "recipient": 20, "subject": "deploys", "content": "Deploy **today** at 5, see #**leads>plans**", "date_sent": 1700000000.0},
			{"id": 101, "sender": 11, "recipient": 20, "subject": "lunch", "content": "@**all** pizza? cc @_**Erin**", "date_sent": 1700000030.0},
			{"id": 103, "sender": 11, "recipient": 21, "subject": "", "content": "the plan", "date_sent": 1700000100.0},
			{"id": 104, "sender": 1, "recipient": 32, "subject": "", "content": "Welcome to Zulip!", "date_sent": 1700000150.0}]}`,
		"messages-000002.json": `{"zerver_message": [
			{"id": 105, "sender": 12, "recipient": 31, "subject": "", "content": "lunch?", "date_sent": 1700000200.0},
			{"id": 106, "sender": 10, "recipient": 40, "subject": "", "content": "all three of us", "date_sent": 1700000300.0},
			{"id": 107, "sender": 10, "recipient": 30, "subject": "", "content": "a note to myself", "date_sent": 1700000400.0}]}`,
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Join(folder, "zulip-export-abc"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "zulip-export-abc", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func TestImportZulip(t *testing.T) {
	o := newOrg(t) // ana (owner), bob, cy
	ctx := context.Background()
	export, err := disk.Open(zulipExport(t))
	if err != nil {
		t.Fatal(err)
	}
	defer export.Close()
	if _, err := o.core.ImportZulip(ctx, o.member, export); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a member importing: %v", err)
	}
	report, err := o.core.ImportZulip(ctx, o.owner, export)
	if err != nil {
		t.Fatal(err)
	}
	// ana is ana; welcome-bot's message and the note to self left out.
	if report.Users != 4 || report.Channels != 3 || report.Messages != 6 || report.Reactions != 2 || report.Skipped != 2 {
		t.Fatalf("the report: %+v", report)
	}
	if again, err := o.core.ImportZulip(ctx, o.owner, export); err != nil || again.Users != 0 || again.Channels != 0 || again.Messages != 0 {
		t.Fatalf("imported again: %+v %v", again, err)
	}

	snapshot := must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner))
	users := map[string]chatapi.User{}
	for _, u := range snapshot.Users {
		users[u.Handle] = u
	}
	dave, erin, gus, bot := users["dave"], users["erin"], users["gus"], users["ci-bot"]
	if dave.Role != chatapi.RoleAdmin || dave.Name != "Dave Doe" || erin.Role != chatapi.RoleMember || gus.Role != chatapi.RoleGuest ||
		!gus.Deactivated || bot.Role != chatapi.RoleBot {
		t.Fatalf("the users: %+v", users)
	}
	channels := map[string]chatapi.Channel{}
	for _, c := range snapshot.Channels {
		channels[c.Name] = c
	}
	engineering, leads, old := channels["engineering"], channels["leads"], channels["old-stuff"]
	if engineering.Topics != chatapi.TopicsRequired || engineering.Purpose != "Building things" || !leads.Private || !old.Archived {
		t.Fatalf("the channels: %+v", channels)
	}
	if !slices.Contains(engineering.Members, erin.ID) || slices.Contains(engineering.Members, gus.ID) ||
		!slices.Contains(leads.Members, dave.ID) || slices.Contains(leads.Members, erin.ID) {
		t.Fatalf("the members: %v %v", engineering.Members, leads.Members)
	}

	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: engineering.ID}))
	byTitle := map[string]chatapi.Topic{}
	for _, topic := range topics {
		byTitle[topic.Title] = topic
	}
	if len(topics) != 2 || byTitle["deploys"].RootID != "" {
		t.Fatalf("the topics: %+v", topics)
	}
	deploys := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: engineering.ID, TopicID: byTitle["deploys"].ID}))
	if len(deploys.Messages) != 2 {
		t.Fatalf("#engineering > deploys: %+v", deploys.Messages)
	}
	first, second := deploys.Messages[0], deploys.Messages[1]
	if first.Text != "Deploy **today** at 5, see #leads > plans" || first.AuthorID != dave.ID || first.Created.UnixMilli() != 1700000000000 {
		t.Fatalf("the first: %+v", first)
	}
	if second.Text != "@dave watching it\n> Deploy at 5" || second.Created.UnixMilli() != 1700000060500 || !slices.Contains(second.Mentions, dave.ID) {
		t.Fatalf("the second: %+v", second)
	}
	var emoji []string
	for _, r := range first.Reactions {
		emoji = append(emoji, r.Emoji)
	}
	slices.Sort(emoji)
	if !slices.Equal(emoji, []string{":party_parrot:", "👍"}) {
		t.Fatalf("the reactions: %v", emoji)
	}
	lunch := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: engineering.ID, TopicID: byTitle["lunch"].ID}))
	if len(lunch.Messages) != 1 || lunch.Messages[0].Text != "@all pizza? cc Erin" {
		t.Fatalf("the lunch topic: %+v", lunch.Messages)
	}
	leadTopics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: leads.ID}))
	if len(leadTopics) != 1 || leadTopics[0].Title != "general chat" {
		t.Fatalf("the topic without a name: %+v", leadTopics)
	}

	erinActor := Actor{UserID: erin.ID, DeviceID: "x"}
	direct := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, erinActor, []string{dave.ID}))
	if dms := must[chatapi.HistoryPage](t)(o.core.History(ctx, erinActor, chatapi.HistoryQuery{ChannelID: direct.ID})); len(dms.Messages) != 1 || dms.Messages[0].Text != "lunch?" {
		t.Fatalf("the direct conversation: %+v", dms.Messages)
	}
	group := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, erinActor, []string{dave.ID, o.owner.UserID}))
	if dms := must[chatapi.HistoryPage](t)(o.core.History(ctx, erinActor, chatapi.HistoryQuery{ChannelID: group.ID})); len(dms.Messages) != 1 || dms.Messages[0].AuthorID != o.owner.UserID {
		t.Fatalf("the group conversation: %+v", dms.Messages)
	}
	for _, read := range must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, erinActor)).Reads {
		if read.ChannelID == engineering.ID && read.TopicID == "" && read.LastReadSeq != engineering.LastSeq {
			t.Fatalf("erin's read pointer in #engineering: %d of %d", read.LastReadSeq, engineering.LastSeq)
		}
	}

	empty, err := disk.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if _, err := o.core.ImportZulip(ctx, o.owner, empty); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("not an export: %v", err)
	}
}
