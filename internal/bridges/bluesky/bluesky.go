// Package bluesky is the bridge connector to Bluesky (the AT Protocol): a
// bridged channel follows one account. Its posts are topics (those made in
// Bluesky's apps too), the replies in their threads the topics' messages,
// a post elsewhere mentioning or quoting it a topic of its own, and each
// direct conversation a topic. A public message here is a post there, or a
// reply to the topic's post, or a direct message in the conversation.
//
// It polls (docs/bridges.md, section 7): the account's notifications, its
// own posts, and its conversations' log, each from where the cursor says.
//
// Settings: "service", the account's PDS (https://bsky.social by
// default); "dms", "off" to leave direct messages out; "poll", the seconds
// between polls (20). Credentials: "identifier" (the handle or the email)
// and "password", an app password (one allowed direct messages, for them).
package bluesky

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
const Name = "bridge-bluesky"

// Definition is the connector as a plugin: served by its program
// (cmd/bridge-bluesky), or compiled into the server's tests.
func Definition() *plugin.Definition {
	return plugin.Define(plugin.Info{Name: Name, Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](open, bridgeapi.Version),
		plugin.Implement[bridgeapi.Connector](bridgeapi.FormOf(Form), bridgeapi.Version))
}

// Form is the form an admin fills in for an account (bridgeapi.Connector).
var Form = bridgeapi.Form{Platform: "Bluesky",
	Help: "An account on Bluesky, or any server of the AT Protocol, with an app password (OAuth is not built: app passwords work on any server).",
	Fields: []bridgeapi.Field{
		{Key: "identifier", Label: "Handle or e-mail", Kind: "text", Required: true, Credential: true, Help: "acme.bsky.social"},
		{Key: "password", Label: "App password", Kind: "secret", Required: true, Credential: true,
			Help: "Settings › Privacy and security › App passwords; allow direct messages for them"},
		{Key: "dms", Label: "Direct messages", Kind: "choice", Choices: []string{"on", "off"}, Default: "on"},
		{Key: "service", Label: "Server (PDS)", Kind: "url", Default: "https://bsky.social", Advanced: true},
		{Key: "poll", Label: "Poll every (seconds)", Kind: "number", Default: "20", Advanced: true},
	}}

// chatProxy is the service Bluesky's direct messages are on, reached
// through the account's PDS.
const chatProxy = "did:web:api.bsky.chat#bsky_chat"

func open(_ context.Context, params bridgeapi.Open) (bridgeapi.Account, error) {
	a := &account{
		service:    strings.TrimSuffix(firstOf(params.Settings["service"], "https://bsky.social"), "/"),
		identifier: params.Credentials["identifier"],
		password:   params.Credentials["password"],
		dms:        params.Settings["dms"] != "off",
		poll:       20 * time.Second,
		http:       httpclient.Client(httpclient.AttemptTimeout(20*time.Second), httpclient.Timeout(time.Minute)),
		handles:    map[string]string{},
		convos:     map[string]string{},
	}
	if a.identifier == "" || a.password == "" {
		return nil, errors.New("bridge-bluesky: the account's credentials need an identifier and an app password")
	}
	if seconds, err := strconv.Atoi(params.Settings["poll"]); err == nil && seconds > 0 {
		a.poll = time.Duration(seconds) * time.Second
	}
	return a, nil
}

// account is one Bluesky account, signed in.
type account struct {
	service, identifier, password string
	dms                           bool
	poll                          time.Duration
	http                          *http.Client

	lock             sync.Mutex
	did, handle      string
	access, refresh  string
	handles          map[string]string // DIDs' handles, as read
	convos           map[string]string // conversations' titles, as read
	chatUnsupported  bool              // the app password may not read direct messages
	firstChatSkipped bool
}

func (thisRef *account) Describe(context.Context) (bridgeapi.Capabilities, error) {
	return bridgeapi.Capabilities{Platform: "bluesky", MaxText: 300, DMs: thisRef.dms}, nil
}

// --- XRPC

