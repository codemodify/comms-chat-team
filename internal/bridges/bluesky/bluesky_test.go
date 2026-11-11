package bluesky

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges"
	"github.com/codemodify/comms-chat-team/internal/core"
	spec "goframework.io/app-spec"
	"goframework.io/app-spec/kit/pluginhost"
	"goframework.io/app-spec/protocol"
)

// pds is a fake Bluesky PDS (and chat service behind it): the XRPC methods
// the connector calls, over what the test puts in it.
type pds struct {
	t             *testing.T
	lock          sync.Mutex
	access        string
	expired       bool // the access token is refused as expired, once
	refreshes     int
	posts         map[string]postView
	feed          []string // own posts' URIs, the newest first
	notifications []notification
	chatLog       []map[string]any
	created       []map[string]any // records created
	sent          []map[string]any // direct messages sent
}

const me = "did:plc:acme"

func newPDS(t *testing.T) (*pds, *httptest.Server) {
	p := &pds{t: t, access: "a1", posts: map[string]postView{}}
	server := httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(server.Close)
	return p, server
}

func (thisRef *pds) fail(w http.ResponseWriter, status int, name string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": name, "message": name})
}

func (thisRef *pds) serve(w http.ResponseWriter, r *http.Request) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	nsid := strings.TrimPrefix(r.URL.Path, "/xrpc/")
	var body map[string]any
	if r.Method == http.MethodPost {
		json.NewDecoder(r.Body).Decode(&body)
	}
	answer := func(value any) { json.NewEncoder(w).Encode(value) }
	switch nsid {
	case "com.atproto.server.createSession":
		if body["identifier"] != "acme.bsky.social" || body["password"] != "app-pass" {
			thisRef.fail(w, 401, "AuthenticationRequired")
			return
		}
		answer(session{DID: me, Handle: "acme.bsky.social", Access: thisRef.access, Refresh: "r1"})
		return
	case "com.atproto.server.refreshSession":
		if r.Header.Get("Authorization") != "Bearer r1" {
			thisRef.fail(w, 400, "InvalidToken")
			return
		}
		thisRef.refreshes++
		thisRef.access = fmt.Sprintf("a%d", thisRef.refreshes+1)
		answer(session{DID: me, Handle: "acme.bsky.social", Access: thisRef.access, Refresh: "r1"})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+thisRef.access || thisRef.expired {
		thisRef.expired = false
		thisRef.fail(w, 400, "ExpiredToken")
		return
	}
	chat := strings.HasPrefix(nsid, "chat.")
	if chat != (r.Header.Get("Atproto-Proxy") == chatProxy) {
		thisRef.fail(w, 400, "the chat service is reached through the proxy, only it")
		return
	}
	query := r.URL.Query()
	switch nsid {
	case "app.bsky.feed.getAuthorFeed":
		if query.Get("actor") != me || query.Get("filter") != "posts_no_replies" {
			thisRef.fail(w, 400, "InvalidRequest")
			return
		}
		var feed []map[string]any
		for _, uri := range thisRef.feed {
			feed = append(feed, map[string]any{"post": thisRef.posts[uri]})
		}
		answer(map[string]any{"feed": feed})
	case "app.bsky.notification.listNotifications":
		answer(map[string]any{"notifications": thisRef.notifications})
	case "app.bsky.feed.getPosts":
		var posts []postView
		for _, uri := range query["uris"] {
			if post, ok := thisRef.posts[uri]; ok {
				posts = append(posts, post)
			}
		}
		answer(map[string]any{"posts": posts})
	case "com.atproto.identity.resolveHandle":
		if query.Get("handle") != "alice.bsky.social" {
			thisRef.fail(w, 400, "InvalidRequest")
			return
		}
		answer(map[string]string{"did": "did:plc:alice"})
	case "com.atproto.repo.createRecord":
		thisRef.created = append(thisRef.created, body)
		uri := fmt.Sprintf("at://%s/app.bsky.feed.post/new%d", me, len(thisRef.created))
		answer(strongRef{URI: uri, CID: "cid-new"})
	case "chat.bsky.convo.getLog":
		after := query.Get("cursor")
		var logs []map[string]any
		last := after
		for _, entry := range thisRef.chatLog {
			if entry["rev"].(string) > after {
				logs = append(logs, entry)
				last = entry["rev"].(string)
			}
		}
		answer(map[string]any{"logs": logs, "cursor": last})
	case "chat.bsky.convo.getConvo":
		answer(map[string]any{"convo": map[string]any{"id": query.Get("convoId"), "members": []profile{
			{DID: me, Handle: "acme.bsky.social"}, {DID: "did:plc:carol", Handle: "carol.bsky.social"}}}})
	case "chat.bsky.convo.sendMessage":
		thisRef.sent = append(thisRef.sent, body)
		answer(map[string]any{"id": "m-sent", "text": "x", "sentAt": "2026-11-03T10:00:00Z", "sender": map[string]string{"did": me}})
	case "app.bsky.actor.getProfile":
		answer(profile{DID: query.Get("actor"), Handle: "carol.bsky.social"})
	default:
		thisRef.fail(w, 501, "MethodNotImplemented")
	}
}

