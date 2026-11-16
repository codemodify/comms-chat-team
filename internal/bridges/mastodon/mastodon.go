// Package mastodon is the bridge connector to a Mastodon account (or any
// server speaking Mastodon's API: GoToSocial, Akkoma, Pleroma): a bridged
// channel follows one account. Its posts are topics (those made elsewhere
// too), the replies in their threads the topics' messages, a post
// mentioning it a topic of its own, and each private thread (a "direct"
// post and its replies) a topic. A public message here is a post there,
// a reply in the topic's thread, or a direct reply.
//
// It polls (docs/bridges.md, section 7) the account's mentions and its own
// posts, each from where the cursor says.
//
// Settings: "instance", the server's address (https://mastodon.social by
// default); "poll", the seconds between polls (20). Credentials:
// "token", an access token with the read and write scopes (Preferences ›
// Development › New application); or those Authorize gets through OAuth
// (comms-chat-team-server bridge authorize): the token, the app's client
// ("clientId", "clientSecret") and the token as auth-oauth2 keeps it
// ("oauth"), renewed when it has a refresh token.
package mastodon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	plugin "goframework.io/app-plugin"
	httpclient "goframework.io/networking-http-client"
)

// Name is the connector's name: the plugin's.
const Name = "bridge-mastodon"

// Definition is the connector as a plugin: served by its program
// (cmd/bridge-mastodon), or compiled into the server's tests.
func Definition() *plugin.Definition {
	return plugin.Define(plugin.Info{Name: Name, Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](open, bridgeapi.Version),
		plugin.Implement[bridgeapi.Connector](bridgeapi.FormOf(Form), bridgeapi.Version))
}

// Form is the form an admin fills in for an account (bridgeapi.Connector).
var Form = bridgeapi.Form{Platform: "Mastodon", OAuth: true,
	Help: "Any Mastodon server, or one speaking its API (GoToSocial, Akkoma, Pleroma). Authorize the account in a browser, or give an access token.",
	Fields: []bridgeapi.Field{
		{Key: "instance", Label: "Instance", Kind: "url", Required: true, Default: "https://mastodon.social", Help: "The server's address, https"},
		{Key: "token", Label: "Access token", Kind: "secret", Credential: true,
			Help: "Preferences › Development › New application, with the read and write scopes; or Authorize in a browser instead"},
		{Key: "poll", Label: "Poll every (seconds)", Kind: "number", Default: "20", Advanced: true},
	}}

func open(_ context.Context, params bridgeapi.Open) (bridgeapi.Account, error) {
	a := &account{
		instance: strings.TrimSuffix(firstOf(params.Settings["instance"], "https://mastodon.social"), "/"),
		poll:     20 * time.Second,
		http:     httpclient.Client(httpclient.AttemptTimeout(20*time.Second), httpclient.Timeout(time.Minute)),
	}
	if params.Credentials["token"] == "" && params.Credentials["oauth"] == "" {
		return nil, errors.New("bridge-mastodon: the account's credentials need an access token (token), or an authorization (bridge authorize)")
	}
	var err error
	if a.tokens, err = newTokens(a.instance, params.Credentials, a.http); err != nil {
		return nil, err
	}
	if seconds, err := strconv.Atoi(params.Settings["poll"]); err == nil && seconds > 0 {
		a.poll = time.Duration(seconds) * time.Second
	}
	return a, nil
}

// account is one Mastodon account.
type account struct {
	instance string
	tokens   tokens
	poll     time.Duration
	http     *http.Client

	lock     sync.Mutex
	me       *person
	maxChars int
}