// xrpcError is an XRPC call's refusal: its error name and message.
type xrpcError struct {
	Status  int
	Name    string `json:"error"`
	Message string `json:"message"`
}

func (thisRef *xrpcError) Error() string {
	return fmt.Sprintf("bluesky: %s (%d): %s", thisRef.Name, thisRef.Status, thisRef.Message)
}

// call calls an XRPC method: a query (GET, with query) or a procedure
// (POST, with body); proxy names the service the PDS passes it to.
func (thisRef *account) call(ctx context.Context, nsid string, query url.Values, body any, proxy string, out any) error {
	err := thisRef.callOnce(ctx, nsid, query, body, proxy, out, false)
	var refused *xrpcError
	if errors.As(err, &refused) && (refused.Name == "ExpiredToken" || refused.Name == "InvalidToken") {
		if err := thisRef.signIn(ctx, true); err != nil {
			return err
		}
		return thisRef.callOnce(ctx, nsid, query, body, proxy, out, false)
	}
	return err
}

func (thisRef *account) callOnce(ctx context.Context, nsid string, query url.Values, body any, proxy string, out any, refreshing bool) error {
	if thisRef.token() == "" && nsid != "com.atproto.server.createSession" {
		if err := thisRef.signIn(ctx, false); err != nil {
			return err
		}
	}
	address := thisRef.service + "/xrpc/" + nsid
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
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	thisRef.lock.Lock()
	token := thisRef.access
	if refreshing {
		token = thisRef.refresh
	}
	thisRef.lock.Unlock()
	if token != "" && nsid != "com.atproto.server.createSession" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if proxy != "" {
		request.Header.Set("Atproto-Proxy", proxy)
	}
	data, _, err := httpclient.Do(thisRef.http, request, 8<<20)
	var status *httpclient.StatusError
	if errors.As(err, &status) {
		refused := &xrpcError{Status: status.Response.StatusCode}
		var document bytes.Buffer
		document.ReadFrom(status.Response.Body)
		if json.Unmarshal(document.Bytes(), refused) != nil || refused.Name == "" {
			refused.Name, refused.Message = http.StatusText(refused.Status), strings.TrimSpace(document.String())
		}
		return refused
	}
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (thisRef *account) token() string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.access
}

type session struct {
	DID     string `json:"did"`
	Handle  string `json:"handle"`
	Access  string `json:"accessJwt"`
	Refresh string `json:"refreshJwt"`
}

// signIn starts a session, or refreshes the one there is.
func (thisRef *account) signIn(ctx context.Context, refresh bool) error {
	var s session
	err := errors.New("no session")
	if refresh && thisRef.refreshToken() != "" {
		err = thisRef.callOnce(ctx, "com.atproto.server.refreshSession", nil, struct{}{}, "", &s, true)
	}
	if err != nil {
		if err := thisRef.callOnce(ctx, "com.atproto.server.createSession", nil,
			map[string]string{"identifier": thisRef.identifier, "password": thisRef.password}, "", &s, false); err != nil {
			return fmt.Errorf("bridge-bluesky: signing in as %s: %w", thisRef.identifier, err)
		}
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.did, thisRef.handle, thisRef.access, thisRef.refresh = s.DID, s.Handle, s.Access, s.Refresh
	thisRef.handles[s.DID] = s.Handle
	return nil
}

func (thisRef *account) refreshToken() string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.refresh
}

