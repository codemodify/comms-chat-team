package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	disk "goframework.io/vfs-source-disk"
)

// count counts the rows a query finds.
func count(t *testing.T, c *Core, query string, args ...any) int {
	t.Helper()
	var n int
	if err := c.db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestDeleteChannel: a channel deleted for good: every row of its content,
// its search entries, its files' bytes no other file shares, its events;
// told to those who saw it; an audit entry kept; who may and which not.
func TestDeleteChannel(t *testing.T) {
	folder := t.TempDir()
	blobs, err := disk.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	o := newOrgWith(t, Options{Blobs: blobs})
	ctx := context.Background()
	onDisk := func(sum string) bool {
		_, err := os.Stat(filepath.Join(folder, filepath.FromSlash(blobName(sum))))
		return err == nil
	}
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	work := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.member, chatapi.NewChannel{Name: "work"}))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.member, chatapi.Members{ChannelID: work.ID, UserIDs: []string{o.owner.UserID, o.guest.UserID}}))
	only := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: work.ID, Name: "only.txt"}, strings.NewReader("only here")))
	shared := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: work.ID, Name: "shared.txt"}, strings.NewReader("in both")))
	unattached := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: work.ID, Name: "draft.txt"}, strings.NewReader("never sent")))
	elsewhere := must[chatapi.File](t)(o.core.Upload(ctx, o.owner, chatapi.NewFile{ChannelID: general.ID, Name: "same.txt"}, strings.NewReader("in both")))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: general.ID, Text: "keep me", ClientMsgID: "g1", Files: []string{elsewhere.ID}}))
	root := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: work.ID, Text: "zebracorn plans @ana", ClientMsgID: "w1", Files: []string{only.ID, shared.ID}}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: work.ID, ThreadOf: root.ID, Text: "zebracorn reply", ClientMsgID: "w2"}))
	must[chatapi.Message](t)(o.core.Edit(ctx, o.member, chatapi.MessageEdit{ID: root.ID, Text: "zebracorn plans, @ana"}))
	must[chatapi.Message](t)(o.core.React(ctx, o.owner, chatapi.Reaction{MessageID: root.ID, Emoji: "👍"}))
	must[struct{}](t)(struct{}{}, o.core.SetNotify(ctx, o.owner, chatapi.ChannelNotify{ChannelID: work.ID, Level: chatapi.NotifyAll}))
	if hits := must[chatapi.SearchResults](t)(o.core.Search(ctx, o.owner, chatapi.SearchQuery{Query: "zebracorn"})).Hits; len(hits) != 2 {
		t.Fatalf("found before: %d", len(hits))
	}

	// Who may not, and which not.
	if err := o.core.DeleteChannel(ctx, o.owner, chatapi.ChannelDelete{ID: general.ID}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("#general deleted: %v", err)
	}
	if err := o.core.DeleteChannel(ctx, o.guest, chatapi.ChannelDelete{ID: work.ID}); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest deleting: %v", err)
	}
	if err := o.core.DeleteChannel(ctx, o.member, chatapi.ChannelDelete{ID: work.ID}); !errors.Is(err, chatapi.ErrReauth) {
		t.Fatalf("its creator, without a grant: %v", err)
	}
	dm := must[chatapi.Channel](t)(o.core.OpenDirect(ctx, o.owner, []string{o.member.UserID}))
	grant := grantFor(t, o, o.owner, "ana")
	if err := o.core.DeleteChannel(ctx, o.owner, chatapi.ChannelDelete{ID: dm.ID, Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a direct conversation deleted: %v", err)
	}
	social := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "social"}))
	must[BridgeAccount](t)(o.core.AddBridge(ctx, o.owner, NewBridge{ChannelID: social.ID, Connector: "bridge-fake"}))
	if err := o.core.DeleteChannel(ctx, o.owner, chatapi.ChannelDelete{ID: social.ID, Reauth: grant}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a bridged channel deleted: %v", err)
	}

	// Its creator deletes it, with a grant.
	bobGrant := grantFor(t, o, o.member, "bob")
	must[struct{}](t)(struct{}{}, o.core.DeleteChannel(ctx, o.member, chatapi.ChannelDelete{ID: work.ID, Reauth: bobGrant}))
	for table, query := range map[string]string{
		"messages":      `SELECT COUNT(*) FROM messages WHERE channel_id = ?`,
		"topics":        `SELECT COUNT(*) FROM topics WHERE channel_id = ?`,
		"reads":         `SELECT COUNT(*) FROM reads WHERE channel_id = ?`,
		"mentions":      `SELECT COUNT(*) FROM mentions WHERE channel_id = ?`,
		"members":       `SELECT COUNT(*) FROM members WHERE channel_id = ?`,
		"notify_levels": `SELECT COUNT(*) FROM notify_levels WHERE channel_id = ?`,
		"files":         `SELECT COUNT(*) FROM files WHERE channel_id = ?`,
		"events":        `SELECT COUNT(*) FROM events WHERE channel_id = ?`,
		"channels":      `SELECT COUNT(*) FROM channels WHERE id = ?`,
	} {
		if n := count(t, o.core, query, work.ID); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	for table, query := range map[string]string{
		"reactions": `SELECT COUNT(*) FROM reactions WHERE message_id = ?`, "revisions": `SELECT COUNT(*) FROM revisions WHERE message_id = ?`,
		"message_files": `SELECT COUNT(*) FROM message_files WHERE message_id = ?`,
	} {
		if n := count(t, o.core, query, root.ID); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if hits := must[chatapi.SearchResults](t)(o.core.Search(ctx, o.owner, chatapi.SearchQuery{Query: "zebracorn"})).Hits; len(hits) != 0 {
		t.Fatalf("found after: %+v", hits)
	}
	if n := count(t, o.core, `SELECT COUNT(*) FROM messages_fts WHERE messages_fts MATCH 'zebracorn'`); n != 0 {
		t.Fatalf("%d search entries left", n)
	}
	if onDisk(only.SHA256) || onDisk(unattached.SHA256) || !onDisk(shared.SHA256) {
		t.Fatalf("on disk: its own %v, unattached %v, shared with #general %v", onDisk(only.SHA256), onDisk(unattached.SHA256), onDisk(shared.SHA256))
	}
	if page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID})); len(page.Messages) != 1 || len(page.Messages[0].Files) != 1 {
		t.Fatalf("#general touched: %+v", page.Messages)
	}
	// Told: ana (a member, not a guest) by the event to everyone; cy (a
	// guest member) by one of her own; both carry the ID alone.
	for name, actor := range map[string]Actor{"ana": o.owner, "cy": o.guest} {
		events := must[[]chatapi.Event](t)(o.core.Events(ctx, actor, 0, 1000))
		last := events[len(events)-1]
		if last.Kind != chatapi.ChannelDeleted || last.Channel.ID != work.ID || last.Channel.Name != "" {
			t.Errorf("%s told: %+v", name, last)
		}
	}
	audit := must[[]AuditEntry](t)(o.core.Audit(ctx, 10))
	if len(audit) != 1 || audit[0].Action != "channel.delete" || audit[0].TargetID != work.ID || audit[0].UserID != o.member.UserID {
		t.Fatalf("the audit: %+v", audit)
	}

	// A private channel: told to its members only.
	secret := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "secret", Private: true}))
	must[struct{}](t)(struct{}{}, o.core.DeleteChannel(ctx, o.owner, chatapi.ChannelDelete{ID: secret.ID, Reauth: grant}))
	for _, event := range must[[]chatapi.Event](t)(o.core.Events(ctx, o.member, 0, 1000)) {
		if event.Kind == chatapi.ChannelDeleted && event.Channel.ID == secret.ID {
			t.Fatal("bob told of a private channel he was not in")
		}
	}
	// The command line: no grant.
	scratch := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "scratch"}))
	must[struct{}](t)(struct{}{}, o.core.DeleteChannel(ctx, must[Actor](t)(o.core.Owner(ctx)), chatapi.ChannelDelete{ID: scratch.ID}))
}

