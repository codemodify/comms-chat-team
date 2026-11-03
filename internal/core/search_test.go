package core

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
)

func TestSearch(t *testing.T) {
	o := newOrg(t)
	ctx := context.Background()
	general := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "general"}))
	board := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "board", Private: true}))
	support := must[chatapi.Channel](t)(o.core.CreateChannel(ctx, o.owner, chatapi.NewChannel{Name: "support", Topics: chatapi.TopicsRequired}))
	must[struct{}](t)(struct{}{}, o.core.JoinChannel(ctx, o.member, general.ID))
	send := func(actor Actor, channel, topic, text string) chatapi.Message {
		t.Helper()
		*o.clock = o.clock.Add(time.Minute)
		return must[chatapi.Message](t)(o.core.Send(ctx, actor, chatapi.Outgoing{ChannelID: channel, TopicTitle: topic, Text: text, ClientMsgID: text}))
	}
	send(o.owner, general.ID, "", "Déploiement réussi: the build is green")
	edited := send(o.member, general.ID, "", "deploy tomorrow maybe")
	send(o.owner, board.ID, "", "secret deploy plans for the board")
	send(o.owner, support.ID, "Login fails", "deploy broke the login page")
	gone := send(o.owner, general.ID, "", "deploy notes to delete")

	texts := func(actor Actor, query string) []string {
		t.Helper()
		results := must[chatapi.SearchResults](t)(o.core.Search(ctx, actor, chatapi.SearchQuery{Query: query}))
		var out []string
		for _, hit := range results.Hits {
			out = append(out, hit.Message.Text)
		}
		return out
	}

	// Words match a word's start, accents and case ignored, newest first.
	if got := texts(o.owner, "DEPLOI"); len(got) != 1 || !strings.HasPrefix(got[0], "Déploiement") {
		t.Fatalf("accents and prefixes: %q", got)
	}
	if got := texts(o.owner, "deploy"); len(got) != 4 || got[0] != "deploy notes to delete" {
		t.Fatalf("newest first, private included for its member: %q", got)
	}
	// Permissions: bob is not in #board; a guest sees no public channel.
	if got := texts(o.member, "deploy"); slices.Contains(got, "secret deploy plans for the board") || len(got) != 3 {
		t.Fatalf("bob found: %q", got)
	}
	if got := texts(o.guest, "deploy"); len(got) != 0 {
		t.Fatalf("the guest found: %q", got)
	}
	// Operators.
	if got := texts(o.owner, "deploy from:@bob"); len(got) != 1 || got[0] != "deploy tomorrow maybe" {
		t.Fatalf("from: %q", got)
	}
	if got := texts(o.owner, "deploy in:#support"); len(got) != 1 {
		t.Fatalf("in: %q", got)
	}
	if got := texts(o.owner, `topic:"login fails"`); len(got) != 1 {
		t.Fatalf("topic with spaces, no words: %q", got)
	}
	if got := texts(o.owner, "deploy before:2026-11-03"); len(got) != 0 {
		t.Fatalf("before the day they were sent: %q", got)
	}
	if got := texts(o.owner, "deploy after:2026-11-02"); len(got) != 4 {
		t.Fatalf("after the day before: %q", got)
	}
	if _, err := o.core.Search(ctx, o.owner, chatapi.SearchQuery{Query: "before:yesterday"}); !errors.Is(err, chatapi.ErrInvalid) {
		t.Fatalf("a bad date: %v", err)
	}
	// FTS5's syntax typed is only text.
	for _, query := range []string{`deploy OR secret`, `"unbalanced`, `deploy*)`, `NEAR(deploy board)`, `-deploy`, `text:deploy`} {
		if _, err := o.core.Search(ctx, o.member, chatapi.SearchQuery{Query: query}); err != nil {
			t.Fatalf("%q: %v", query, err)
		}
	}
	if got := texts(o.member, "deploy OR secret"); len(got) != 0 {
		t.Fatalf("OR taken as an operator: %q", got)
	}
	// Edits and deletes reach the index.
	must[chatapi.Message](t)(o.core.Edit(ctx, o.member, chatapi.MessageEdit{ID: edited.ID, Text: "ship on friday"}))
	must[struct{}](t)(struct{}{}, o.core.Delete(ctx, o.owner, gone.ID))
	if got := texts(o.owner, "deploy"); len(got) != 2 || slices.Contains(got, "deploy notes to delete") || slices.Contains(got, "deploy tomorrow maybe") {
		t.Fatalf("after an edit and a delete: %q", got)
	}
	if got := texts(o.owner, "friday"); len(got) != 1 {
		t.Fatalf("the edit's words: %q", got)
	}
	// Snippets mark the words found.
	results := must[chatapi.SearchResults](t)(o.core.Search(ctx, o.owner, chatapi.SearchQuery{Query: "green"}))
	if len(results.Hits) != 1 || !strings.Contains(results.Hits[0].Snippet, MarkStart+"green"+MarkEnd) {
		t.Fatalf("the snippet: %+v", results.Hits)
	}
}

// A database made before search was added is migrated, its messages
// indexed: one at schema 1 as this package made it before data-sql kept
// the versions (in user_version), its baseline.
func TestSearchMigratesOldDatabases(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/old.db"
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	ana := Actor{UserID: "u1", DeviceID: "d1"}
	for _, statement := range []string{
		migrations[0],
		`PRAGMA user_version = 1`,
		`INSERT INTO org (id, name, created) VALUES (1, 'Acme', 0)`,
		`INSERT INTO users (id, handle, name, role, created) VALUES ('u1', 'ana', 'Ana', 'owner', 0)`,
		`INSERT INTO devices (id, user_id, name, token_hash, created) VALUES ('d1', 'u1', 'laptop', x'00', 0)`,
		`INSERT INTO channels (id, name, private, topics, created_by, created, last_seq) VALUES ('c1', 'general', 0, 'optional', 'u1', 0, 1)`,
		`INSERT INTO members (channel_id, user_id, joined) VALUES ('c1', 'u1', 0)`,
		`INSERT INTO messages (id, channel_id, seq, author_id, device_id, client_msg_id, text, created) VALUES ('m1', 'c1', 1, 'u1', 'd1', '1', 'written before search existed', 0)`,
	} {
		if _, err := old.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	c, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Search(ctx, ana, chatapi.SearchQuery{Query: "existed"})
	if err != nil || len(results.Hits) != 1 {
		t.Fatalf("after migrating: %+v %v", results, err)
	}
}