func (thisRef *account) me(ctx context.Context) (did, handle string, err error) {
	if thisRef.token() == "" {
		if err := thisRef.signIn(ctx, false); err != nil {
			return "", "", err
		}
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.did, thisRef.handle, nil
}

// --- the lexicon's records, as far as read

type strongRef struct {
	URI string `json:"uri"`
	CID string `json:"cid"`
}

type postRecord struct {
	Type      string    `json:"$type,omitempty"`
	Text      string    `json:"text"`
	CreatedAt string    `json:"createdAt"`
	Facets    []facet   `json:"facets,omitempty"`
	Reply     *replyRef `json:"reply,omitempty"`
}

type replyRef struct {
	Root   strongRef `json:"root"`
	Parent strongRef `json:"parent"`
}

type facet struct {
	Index    byteSlice        `json:"index"`
	Features []map[string]any `json:"features"`
}

type byteSlice struct {
	Start int `json:"byteStart"`
	End   int `json:"byteEnd"`
}

type profile struct {
	DID         string `json:"did"`
	Handle      string `json:"handle"`
	DisplayName string `json:"displayName,omitempty"`
}

type postView struct {
	URI       string     `json:"uri"`
	CID       string     `json:"cid"`
	Author    profile    `json:"author"`
	Record    postRecord `json:"record"`
	IndexedAt string     `json:"indexedAt"`
}

type notification struct {
	URI       string     `json:"uri"`
	CID       string     `json:"cid"`
	Author    profile    `json:"author"`
	Reason    string     `json:"reason"`
	Record    postRecord `json:"record"`
	IndexedAt string     `json:"indexedAt"`
}

// --- reading

// cursor is where reading stopped: the newest notification and own post
// read (their indexedAt), and the conversations' log's cursor.
type cursor struct {
	Notifications string `json:"n,omitempty"`
	Posts         string `json:"p,omitempty"`
	Chat          string `json:"c,omitempty"`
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

// read reads what happened after the cursor, the oldest first. The first
// time (an empty cursor) it reads the latest page of the notifications
// and of the posts, and none of the conversations' past.
func (thisRef *account) read(ctx context.Context, at cursor) ([]bridgeapi.Inbound, cursor, error) {
	did, _, err := thisRef.me(ctx)
	if err != nil {
		return nil, at, err
	}
	var events []bridgeapi.Inbound

	posts, newest, err := thisRef.ownPosts(ctx, did, at.Posts)
	if err != nil {
		return nil, at, err
	}
	events = append(events, posts...)
	at.Posts = newest

	notified, newest, err := thisRef.notifications(ctx, at.Notifications)
	if err != nil {
		return nil, at, err
	}
	events = append(events, notified...)
	at.Notifications = newest

	if thisRef.dms && !thisRef.chatUnsupported {
		messages, next, err := thisRef.chat(ctx, did, at.Chat)
		var refused *xrpcError
		if errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 {
			thisRef.chatUnsupported = true // an app password not allowed direct messages: left out
		} else if err != nil {
			return nil, at, err
		} else {
			events = append(events, messages...)
			at.Chat = next
		}
	}
	return events, at, nil
}

// later reports whether indexedAt a is after b ("" is before all).
func later(a, b string) bool {
	if b == "" {
		return true
	}
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return a > b
	}
	return ta.After(tb)
}

// ownPosts reads the account's posts (not its replies) after since.
func (thisRef *account) ownPosts(ctx context.Context, did, since string) ([]bridgeapi.Inbound, string, error) {
	var feed struct {
		Feed []struct {
			Post   postView        `json:"post"`
			Reason json.RawMessage `json:"reason,omitempty"`
		} `json:"feed"`
	}
	query := url.Values{"actor": {did}, "filter": {"posts_no_replies"}, "limit": {"30"}}
	if err := thisRef.call(ctx, "app.bsky.feed.getAuthorFeed", query, nil, "", &feed); err != nil {
		return nil, since, err
	}
	var events []bridgeapi.Inbound
	newest := since
	for i := len(feed.Feed) - 1; i >= 0; i-- { // the oldest first
		item := feed.Feed[i]
		if len(item.Reason) > 0 || item.Post.Author.DID != did || !later(item.Post.IndexedAt, since) {
			continue // a repost, or read already
		}
		events = append(events, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: item.Post.URI, Author: thisRef.author(item.Post.Author, did),
			Text: item.Post.Record.Text, At: when(item.Post.Record.CreatedAt, item.Post.IndexedAt), URL: postURL(item.Post.Author.Handle, item.Post.URI)})
		if later(item.Post.IndexedAt, newest) {
			newest = item.Post.IndexedAt
		}
	}
	return events, newest, nil
}

