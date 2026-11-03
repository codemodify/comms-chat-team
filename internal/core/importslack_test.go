package core

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-chat-team/chatapi"
	vfszip "goframework.io/vfs-source-archive-zip"
	disk "goframework.io/vfs-source-disk"
)

// slackExport writes a small export as Slack writes one.
func slackExport(t *testing.T) string {
	folder := t.TempDir()
	files := map[string]string{
		"users.json": `[
			{"id":"U1","name":"ana","real_name":"Ana Ionescu","profile":{"real_name":"Ana Ionescu"}},
			{"id":"U2","name":"dave","real_name":"Dave Doe","profile":{"real_name":"Dave Doe"}},
			{"id":"U3","name":"old.timer","deleted":true,"profile":{"real_name":"Old Timer"}},
			{"id":"B1","name":"deploybot","is_bot":true,"profile":{"real_name":"Deploy Bot"}}]`,
		"channels.json": `[{"id":"C1","name":"engineering","members":["U1","U2"],"purpose":{"value":"Building things"}}]`,
		"engineering/2024-01-02.json": `[
			{"type":"message","user":"U2","text":"Reply in thread","ts":"1704189600.000200","thread_ts":"1704189500.000100"},
			{"type":"message","subtype":"channel_join","user":"U3","text":"<@U3> has joined","ts":"1704189700.000300"}]`,
		"engineering/2024-01-01.json": `[
			{"type":"message","user":"U1","text":"Hello <@U2>, see <https://example.com|the doc> &amp; <#C1|engineering>","ts":"1704189500.000100",
			 "reactions":[{"name":"tada","users":["U2"],"count":1}]}]`,
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func zipOf(t *testing.T, folder string) string {
	archive := filepath.Join(t.TempDir(), "export.zip")
	file, _ := os.Create(archive)
	writer := zip.NewWriter(file)
	filepath.Walk(folder, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		name, _ := filepath.Rel(folder, path)
		w, _ := writer.Create(filepath.ToSlash(name))
		data, _ := os.ReadFile(path)
		w.Write(data)
		return nil
	})
	writer.Close()
	file.Close()
	return archive
}

func TestImportSlack(t *testing.T) {
	o := newOrg(t) // ana (owner), bob, cy
	ctx := context.Background()
	folder := slackExport(t)
	export, err := disk.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer export.Close()
	report, err := o.core.ImportSlack(ctx, o.owner, export)
	if err != nil {
		t.Fatal(err)
	}
	// ana is matched by handle; dave, the old timer and the bot are added.
	if report.Users != 3 || report.Channels != 1 || report.Messages != 2 || report.Reactions != 1 || report.Skipped != 1 {
		t.Fatalf("the report: %+v", report)
	}
	engineering := must[chatapi.Channel](t)(o.core.ChannelNamed(ctx, "engineering"))
	if engineering.Purpose != "Building things" {
		t.Fatalf("the channel: %+v", engineering)
	}
	page := must[chatapi.HistoryPage](t)(o.core.History(ctx, o.owner, chatapi.HistoryQuery{ChannelID: engineering.ID}))
	root, reply := page.Messages[0], page.Messages[1]
	if root.Text != "Hello @dave, see [the doc](https://example.com) & #engineering" || root.Created.Year() != 2024 {
		t.Fatalf("the first message: %+v", root)
	}
	dave := must[chatapi.User](t)(userByHandle(ctx, o.core.db, "dave"))
	if len(root.Mentions) != 1 || root.Mentions[0] != dave.ID || len(root.Reactions) != 1 || root.Reactions[0].Emoji != ":tada:" {
		t.Fatalf("its mentions and reactions: %+v", root)
	}
	if reply.TopicID == "" || reply.AuthorID != dave.ID {
		t.Fatalf("the thread's reply: %+v", reply)
	}
	topics := must[[]chatapi.Topic](t)(o.core.Topics(ctx, o.owner, chatapi.TopicQuery{ChannelID: engineering.ID}))
	if len(topics) != 1 || topics[0].RootID != root.ID {
		t.Fatalf("the thread: %+v", topics)
	}
	old := must[chatapi.User](t)(userByHandle(ctx, o.core.db, "old.timer"))
	bot := must[chatapi.User](t)(userByHandle(ctx, o.core.db, "deploybot"))
	if !old.Deactivated || bot.Role != chatapi.RoleBot {
		t.Fatalf("the old timer: %+v; the bot: %+v", old, bot)
	}
	// An archive is not news: no unread for ana.
	read := int64(-1)
	for _, r := range must[chatapi.Snapshot](t)(o.core.Snapshot(ctx, o.owner)).Reads {
		if r.ChannelID == engineering.ID && r.TopicID == "" {
			read = r.LastReadSeq
		}
	}
	if read != 2 {
		t.Fatalf("ana's read pointer: %d", read)
	}

	// Again, as the zip Slack gives: nothing is imported twice.
	archive, err := disk.Open(filepath.Dir(zipOf(t, folder)))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	zipped, err := vfszip.Open(ctx, archive, "export.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer zipped.Close()
	again, err := o.core.ImportSlack(ctx, o.owner, zipped)
	if err != nil {
		t.Fatal(err)
	}
	if again.Users != 0 || again.Channels != 0 || again.Messages != 0 {
		t.Fatalf("imported twice: %+v", again)
	}
	if _, err := o.core.ImportSlack(ctx, o.member, export); err == nil || !strings.Contains(err.Error(), "admins only") {
		t.Fatalf("a member importing: %v", err)
	}
}