type person struct {
	ID          string `json:"id"`
	Acct        string `json:"acct"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type status struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Content     string `json:"content"`
	CreatedAt   string `json:"created_at"`
	Visibility  string `json:"visibility"`
	InReplyToID string `json:"in_reply_to_id"`
	Account     person `json:"account"`
	Mentions    []struct {
		ID   string `json:"id"`
		Acct string `json:"acct"`
	} `json:"mentions"`
	Reblog *status `json:"reblog"`
}

// apiError is the server's refusal.
type apiError struct {
	Status  int
	Message string `json:"error"`
}

func (thisRef *apiError) Error() string {
	return fmt.Sprintf("mastodon: %d: %s", thisRef.Status, thisRef.Message)
}

// call calls the API: GET with query, or POST with body (JSON), the
// Idempotency-Key given so the server makes a post once.
func (thisRef *account) call(ctx context.Context, path string, query url.Values, body any, idempotency string, out any) error {
	address := thisRef.instance + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	method, content := http.MethodGet, []byte(nil)
	if body != nil {
		method = http.MethodPost
		var err error
		if content, err = json.Marshal(body); err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(content))
	if err != nil {
		return err
	}
	token, err := thisRef.tokens.token(ctx)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if idempotency != "" {
		request.Header.Set("Idempotency-Key", idempotency)
	}
	data, _, err := httpclient.Do(thisRef.http, request, 8<<20)
	var refused *httpclient.StatusError
	if errors.As(err, &refused) {
		if refused.Response.StatusCode == http.StatusUnauthorized {
			thisRef.tokens.refused(token)
		}
		answer := &apiError{Status: refused.Response.StatusCode}
		var document bytes.Buffer
		document.ReadFrom(refused.Response.Body)
		if json.Unmarshal(document.Bytes(), answer) != nil || answer.Message == "" {
			answer.Message = strings.TrimSpace(document.String())
		}
		return answer
	}
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// self is the account, read once.
func (thisRef *account) self(ctx context.Context) (person, error) {
	thisRef.lock.Lock()
	known := thisRef.me
	thisRef.lock.Unlock()
	if known != nil {
		return *known, nil
	}
	var me person
	if err := thisRef.call(ctx, "/api/v1/accounts/verify_credentials", nil, nil, "", &me); err != nil {
		return me, fmt.Errorf("bridge-mastodon: signing in at %s: %w", thisRef.instance, err)
	}
	thisRef.lock.Lock()
	thisRef.me = &me
	thisRef.lock.Unlock()
	return me, nil
}

func (thisRef *account) Describe(ctx context.Context) (bridgeapi.Capabilities, error) {
	thisRef.lock.Lock()
	most := thisRef.maxChars
	thisRef.lock.Unlock()
	if most == 0 {
		var instance struct {
			Configuration struct {
				Statuses struct {
					MaxCharacters int `json:"max_characters"`
				} `json:"statuses"`
			} `json:"configuration"`
		}
		most = 500
		if err := thisRef.call(ctx, "/api/v2/instance", nil, nil, "", &instance); err == nil && instance.Configuration.Statuses.MaxCharacters > 0 {
			most = instance.Configuration.Statuses.MaxCharacters
		}
		thisRef.lock.Lock()
		thisRef.maxChars = most
		thisRef.lock.Unlock()
	}
	return bridgeapi.Capabilities{Platform: "mastodon", MaxText: most, DMs: true}, nil
}

// --- reading

// cursor is where reading stopped: the newest notification and own post
// read.
type cursor struct {
	Notifications string `json:"n,omitempty"`
	Posts         string `json:"p,omitempty"`
}

func parseCursor(text string) cursor {
	var c cursor
	json.Unmarshal([]byte(text), &c)
	return c
}

func (thisRef cursor) String() string {
	data, _ := json.Marshal(thisRef)
	return string(data)
}

// Next polls until something happened or the request's wait is over.
func (thisRef *account) Next(ctx context.Context, request bridgeapi.NextRequest) (bridgeapi.Batch, error) {
	at := parseCursor(request.Cursor)
	deadline := time.Now().Add(request.Wait)
	for {
		events, next, err := thisRef.read(ctx, at)
		if err != nil {
			return bridgeapi.Batch{}, err
		}
		at = next
		if len(events) > 0 || !time.Now().Before(deadline) {
			return bridgeapi.Batch{Events: events, Cursor: at.String()}, nil
		}
		select {
		case <-time.After(min(thisRef.poll, time.Until(deadline))):
		case <-ctx.Done():
			return bridgeapi.Batch{Cursor: at.String()}, nil
		}
	}
}

// read reads what happened after the cursor, the oldest first: the
// account's own posts, then its mentions. The first time (an empty
// cursor), the latest page of each.
func (thisRef *account) read(ctx context.Context, at cursor) ([]bridgeapi.Inbound, cursor, error) {
	me, err := thisRef.self(ctx)
	if err != nil {
		return nil, at, err
	}
	var events []bridgeapi.Inbound

	var posts []status
	if at.Posts, err = thisRef.pages(ctx, "/api/v1/accounts/"+me.ID+"/statuses",
		url.Values{"exclude_replies": {"true"}, "exclude_reblogs": {"true"}}, at.Posts, func(page json.RawMessage) (string, int, error) {
			var read []status
			if err := json.Unmarshal(page, &read); err != nil {
				return "", 0, err
			}
			posts = append(posts, read...)
			return newestID(read, func(s status) string { return s.ID }), len(read), nil
		}); err != nil {
		return nil, at, err
	}
	sortOldestFirst(posts, func(s status) string { return s.ID })
	for _, post := range posts {
		if post.Visibility == "direct" {
			continue // a private thread begun by the account: read as its replies come
		}
		events = append(events, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: post.ID, Author: author(post.Account, me),
			Text: text(post.Content), At: when(post.CreatedAt), URL: post.URL})
	}

	type notification struct {
		ID     string  `json:"id"`
		Type   string  `json:"type"`
		Status *status `json:"status"`
	}
	var mentions []notification
	if at.Notifications, err = thisRef.pages(ctx, "/api/v1/notifications", url.Values{"types[]": {"mention"}}, at.Notifications,
		func(page json.RawMessage) (string, int, error) {
			var read []notification
			if err := json.Unmarshal(page, &read); err != nil {
				return "", 0, err
			}
			mentions = append(mentions, read...)
			return newestID(read, func(n notification) string { return n.ID }), len(read), nil
		}); err != nil {
		return nil, at, err
	}
	sortOldestFirst(mentions, func(n notification) string { return n.ID })
	for _, n := range mentions {
		if n.Type != "mention" || n.Status == nil {
			continue
		}
		s := *n.Status
		event := bridgeapi.Inbound{ID: s.ID, Author: author(s.Account, me), Text: text(s.Content), At: when(s.CreatedAt), URL: s.URL}
		switch {
		case s.Visibility == "direct":
			root, rootStatus, err := thisRef.root(ctx, s)
			if err != nil {
				return nil, at, err
			}
			who := s.Account.Acct
			if rootStatus.Account.ID == me.ID && len(rootStatus.Mentions) > 0 {
				who = rootStatus.Mentions[0].Acct
			}
			event.Kind, event.Parent, event.Title = bridgeapi.KindDM, "dm:"+root, "DM · @"+who
		case s.InReplyToID != "":
			root, rootStatus, err := thisRef.root(ctx, s)
			if err != nil {
				return nil, at, err
			}
			event.Kind, event.Parent, event.Title = bridgeapi.KindComment, root, excerpt(text(rootStatus.Content), 60)
		default:
			event.Kind = bridgeapi.KindMention
		}
		events = append(events, event)
	}
	return events, at, nil
}

// pages reads a list after the ID given, page by page, the oldest pages
// first (min_id); with none, the latest page only. It returns the newest
// ID read.
func (thisRef *account) pages(ctx context.Context, path string, query url.Values, after string, read func(json.RawMessage) (string, int, error)) (string, error) {
	newest := after
	for page := 0; page < 10; page++ {
		q := url.Values{"limit": {"40"}}
		for key, values := range query {
			q[key] = values
		}
		if newest != "" {
			q.Set("min_id", newest)
		} else {
			q.Set("limit", "20")
		}
		var raw json.RawMessage
		if err := thisRef.call(ctx, path, q, nil, "", &raw); err != nil {
			return after, err
		}
		id, count, err := read(raw)
		if err != nil {
			return after, err
		}
		if count == 0 {
			break
		}
		if idAfter(id, newest) {
			newest = id
		}
		if after == "" {
			break // the first time: one page
		}
	}
	return newest, nil
}

// root finds a status's thread's first status.
func (thisRef *account) root(ctx context.Context, s status) (string, status, error) {
	if s.InReplyToID == "" {
		return s.ID, s, nil
	}
	var thread struct {
		Ancestors []status `json:"ancestors"`
	}
	if err := thisRef.call(ctx, "/api/v1/statuses/"+s.ID+"/context", nil, nil, "", &thread); err != nil {
		return "", status{}, err
	}
	if len(thread.Ancestors) == 0 {
		return s.ID, s, nil // its parent is gone, or hidden
	}
	return thread.Ancestors[0].ID, thread.Ancestors[0], nil
}

func author(p person, me person) bridgeapi.Author {
	return bridgeapi.Author{ID: p.ID, Handle: p.Acct, Name: p.DisplayName, Self: p.ID == me.ID}
}

// --- writing

// Publish posts on the account, in public.
func (thisRef *account) Publish(ctx context.Context, post bridgeapi.Post) (bridgeapi.Published, error) {
	var made status
	if err := thisRef.call(ctx, "/api/v1/statuses", nil, map[string]any{"status": post.Text, "visibility": "public"}, post.Txn, &made); err != nil {
		return bridgeapi.Published{}, err
	}
	return bridgeapi.Published{ID: made.ID, URL: made.URL}, nil
}

// Reply answers in the topic's thread: to its latest status of the
// conversation's people for a private thread ("dm:" and its first
// status), privately; else to the post, in public. The people answered
// are mentioned first, as Mastodon's apps do (a private post reaches only
// those it mentions).
func (thisRef *account) Reply(ctx context.Context, reply bridgeapi.Reply) (bridgeapi.Published, error) {
	me, err := thisRef.self(ctx)
	if err != nil {
		return bridgeapi.Published{}, err
	}
	parentID, private := strings.CutPrefix(reply.Parent, "dm:")
	var parent status
	if err := thisRef.call(ctx, "/api/v1/statuses/"+parentID, nil, nil, "", &parent); err != nil {
		return bridgeapi.Published{}, err
	}
	visibility := "public"
	if private {
		visibility = "direct"
	} else if parent.Visibility == "unlisted" || parent.Visibility == "private" {
		visibility = parent.Visibility
	}
	var people []string
	if parent.Account.ID != me.ID {
		people = append(people, parent.Account.Acct)
	}
	for _, m := range parent.Mentions {
		if m.ID != me.ID {
			people = append(people, m.Acct)
		}
	}
	body := reply.Text
	for i := len(people) - 1; i >= 0; i-- {
		if !strings.Contains(body, "@"+people[i]) {
			body = "@" + people[i] + " " + body
		}
	}
	var made status
	if err := thisRef.call(ctx, "/api/v1/statuses", nil, map[string]any{"status": body, "visibility": visibility, "in_reply_to_id": parentID}, reply.Txn, &made); err != nil {
		return bridgeapi.Published{}, err
	}
	return bridgeapi.Published{ID: made.ID, URL: made.URL}, nil
}

// --- helpers

var (
	breaks    = regexp.MustCompile(`(?i)<br\s*/?>`)
	paragraph = regexp.MustCompile(`(?i)</p>\s*<p[^>]*>`)
	tags      = regexp.MustCompile(`<[^>]*>`)
)

// text is a post's HTML as text: its paragraphs and lines kept, its links
// and mentions as their text.
func text(content string) string {
	content = paragraph.ReplaceAllString(content, "\n\n")
	content = breaks.ReplaceAllString(content, "\n")
	content = tags.ReplaceAllString(content, "")
	return strings.TrimSpace(html.UnescapeString(content))
}

// idAfter compares Mastodon's IDs: numbers in strings.
func idAfter(a, b string) bool {
	if len(a) != len(b) {
		return len(a) > len(b)
	}
	return a > b
}

func newestID[T any](values []T, id func(T) string) string {
	newest := ""
	for _, v := range values {
		if idAfter(id(v), newest) {
			newest = id(v)
		}
	}
	return newest
}

func sortOldestFirst[T any](values []T, id func(T) string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && idAfter(id(values[j-1]), id(values[j])); j-- {
			values[j-1], values[j] = values[j], values[j-1]
		}
	}
}

func when(value string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	return time.Now()
}

func excerpt(text string, most int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:most-1])) + "…"
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