// notifications reads the replies, mentions and quotes after since,
// paging back until it reaches it (the first time: one page).
func (thisRef *account) notifications(ctx context.Context, since string) ([]bridgeapi.Inbound, string, error) {
	var read []notification
	next := ""
	for page := 0; page < 10; page++ {
		var answer struct {
			Cursor        string         `json:"cursor"`
			Notifications []notification `json:"notifications"`
		}
		query := url.Values{"limit": {"50"}}
		if next != "" {
			query.Set("cursor", next)
		}
		if err := thisRef.call(ctx, "app.bsky.notification.listNotifications", query, nil, "", &answer); err != nil {
			return nil, since, err
		}
		reached := false
		for _, n := range answer.Notifications {
			if !later(n.IndexedAt, since) {
				reached = true
				break
			}
			read = append(read, n)
		}
		if reached || since == "" || answer.Cursor == "" || len(answer.Notifications) == 0 {
			break
		}
		next = answer.Cursor
	}

	did, _, _ := thisRef.me(ctx)
	// The threads' first posts, to title a topic the server does not have.
	var roots []string
	for _, n := range read {
		if n.Reason == "reply" && n.Record.Reply != nil {
			roots = append(roots, n.Record.Reply.Root.URI)
		}
	}
	titles, err := thisRef.texts(ctx, roots)
	if err != nil {
		return nil, since, err
	}

	var events []bridgeapi.Inbound
	newest := since
	for i := len(read) - 1; i >= 0; i-- { // the oldest first
		n := read[i]
		if later(n.IndexedAt, newest) {
			newest = n.IndexedAt
		}
		event := bridgeapi.Inbound{ID: n.URI, Author: thisRef.author(n.Author, did), Text: n.Record.Text,
			At: when(n.Record.CreatedAt, n.IndexedAt), URL: postURL(n.Author.Handle, n.URI)}
		switch {
		case n.Reason == "reply" && n.Record.Reply != nil:
			event.Kind, event.Parent = bridgeapi.KindComment, n.Record.Reply.Root.URI
			event.Title = excerpt(titles[event.Parent], 60)
		case n.Reason == "mention" || n.Reason == "quote":
			event.Kind = bridgeapi.KindMention
		default:
			continue // likes, reposts, follows: not messages
		}
		events = append(events, event)
	}
	return events, newest, nil
}

// texts reads posts' texts, by URI.
func (thisRef *account) texts(ctx context.Context, uris []string) (map[string]string, error) {
	texts := map[string]string{}
	posts, err := thisRef.posts(ctx, uris)
	for _, post := range posts {
		texts[post.URI] = post.Record.Text
	}
	return texts, err
}

// posts reads posts by URI, 25 at a time.
func (thisRef *account) posts(ctx context.Context, uris []string) ([]postView, error) {
	var all []postView
	seen := map[string]bool{}
	var batch []string
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		var answer struct {
			Posts []postView `json:"posts"`
		}
		if err := thisRef.call(ctx, "app.bsky.feed.getPosts", url.Values{"uris": batch}, nil, "", &answer); err != nil {
			return err
		}
		all = append(all, answer.Posts...)
		batch = nil
		return nil
	}
	for _, uri := range uris {
		if seen[uri] {
			continue
		}
		seen[uri] = true
		if batch = append(batch, uri); len(batch) == 25 {
			if err := flush(); err != nil {
				return all, err
			}
		}
	}
	return all, flush()
}

type chatMessage struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	SentAt string `json:"sentAt"`
	Sender struct {
		DID string `json:"did"`
	} `json:"sender"`
}

