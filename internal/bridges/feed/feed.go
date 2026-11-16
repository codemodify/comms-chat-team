// Package feed is the bridge connector to a web feed: RSS 2.0, RSS 1.0
// (RDF) or Atom, in any charset, read by goframework.io's codecs-text-feed.
// A bridged channel follows one feed, read-only: each entry
// is a topic, its title the topic's, its summary (or its content) the
// first message, its link the message's. Nothing is sent back: a feed has
// no replies.
//
// It polls the feed, asking with the ETag and the Last-Modified time it
// was last answered with, so a feed unchanged costs a 304. The cursor
// holds those and the entries already read (the newest 1000), since
// entries come in no order a cursor could rely on.
//
// Settings: "url", the feed's address; "poll", the seconds between polls
// (900); "first", how many of the newest entries the first read takes
// (10). No credentials.
package feed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	plugin "goframework.io/app-plugin"
	codec "goframework.io/codecs-text-feed"
	httpclient "goframework.io/networking-http-client"
)

// Name is the connector's name: the plugin's.
const Name = "bridge-feed"

// Definition is the connector as a plugin: served by its program
// (cmd/bridge-feed), or compiled into the server's tests.
func Definition() *plugin.Definition {
	return plugin.Define(plugin.Info{Name: Name, Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](open, bridgeapi.Version),
		plugin.Implement[bridgeapi.Connector](bridgeapi.FormOf(Form), bridgeapi.Version))
}

// Form is the form an admin fills in for a feed (bridgeapi.Connector).
var Form = bridgeapi.Form{Platform: "Web feed", ReadOnly: true,
	Help: "An RSS or Atom feed, read-only: nothing is posted to a feed.",
	Fields: []bridgeapi.Field{
		{Key: "url", Label: "Feed address", Kind: "url", Required: true, Help: "RSS or Atom, http or https"},
		{Key: "first", Label: "First read takes", Kind: "number", Default: "10", Help: "How many of the newest entries", Advanced: true},
		{Key: "poll", Label: "Check every (seconds)", Kind: "number", Default: "900", Advanced: true},
	}}

// remembered is how many entries' IDs the cursor keeps.
const remembered = 1000

func open(_ context.Context, params bridgeapi.Open) (bridgeapi.Account, error) {
	address := strings.TrimSpace(params.Settings["url"])
	if !strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://") {
		return nil, errors.New("bridge-feed: the settings need the feed's address (url), http or https")
	}
	f := &account{url: address, poll: 15 * time.Minute, first: 10,
		http: httpclient.Client(httpclient.AttemptTimeout(30*time.Second), httpclient.Timeout(time.Minute))}
	if seconds, err := strconv.Atoi(params.Settings["poll"]); err == nil && seconds > 0 {
		f.poll = time.Duration(seconds) * time.Second
	}
	if n, err := strconv.Atoi(params.Settings["first"]); err == nil && n >= 0 {
		f.first = n
	}
	return f, nil
}

// account is one feed followed.
type account struct {
	url   string
	poll  time.Duration
	first int
	http  *http.Client
}

// cursor is where reading stopped: the answer's validators (and the
// address they are of: a feed's address changed, they are not sent), and
// the entries read, the newest last.
type cursor struct {
	URL      string   `json:"u,omitempty"`
	ETag     string   `json:"e,omitempty"`
	Modified string   `json:"m,omitempty"`
	Seen     []string `json:"s,omitempty"`
	Started  bool     `json:"started,omitempty"`
}

func (thisRef *account) Describe(context.Context) (bridgeapi.Capabilities, error) {
	return bridgeapi.Capabilities{Platform: "feed"}, nil
}

var errReadOnly = errors.New("bridge-feed: a feed is read-only: nothing is sent to it")

func (thisRef *account) Publish(context.Context, bridgeapi.Post) (bridgeapi.Published, error) {
	return bridgeapi.Published{}, errReadOnly
}

func (thisRef *account) Reply(context.Context, bridgeapi.Reply) (bridgeapi.Published, error) {
	return bridgeapi.Published{}, errReadOnly
}

// Next reads the feed when the cursor is new, else waits the poll's time
// (at most the request's wait) and reads it then: a feed changes seldom,
// and the server asks again at once after an empty batch.
func (thisRef *account) Next(ctx context.Context, request bridgeapi.NextRequest) (bridgeapi.Batch, error) {
	var at cursor
	if request.Cursor != "" {
		if err := json.Unmarshal([]byte(request.Cursor), &at); err != nil {
			return bridgeapi.Batch{}, fmt.Errorf("bridge-feed: a cursor not its own: %w", err)
		}
	}
	if at.Started {
		wait := thisRef.poll
		if request.Wait > 0 {
			wait = min(wait, request.Wait)
		}
		select {
		case <-ctx.Done():
			return bridgeapi.Batch{}, ctx.Err()
		case <-time.After(wait):
		}
	}
	events, next, err := thisRef.read(ctx, at)
	if err != nil {
		return bridgeapi.Batch{}, err
	}
	encoded, err := json.Marshal(next)
	return bridgeapi.Batch{Events: events, Cursor: string(encoded)}, err
}

