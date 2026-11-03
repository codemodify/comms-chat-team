package mastodon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
)

// server is a fake Mastodon server: the API calls the connector makes,
// over what the test puts in it.
type server struct {
	lock          sync.Mutex
	statuses      map[string]status
	notifications []map[string]any
	posted        []map[string]any
	keys          map[string]string // Idempotency-Keys: the status each made
	next          int
}

var acme = person{ID: "1", Acct: "acme", Username: "acme", DisplayName: "Acme"}

func newServer(t *testing.T) (*server, *httptest.Server) {
	s := &server{statuses: map[string]status{}, keys: map[string]string{}, next: 900}
	h := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(h.Close)
	return s, h
}

func (thisRef *server) add(id string, by person, content, visibility, inReplyTo string, mentions ...person) status {
	s := status{ID: id, URL: "https://social.example/@" + by.Acct + "/" + id, Content: content, CreatedAt: "2026-11-03T09:00:00.000Z",
		Visibility: visibility, InReplyToID: inReplyTo, Account: by}
	for _, m := range mentions {
		s.Mentions = append(s.Mentions, struct {
			ID   string `json:"id"`
			Acct string `json:"acct"`
		}{m.ID, m.Acct})
	}
	thisRef.statuses[id] = s
	return s
}

func (thisRef *server) mention(id string, s status) {
	thisRef.notifications = append(thisRef.notifications, map[string]any{"id": id, "type": "mention", "status": s})
}