// chat reads the conversations' log after the cursor. With none, it skips
// the past: the log's cursor now.
func (thisRef *account) chat(ctx context.Context, did, after string) ([]bridgeapi.Inbound, string, error) {
	var events []bridgeapi.Inbound
	for page := 0; page < 20; page++ {
		var answer struct {
			Cursor string `json:"cursor"`
			Logs   []struct {
				Type    string      `json:"$type"`
				ConvoID string      `json:"convoId"`
				Message chatMessage `json:"message"`
			} `json:"logs"`
		}
		query := url.Values{}
		if after != "" {
			query.Set("cursor", after)
		}
		if err := thisRef.call(ctx, "chat.bsky.convo.getLog", query, nil, chatProxy, &answer); err != nil {
			return nil, after, err
		}
		skipping := after == "" && !thisRef.firstChatSkipped
		for _, entry := range answer.Logs {
			if skipping || entry.Type != "chat.bsky.convo.defs#logCreateMessage" || entry.Message.ID == "" {
				continue
			}
			title, err := thisRef.convoTitle(ctx, did, entry.ConvoID)
			if err != nil {
				return nil, after, err
			}
			handle, err := thisRef.handleOf(ctx, entry.Message.Sender.DID)
			if err != nil {
				return nil, after, err
			}
			events = append(events, bridgeapi.Inbound{Kind: bridgeapi.KindDM, ID: "dm:" + entry.Message.ID, Parent: "convo:" + entry.ConvoID,
				Title: title, Author: bridgeapi.Author{ID: entry.Message.Sender.DID, Handle: handle, Self: entry.Message.Sender.DID == did},
				Text: entry.Message.Text, At: when(entry.Message.SentAt, "")})
		}
		if answer.Cursor == "" || answer.Cursor == after {
			break
		}
		after = answer.Cursor
		if len(answer.Logs) == 0 {
			break
		}
	}
	thisRef.firstChatSkipped = true
	return events, after, nil
}

// convoTitle names a conversation by its other people.
func (thisRef *account) convoTitle(ctx context.Context, did, id string) (string, error) {
	thisRef.lock.Lock()
	title, ok := thisRef.convos[id]
	thisRef.lock.Unlock()
	if ok {
		return title, nil
	}
	var answer struct {
		Convo struct {
			Members []profile `json:"members"`
		} `json:"convo"`
	}
	if err := thisRef.call(ctx, "chat.bsky.convo.getConvo", url.Values{"convoId": {id}}, nil, chatProxy, &answer); err != nil {
		return "", err
	}
	var others []string
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, member := range answer.Convo.Members {
		thisRef.handles[member.DID] = member.Handle
		if member.DID != did {
			others = append(others, "@"+member.Handle)
		}
	}
	title = "DM · " + strings.Join(others, ", ")
	thisRef.convos[id] = title
	return title, nil
}

// handleOf is a DID's handle.
func (thisRef *account) handleOf(ctx context.Context, did string) (string, error) {
	thisRef.lock.Lock()
	handle, ok := thisRef.handles[did]
	thisRef.lock.Unlock()
	if ok {
		return handle, nil
	}
	var p profile
	if err := thisRef.call(ctx, "app.bsky.actor.getProfile", url.Values{"actor": {did}}, nil, "", &p); err != nil {
		return "", err
	}
	thisRef.lock.Lock()
	thisRef.handles[did] = p.Handle
	thisRef.lock.Unlock()
	return p.Handle, nil
}

func (thisRef *account) author(p profile, me string) bridgeapi.Author {
	return bridgeapi.Author{ID: p.DID, Handle: p.Handle, Name: p.DisplayName, Self: p.DID == me}
}

// --- writing

// Publish posts on the account.
func (thisRef *account) Publish(ctx context.Context, post bridgeapi.Post) (bridgeapi.Published, error) {
	return thisRef.createPost(ctx, post.Text, nil)
}