// TestDeleteTopic: a topic deleted for good with its messages; a thread,
// its replies (the message it started stays); who may.
func TestDeleteTopic(t *testing.T) {
	o := newOrgWith(t, Options{Blobs: memoryBlobs(t)})
	ctx := context.Background()
	support := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired}))
	must[struct{}](t)(struct{}{}, o.core.AddMembers(ctx, o.owner, chatapi.Members{ChannelID: support.ID, UserIDs: []string{o.member.UserID, o.guest.UserID}}))
	file := must[chatapi.File](t)(o.core.Upload(ctx, o.member, chatapi.NewFile{ChannelID: support.ID, Name: "trace.txt"}, strings.NewReader("trace")))
	first := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Quokka", Text: "quokka down", ClientMsgID: "1", Files: []string{file.ID}}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Quokka", Text: "quokka up", ClientMsgID: "2"}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.owner, chatapi.Outgoing{ChannelID: support.ID, TopicTitle: "Other", Text: "stays", ClientMsgID: "3"}))
	topic := must[chatapi.Topic](t)(o.core.TopicNamed(ctx, "support", "Quokka"))
	if err := o.core.DeleteTopic(ctx, o.guest, topic.ID); !errors.Is(err, chatapi.ErrForbidden) {
		t.Fatalf("a guest deleting: %v", err)
	}
	// Bob started it.
	must[struct{}](t)(struct{}{}, o.core.DeleteTopic(ctx, o.member, topic.ID))
	if n := count(t, o.core, `SELECT COUNT(*) FROM messages WHERE id = ? OR topic_id = ?`, first.ID, topic.ID); n != 0 {
		t.Fatalf("%d messages left", n)
	}
	if n := count(t, o.core, `SELECT COUNT(*) FROM files WHERE id = ?`, file.ID); n != 0 {
		t.Fatal("its file's row left")
	}
	if hits := must[chatapi.SearchResults](t)(o.core.Search(ctx, o.owner, chatapi.SearchQuery{Query: "quokka"})).Hits; len(hits) != 0 {
		t.Fatalf("found after: %+v", hits)
	}
	if n := count(t, o.core, `SELECT COUNT(*) FROM events WHERE CAST(payload AS TEXT) LIKE '%quokka%'`); n != 0 {
		t.Fatalf("%d kept events still tell it", n)
	}
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: support.ID}))
	if len(topics) != 1 || topics[0].Title != "Other" {
		t.Fatalf("topics after: %+v", topics)
	}
	events := must[[]chatapi.Event](t)(o.core.Events(ctx, o.guest, 0, 1000))
	if last := events[len(events)-1]; last.Kind != chatapi.TopicDeleted || last.Topic.ID != topic.ID {
		t.Fatalf("cy told: %+v", last)
	}

	// A thread: its replies go, its first message stays.
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.member, chatapi.NewChannel{Name: "general"}))
	root := must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: general.ID, Text: "root", ClientMsgID: "4"}))
	must[chatapi.Message](t)(o.core.Send(ctx, o.member, chatapi.Outgoing{ChannelID: general.ID, ThreadOf: root.ID, Text: "reply", ClientMsgID: "5"}))
	thread := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: general.ID}))[0]
	// Ana: an admin, neither its starter nor the channel's maker.
	must[struct{}](t)(struct{}{}, o.core.DeleteTopic(ctx, o.owner, thread.ID))
	if page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: general.ID})); len(page.Messages) != 1 || page.Messages[0].ID != root.ID {
		t.Fatalf("#general after its thread's delete: %+v", page.Messages)
	}
	if audit := must[[]AuditEntry](t)(o.core.Audit(ctx, 10)); len(audit) != 2 || audit[0].Action != "topic.delete" {
		t.Fatalf("the audit: %+v", audit)
	}
}