// newestFirst answers a list as Mastodon does: after min_id when given
// (else the latest), at most limit, the newest first.
func newestFirst[T any](values []T, id func(T) string, query map[string][]string) []T {
	var out []T
	for _, v := range values {
		if minID := first(query["min_id"]); minID == "" || idAfter(id(v), minID) {
			out = append(out, v)
		}
	}
	sortOldestFirst(out, id)
	limit := 20
	fmt.Sscan(first(query["limit"]), &limit)
	if first(query["min_id"]) != "" && len(out) > limit {
		out = out[:limit] // the oldest after min_id
	} else if len(out) > limit {
		out = out[len(out)-limit:]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (thisRef *server) serve(w http.ResponseWriter, r *http.Request) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if r.Header.Get("Authorization") != "Bearer secret" {
		w.WriteHeader(401)
		json.NewEncoder(w).Encode(map[string]string{"error": "The access token is invalid"})
		return
	}
	answer := func(v any) { json.NewEncoder(w).Encode(v) }
	query := r.URL.Query()
	switch path := r.URL.Path; {
	case path == "/api/v1/accounts/verify_credentials":
		answer(acme)
	case path == "/api/v2/instance":
		answer(map[string]any{"configuration": map[string]any{"statuses": map[string]any{"max_characters": 1000}}})
	case path == "/api/v1/accounts/1/statuses":
		if query.Get("exclude_replies") != "true" {
			w.WriteHeader(400)
			return
		}
		var own []status
		for _, s := range thisRef.statuses {
			if s.Account.ID == acme.ID && s.InReplyToID == "" {
				own = append(own, s)
			}
		}
		answer(newestFirst(own, func(s status) string { return s.ID }, query))
	case path == "/api/v1/notifications":
		answer(newestFirst(thisRef.notifications, func(n map[string]any) string { return n["id"].(string) }, query))
	case strings.HasSuffix(path, "/context"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/statuses/"), "/context")
		var ancestors []status
		for s := thisRef.statuses[id]; s.InReplyToID != ""; {
			s = thisRef.statuses[s.InReplyToID]
			ancestors = append([]status{s}, ancestors...)
		}
		answer(map[string]any{"ancestors": ancestors})
	case path == "/api/v1/statuses" && r.Method == http.MethodPost:
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		key := r.Header.Get("Idempotency-Key")
		if id, ok := thisRef.keys[key]; ok && key != "" {
			answer(thisRef.statuses[id])
			return
		}
		thisRef.posted = append(thisRef.posted, body)
		thisRef.next++
		id := fmt.Sprint(thisRef.next)
		reply, _ := body["in_reply_to_id"].(string)
		made := thisRef.add(id, acme, "<p>"+body["status"].(string)+"</p>", body["visibility"].(string), reply)
		thisRef.keys[key] = id
		answer(made)
	case strings.HasPrefix(path, "/api/v1/statuses/"):
		s, ok := thisRef.statuses[strings.TrimPrefix(path, "/api/v1/statuses/")]
		if !ok {
			w.WriteHeader(404)
			answer(map[string]string{"error": "Record not found"})
			return
		}
		answer(s)
	default:
		w.WriteHeader(404)
	}
}

func TestMastodon(t *testing.T) {
	ctx := context.Background()
	s, h := newServer(t)
	alice := person{ID: "2", Acct: "alice@other.example", DisplayName: "Alice"}
	carol := person{ID: "3", Acct: "carol"}
	launch := s.add("100", acme, "<p>We launched v2 today! <a href=\"https://acme.example\">acme.example</a></p><p>Second paragraph</p>", "public", "")
	s.mention("500", s.add("101", alice, `<p><span class="h-card"><a href="https://social.example/@acme">@<span>acme</span></a></span> Congrats &amp; well done</p>`, "public", "100", acme))
	s.mention("501", s.add("102", carol, "<p>@acme is great</p>", "public", "", acme))
	s.mention("502", s.add("103", carol, "<p>@acme my invoice is wrong</p>", "direct", "", acme))

	if _, err := open(ctx, bridgeapi.Open{Settings: map[string]string{"instance": h.URL}}); err == nil {
		t.Fatal("opened without a token")
	}
	opened, _ := open(ctx, bridgeapi.Open{Settings: map[string]string{"instance": h.URL}, Credentials: map[string]string{"token": "secret"}})
	a := opened.(*account)
	if caps, _ := a.Describe(ctx); caps.Platform != "mastodon" || caps.MaxText != 1000 || !caps.DMs {
		t.Fatalf("capabilities: %+v", caps)
	}

	batch, err := a.Next(ctx, bridgeapi.NextRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range batch.Events {
		got = append(got, string(e.Kind)+":"+e.ID)
	}
	if strings.Join(got, " ") != "post:100 comment:101 mention:102 dm:103" {
		t.Fatalf("the first read: %v", got)
	}
	post, comment, dm := batch.Events[0], batch.Events[1], batch.Events[3]
	if !post.Author.Self || post.Text != "We launched v2 today! acme.example\n\nSecond paragraph" || post.URL != launch.URL {
		t.Fatalf("the post: %+v", post)
	}
	if comment.Parent != "100" || comment.Text != "@acme Congrats & well done" || comment.Author.Handle != "alice@other.example" ||
		comment.Title != "We launched v2 today! acme.example Second paragraph" {
		t.Fatalf("the comment: %+v", comment)
	}
	if dm.Parent != "dm:103" || dm.Title != "DM · @carol" {
		t.Fatalf("the direct message: %+v", dm)
	}

	// Nothing new; then more than a page of mentions, read in order.
	a.poll = 10 * time.Millisecond
	if again, err := a.Next(ctx, bridgeapi.NextRequest{Cursor: batch.Cursor, Wait: 50 * time.Millisecond}); err != nil || len(again.Events) != 0 {
		t.Fatalf("read again: %+v %v", again, err)
	}
	s.lock.Lock()
	for i := range 45 {
		s.mention(fmt.Sprint(600+i), s.add(fmt.Sprint(200+i), alice, fmt.Sprintf("<p>reply %d</p>", i), "public", "101", acme))
	}
	s.lock.Unlock()
	more, err := a.Next(ctx, bridgeapi.NextRequest{Cursor: batch.Cursor})
	if err != nil || len(more.Events) != 45 || more.Events[0].Text != "reply 0" || more.Events[44].Text != "reply 44" || more.Events[44].Parent != "100" {
		t.Fatalf("45 replies: %d %v", len(more.Events), err)
	}

	// A reply to the post mentions who it answers; a direct reply stays
	// direct; a send again with its Txn makes nothing new.
	published, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t1", Parent: "101", Text: "Thanks!"})
	if err != nil || s.posted[0]["status"] != "@alice@other.example Thanks!" || s.posted[0]["visibility"] != "public" || s.posted[0]["in_reply_to_id"] != "101" {
		t.Fatalf("the reply: %+v %v %+v", published, err, s.posted)
	}
	if _, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t2", Parent: "dm:103", Text: "Fixing it now"}); err != nil {
		t.Fatal(err)
	}
	if s.posted[1]["status"] != "@carol Fixing it now" || s.posted[1]["visibility"] != "direct" {
		t.Fatalf("the direct reply: %+v", s.posted[1])
	}
	again, err := a.Reply(ctx, bridgeapi.Reply{Txn: "t2", Parent: "dm:103", Text: "Fixing it now"})
	if err != nil || len(s.posted) != 2 || again.ID != "902" {
		t.Fatalf("sent again: %+v %v (%d posted)", again, err, len(s.posted))
	}
	made, err := a.Publish(ctx, bridgeapi.Post{Txn: "t3", Text: "v2.1 is out"})
	if err != nil || made.ID != "903" || s.posted[2]["visibility"] != "public" {
		t.Fatalf("the post: %+v %v", made, err)
	}

	bad, _ := open(ctx, bridgeapi.Open{Settings: map[string]string{"instance": h.URL}, Credentials: map[string]string{"token": "wrong"}})
	if _, err := bad.Next(ctx, bridgeapi.NextRequest{}); err == nil || !strings.Contains(err.Error(), "access token is invalid") {
		t.Fatalf("a wrong token: %v", err)
	}
}