// Reply answers the topic's post, in its thread, or writes in a direct
// conversation.
func (thisRef *account) Reply(ctx context.Context, reply bridgeapi.Reply) (bridgeapi.Published, error) {
	if convo, ok := strings.CutPrefix(reply.Parent, "convo:"); ok {
		var sent chatMessage
		err := thisRef.call(ctx, "chat.bsky.convo.sendMessage", nil,
			map[string]any{"convoId": convo, "message": map[string]string{"text": reply.Text}}, chatProxy, &sent)
		if err != nil {
			return bridgeapi.Published{}, err
		}
		return bridgeapi.Published{ID: "dm:" + sent.ID}, nil
	}
	posts, err := thisRef.posts(ctx, []string{reply.Parent})
	if err != nil {
		return bridgeapi.Published{}, err
	}
	if len(posts) == 0 {
		return bridgeapi.Published{}, fmt.Errorf("bridge-bluesky: the post %s is gone", reply.Parent)
	}
	parent := posts[0]
	ref := &replyRef{Root: strongRef{URI: parent.URI, CID: parent.CID}, Parent: strongRef{URI: parent.URI, CID: parent.CID}}
	if parent.Record.Reply != nil {
		ref.Root = parent.Record.Reply.Root
	}
	return thisRef.createPost(ctx, reply.Text, ref)
}

func (thisRef *account) createPost(ctx context.Context, text string, reply *replyRef) (bridgeapi.Published, error) {
	did, handle, err := thisRef.me(ctx)
	if err != nil {
		return bridgeapi.Published{}, err
	}
	facets, err := thisRef.facets(ctx, text)
	if err != nil {
		return bridgeapi.Published{}, err
	}
	record := postRecord{Type: "app.bsky.feed.post", Text: text, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Facets: facets, Reply: reply}
	var created strongRef
	if err := thisRef.call(ctx, "com.atproto.repo.createRecord", nil,
		map[string]any{"repo": did, "collection": "app.bsky.feed.post", "record": record}, "", &created); err != nil {
		return bridgeapi.Published{}, err
	}
	return bridgeapi.Published{ID: created.URI, URL: postURL(handle, created.URI)}, nil
}

var (
	linkPattern    = regexp.MustCompile(`https?://[^\s<>"]+`)
	mentionPattern = regexp.MustCompile(`(^|[\s(])(@([a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)+))`)
	tagPattern     = regexp.MustCompile(`(^|\s)(#[\p{L}\p{N}_]*\p{L}[\p{L}\p{N}_]*)`)
)

// facets marks a text's links, mentions and tags, by their bytes, as
// Bluesky shows them only so. A mention of a handle that does not resolve
// stays text.
func (thisRef *account) facets(ctx context.Context, text string) ([]facet, error) {
	var out []facet
	for _, at := range linkPattern.FindAllStringIndex(text, -1) {
		end := at[1]
		for end > at[0] && strings.ContainsRune(".,;:!?)]'", rune(text[end-1])) {
			end--
		}
		out = append(out, facet{Index: byteSlice{at[0], end}, Features: []map[string]any{{"$type": "app.bsky.richtext.facet#link", "uri": text[at[0]:end]}}})
	}
	for _, at := range mentionPattern.FindAllStringSubmatchIndex(text, -1) {
		handle := text[at[6]:at[7]]
		var resolved struct {
			DID string `json:"did"`
		}
		err := thisRef.call(ctx, "com.atproto.identity.resolveHandle", url.Values{"handle": {handle}}, nil, "", &resolved)
		var refused *xrpcError
		if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, facet{Index: byteSlice{at[4], at[5]}, Features: []map[string]any{{"$type": "app.bsky.richtext.facet#mention", "did": resolved.DID}}})
	}
	for _, at := range tagPattern.FindAllStringSubmatchIndex(text, -1) {
		out = append(out, facet{Index: byteSlice{at[4], at[5]}, Features: []map[string]any{{"$type": "app.bsky.richtext.facet#tag", "tag": text[at[4]+1 : at[5]]}}})
	}
	return out, nil
}

// --- helpers

// postURL is a post's address in Bluesky's web app.
func postURL(handle, uri string) string {
	rkey := uri[strings.LastIndex(uri, "/")+1:]
	if handle == "" || rkey == "" {
		return ""
	}
	return "https://bsky.app/profile/" + handle + "/post/" + rkey
}

func when(values ...string) time.Time {
	for _, v := range values {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			return t
		}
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