// read fetches the feed, unless it is unchanged, and returns its entries
// not read before, the oldest first.
func (thisRef *account) read(ctx context.Context, at cursor) ([]bridgeapi.Inbound, cursor, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, thisRef.url, nil)
	if err != nil {
		return nil, at, err
	}
	request.Header.Set("Accept", "application/atom+xml, application/rss+xml, application/rdf+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.1")
	request.Header.Set("User-Agent", "comms-chat-team bridge-feed/0.1")
	// Another address's validators say nothing of this one (an admin
	// changed the bridge's feed); a cursor of before 2026-11-16 names none.
	if at.URL == thisRef.url || at.URL == "" {
		if at.ETag != "" {
			request.Header.Set("If-None-Match", at.ETag)
		}
		if at.Modified != "" {
			request.Header.Set("If-Modified-Since", at.Modified)
		}
	}
	// The validators are the cursor's, kept across restarts: sent here,
	// not by httpclient's Revalidate, whose cache is the process's.
	data, header, err := httpclient.Do(thisRef.http, request, 16<<20)
	if err != nil {
		var refused *httpclient.StatusError
		if errors.As(err, &refused) && refused.Response.StatusCode == http.StatusNotModified {
			at.Started = true
			return nil, at, nil
		}
		if errors.As(err, &refused) {
			return nil, at, fmt.Errorf("bridge-feed: %s answered %s", thisRef.url, refused.Response.Status)
		}
		return nil, at, err
	}
	document, err := parse(data, codec.URL(thisRef.url), codec.Charset(charsetOf(header.Get("Content-Type"))))
	if err != nil {
		return nil, at, fmt.Errorf("bridge-feed: %s: %w", thisRef.url, err)
	}
	next := cursor{URL: thisRef.url, ETag: header.Get("ETag"), Modified: header.Get("Last-Modified"), Seen: at.Seen, Started: true}
	var fresh []entry
	for _, e := range document.entries {
		if !slices.Contains(next.Seen, e.id) {
			fresh = append(fresh, e)
		}
	}
	// The newest first in a feed, as a rule; read the oldest first. Dates
	// sort them when every entry has one.
	slices.Reverse(fresh)
	if !slices.ContainsFunc(fresh, func(e entry) bool { return e.at.IsZero() }) {
		slices.SortStableFunc(fresh, func(a, b entry) int { return a.at.Compare(b.at) })
	}
	if !at.Started && len(fresh) > thisRef.first {
		// The first read: only the newest few, the rest marked read.
		for _, e := range fresh[:len(fresh)-thisRef.first] {
			next.Seen = append(next.Seen, e.id)
		}
		fresh = fresh[len(fresh)-thisRef.first:]
	}
	var events []bridgeapi.Inbound
	for _, e := range fresh {
		next.Seen = append(next.Seen, e.id)
		when := e.at
		if when.IsZero() {
			when = time.Now().UTC()
		}
		events = append(events, bridgeapi.Inbound{Kind: bridgeapi.KindPost, ID: e.id, Title: excerpt(firstOf(e.title, e.text, e.link), 120),
			Author: bridgeapi.Author{ID: firstOf(e.author, document.title, thisRef.url), Name: firstOf(e.author, document.title)},
			Text:   message(e), At: when, URL: e.link})
	}
	if len(next.Seen) > remembered {
		next.Seen = next.Seen[len(next.Seen)-remembered:]
	}
	return events, next, nil
}

// message is an entry as the topic's first message: its text, and its
// link under it.
func message(e entry) string {
	text := e.text
	if text == "" {
		text = e.title
	}
	if e.link != "" && !strings.Contains(text, e.link) {
		text = strings.TrimSpace(text + "\n\n" + e.link)
	}
	return firstOf(text, "(an entry without text)")
}

// --- the formats

// entry is an entry as the connector reads it.
type entry struct {
	id, title, text, link, author string
	at                            time.Time
}

type document struct {
	title   string
	entries []entry
}

// parse reads a feed of any of the formats (codecs-text-feed): its title,
// and its entries' text as plain text, their paragraphs and lines kept.
func parse(data []byte, options ...codec.Option) (document, error) {
	got, err := codec.Read(bytes.NewReader(data), options...)
	if err != nil {
		return document{}, err
	}
	read := document{title: plain(got.Title)}
	for _, e := range got.Entries {
		var author string
		if len(e.Authors) > 0 {
			author = firstOf(e.Authors[0].Name, e.Authors[0].Email)
		}
		read.entries = append(read.entries, entry{id: e.ID, title: plain(e.Title), text: firstOf(plain(e.Summary), plain(e.Content)),
			link: e.Link(), author: strings.TrimSpace(author), at: e.Time()})
	}
	return read, nil
}

// plain is a text as plain text.
func plain(text codec.Text) string {
	return strings.TrimSpace(text.Plain())
}

// charsetOf is the charset an answer's Content-Type gives, if any.
func charsetOf(contentType string) string {
	_, params, _ := mime.ParseMediaType(contentType)
	return params["charset"]
}

func excerpt(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if utf8.RuneCountInString(line) > n {
		line = string([]rune(line)[:n-1]) + "…"
	}
	return line
}

func firstOf(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