func (thisRef *pds) addPost(uri, author, handle, text, at string, reply *replyRef) postView {
	post := postView{URI: uri, CID: "cid-" + uri[strings.LastIndex(uri, "/")+1:], Author: profile{DID: author, Handle: handle},
		Record: postRecord{Text: text, CreatedAt: at, Reply: reply}, IndexedAt: at}
	thisRef.posts[uri] = post
	if author == me && reply == nil {
		thisRef.feed = append([]string{uri}, thisRef.feed...)
	}
	return post
}

func (thisRef *pds) notify(post postView, reason, name string) {
	thisRef.notifications = append([]notification{{URI: post.URI, CID: post.CID, Reason: reason, Record: post.Record, IndexedAt: post.IndexedAt,
		Author: profile{DID: post.Author.DID, Handle: post.Author.Handle, DisplayName: name}}}, thisRef.notifications...)
}

func TestBluesky(t *testing.T) {
	ctx := context.Background()
	p, server := newPDS(t)
	launch := p.addPost("at://"+me+"/app.bsky.feed.post/p1", me, "acme.bsky.social", "We launched v2 today!", "2026-11-03T09:00:00.000Z", nil)
	ref := &replyRef{Root: strongRef{launch.URI, launch.CID}, Parent: strongRef{launch.URI, launch.CID}}
	p.notify(p.addPost("at://did:plc:alice/app.bsky.feed.post/r1", "did:plc:alice", "alice.bsky.social", "Congrats! Does it import v1?", "2026-11-03T09:05:00.000Z", ref), "reply", "Alice")
	p.notify(p.addPost("at://did:plc:bob/app.bsky.feed.post/m1", "did:plc:bob", "bob.bsky.social", "@acme.bsky.social is great", "2026-11-03T09:06:00.000Z", nil), "mention", "Bob")
	p.notify(p.addPost("at://did:plc:dan/app.bsky.feed.post/l1", "did:plc:dan", "dan.bsky.social", "", "2026-11-03T09:07:00.000Z", nil), "like", "Dan")
	p.chatLog = append(p.chatLog, map[string]any{"$type": "chat.bsky.convo.defs#logCreateMessage", "rev": "001", "convoId": "c1",
		"message": map[string]any{"id": "old", "text": "from before the bridge", "sentAt": "2026-11-01T09:00:00Z", "sender": map[string]string{"did": "did:plc:carol"}}})

	if _, err := open(ctx, bridgeapi.Open{Settings: map[string]string{"service": server.URL}}); err == nil {
		t.Fatal("opened without credentials")
	}
	opened, err := open(ctx, bridgeapi.Open{Settings: map[string]string{"service": server.URL},
		Credentials: map[string]string{"identifier": "acme.bsky.social", "password": "app-pass"}})
	if err != nil {
		t.Fatal(err)
	}
	a := opened.(*account)
	if caps, _ := a.Describe(ctx); caps.Platform != "bluesky" || caps.MaxText != 300 || !caps.DMs {
		t.Fatalf("capabilities: %+v", caps)
	}

	// The first read: the posts and the notifications' latest, not the
	// conversations' past.
	batch, err := a.Next(ctx, bridgeapi.NextRequest{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := func(events []bridgeapi.Inbound) string {
		var out []string
		for _, e := range events {
			out = append(out, string(e.Kind)+":"+e.ID[strings.LastIndex(e.ID, "/")+1:])
		}
		return strings.Join(out, " ")
	}
	if got := kinds(batch.Events); got != "post:p1 comment:r1 mention:m1" {
		t.Fatalf("the first read: %s", got)
	}
	post, comment, mention := batch.Events[0], batch.Events[1], batch.Events[2]
	if !post.Author.Self || post.URL != "https://bsky.app/profile/acme.bsky.social/post/p1" {
		t.Fatalf("the post: %+v", post)
	}
	if comment.Parent != launch.URI || comment.Title != "We launched v2 today!" || comment.Author.Name != "Alice" || comment.Author.Self {
		t.Fatalf("the comment: %+v", comment)
	}
	if mention.Author.Handle != "bob.bsky.social" || mention.Text != "@acme.bsky.social is great" {
		t.Fatalf("the mention: %+v", mention)
	}

	// Nothing new: nothing again; the wait is kept.
	started := time.Now()
	a.poll = 20 * time.Millisecond
	again, err := a.Next(ctx, bridgeapi.NextRequest{Cursor: batch.Cursor, Wait: 100 * time.Millisecond})
	if err != nil || len(again.Events) != 0 || time.Since(started) < 100*time.Millisecond {
		t.Fatalf("read again: %+v %v after %s", again, err, time.Since(started))
	}

	// A new reply and a direct message come while it waits; the token
	// expires on the way.
	go func() {
		time.Sleep(50 * time.Millisecond)
		p.lock.Lock()
		defer p.lock.Unlock()
		p.expired = true
		p.notify(p.addPost("at://did:plc:alice/app.bsky.feed.post/r2", "did:plc:alice", "alice.bsky.social", "Found it, thanks", "2026-11-03T09:10:00.000Z", ref), "reply", "Alice")
		p.chatLog = append(p.chatLog, map[string]any{"$type": "chat.bsky.convo.defs#logCreateMessage", "rev": "002", "convoId": "c1",
			"message": map[string]any{"id": "m2", "text": "my invoice is wrong", "sentAt": "2026-11-03T09:11:00Z", "sender": map[string]string{"did": "did:plc:carol"}}})
	}()
	// One read asks for the posts, the notifications and the chat log one
	// after another, so the change may land between them: one of the two
	// then comes in the next batch, in either order. Read until both are in,
	// as a client does.
	live, err := a.Next(ctx, bridgeapi.NextRequest{Cursor: again.Cursor, Wait: 5 * time.Second})
	for err == nil && len(live.Events) == 1 {
		var more bridgeapi.Batch
		more, err = a.Next(ctx, bridgeapi.NextRequest{Cursor: live.Cursor, Wait: 5 * time.Second})
		live.Events, live.Cursor = append(live.Events, more.Events...), more.Cursor
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(live.Events) == 2 && strings.HasPrefix(kinds(live.Events[:1]), "dm:") {
		live.Events[0], live.Events[1] = live.Events[1], live.Events[0]
	}
	if got := kinds(live.Events); got != "comment:r2 dm:dm:m2" {
		t.Fatalf("read live: %s", got)
	}
	if dm := live.Events[1]; dm.Parent != "convo:c1" || dm.Title != "DM · @carol.bsky.social" || dm.Author.Handle != "carol.bsky.social" {
		t.Fatalf("the direct message: %+v", dm)
	}
	if p.refreshes != 1 {
		t.Fatalf("the session refreshed %d times", p.refreshes)
	}

	// A reply to the post: in its thread, the mention and the link marked.
	text := "Thanks @alice.bsky.social, see https://example.com/v2. @nobody.example stays text"
	published, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t1", Parent: launch.URI, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if published.ID != "at://"+me+"/app.bsky.feed.post/new1" || published.URL != "https://bsky.app/profile/acme.bsky.social/post/new1" {
		t.Fatalf("published: %+v", published)
	}
	record := p.created[0]["record"].(map[string]any)
	reply := record["reply"].(map[string]any)
	if reply["root"].(map[string]any)["uri"] != launch.URI || reply["parent"].(map[string]any)["cid"] != launch.CID {
		t.Fatalf("the reply's refs: %+v", reply)
	}
	facets, _ := json.Marshal(record["facets"])
	for _, want := range []string{
		`{"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://example.com/v2"}],"index":{"byteEnd":53,"byteStart":31}}`,
		`{"features":[{"$type":"app.bsky.richtext.facet#mention","did":"did:plc:alice"}],"index":{"byteEnd":25,"byteStart":7}}`,
	} {
		if !strings.Contains(string(facets), want) {
			t.Fatalf("the facets %s lack %s", facets, want)
		}
	}
	if strings.Contains(string(facets), "nobody") || strings.Count(string(facets), "features") != 2 {
		t.Fatalf("the facets: %s", facets)
	}

	// A reply to a reply's thread keeps the thread's root.
	if _, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t2", Parent: "at://did:plc:alice/app.bsky.feed.post/r2", Text: "👍"}); err != nil {
		t.Fatal(err)
	}
	if root := p.created[1]["record"].(map[string]any)["reply"].(map[string]any)["root"].(map[string]any)["uri"]; root != launch.URI {
		t.Fatalf("the root of a reply to a reply: %v", root)
	}

	// A post, its tag marked; a direct message.
	if _, err := a.Publish(ctx, bridgeapi.Post{Txn: "t3", Text: "Shipping #launch día"}); err != nil {
		t.Fatal(err)
	}
	if facets, _ := json.Marshal(p.created[2]["record"].(map[string]any)["facets"]); !strings.Contains(string(facets), `"tag":"launch"`) {
		t.Fatalf("the post's facets: %s", facets)
	}
	sent, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t4", Parent: "convo:c1", Text: "Sorry, fixing it now"})
	if err != nil || sent.ID != "dm:m-sent" || p.sent[0]["convoId"] != "c1" {
		t.Fatalf("the direct message sent: %+v %v %+v", sent, err, p.sent)
	}
}

// Through the server: the bridge host runs the connector, compiled in,
// against the fake PDS; the post is a topic, the reply on Bluesky its
// message, a public answer here a reply in the post's thread there.
func TestThroughTheServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p, server := newPDS(t)
	launch := p.addPost("at://"+me+"/app.bsky.feed.post/p1", me, "acme.bsky.social", "We launched v2 today!", "2026-11-03T09:00:00.000Z", nil)
	ref := &replyRef{Root: strongRef{launch.URI, launch.CID}, Parent: strongRef{launch.URI, launch.CID}}
	p.notify(p.addPost("at://did:plc:alice/app.bsky.feed.post/r1", "did:plc:alice", "alice.bsky.social", "Does it import v1?", "2026-11-03T09:05:00.000Z", ref), "reply", "Alice")

	var host *bridges.Host
	c, err := core.Open(filepath.Join(t.TempDir(), "server.db"), core.Options{Outbound: func() { host.Wake() }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, token, _ := c.Init(ctx, "Acme", core.NewUser{Handle: "ana", Name: "Ana"}, "")
	ana, _ := c.Authenticate(ctx, token)
	channel, _ := c.CreateChannel(ctx, ana, chatapi.NewChannel{Name: "bluesky"})
	if _, err := c.AddBridge(ctx, ana, core.NewBridge{ChannelID: channel.ID, Connector: Name, Settings: map[string]string{"service": server.URL, "poll": "1"},
		Credentials: map[string]string{"identifier": "acme.bsky.social", "password": "app-pass"}}); err != nil {
		t.Fatal(err)
	}
	plugins := pluginhost.NewPlugins(spec.PluginsConfig{Plugins: []spec.Plugin{{Name: Name, InProcess: Definition()}}})
	if err := plugins.Start(ctx, protocol.Info{Name: "server", Version: "test"}, nil); err != nil {
		t.Fatal(err)
	}
	defer plugins.Stop(context.Background())
	host = bridges.New(c, bridges.PluginOpener{Named: func(name string) protocol.Opener { return plugins.Named(name) }}, t.Logf)
	host.Poll, host.Wait = 100*time.Millisecond, 200*time.Millisecond
	done := make(chan struct{})
	go func() { host.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	topics := func() []chatapi.Topic {
		topics, _ := c.Topics(ctx, ana, chatapi.TopicQuery{ChannelID: channel.ID})
		return topics
	}
	history := func(topic string) []chatapi.Message {
		page, _ := c.History(ctx, ana, chatapi.HistoryQuery{ChannelID: channel.ID, TopicID: topic})
		return page.Messages
	}
	waitFor(t, "the post and its reply", func() bool { return len(topics()) == 1 && len(history(topics()[0].ID)) == 2 })
	post := topics()[0]
	if messages := history(post.ID); post.Title != "We launched v2 today!" || messages[1].Text != "Does it import v1?" ||
		messages[0].ExternalURL != "https://bsky.app/profile/acme.bsky.social/post/p1" {
		t.Fatalf("the topic %+v: %+v", post, messages)
	}

	yes := true
	if _, err := c.Send(ctx, ana, chatapi.Outgoing{ChannelID: channel.ID, TopicID: post.ID, Text: "It does.", ClientMsgID: "1", Public: &yes}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reply on Bluesky", func() bool {
		p.lock.Lock()
		defer p.lock.Unlock()
		return len(p.created) == 1
	})
	p.lock.Lock()
	record := p.created[0]["record"].(map[string]any)
	p.lock.Unlock()
	if record["text"] != "It does." || record["reply"].(map[string]any)["root"].(map[string]any)["uri"] != launch.URI {
		t.Fatalf("the record: %+v", record)
	}
	waitFor(t, "the reply's link here", func() bool {
		messages := history(post.ID)
		return len(messages) == 3 && messages[2].ExternalURL == "https://bsky.app/profile/acme.bsky.social/post/new1"
	})
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
