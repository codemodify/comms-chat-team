// Package feed is the bridge connector to a web feed: RSS 2.0, RSS 1.0
// (RDF) or Atom. A bridged channel follows one feed, read-only: each entry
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
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	plugin "goframework.io/app-plugin"
	httpclient "goframework.io/networking-http-client"
)

// Name is the connector's name: the plugin's.
const Name = "bridge-feed"

// Definition is the connector as a plugin: served by its program
// (cmd/bridge-feed), or compiled into the server's tests.
func Definition() *plugin.Definition {
	return plugin.Define(plugin.Info{Name: Name, Version: "0.1.0"},
		plugin.Sessions[bridgeapi.Account, bridgeapi.Open](open, bridgeapi.Version))
}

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

// cursor is where reading stopped: the answer's validators, and the
// entries read, the newest last.
type cursor struct {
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
	if at.ETag != "" {
		request.Header.Set("If-None-Match", at.ETag)
	}
	if at.Modified != "" {
		request.Header.Set("If-Modified-Since", at.Modified)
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
	document, err := parse(data)
	if err != nil {
		return nil, at, fmt.Errorf("bridge-feed: %s: %w", thisRef.url, err)
	}
	next := cursor{ETag: header.Get("ETag"), Modified: header.Get("Last-Modified"), Seen: at.Seen, Started: true}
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

// entry is an item of any of the formats.
type entry struct {
	id, title, text, link, author string
	at                            time.Time
}

type document struct {
	title   string
	entries []entry
}

type rssDocument struct {
	XMLName xml.Name
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	Items []rssItem `xml:"item"` // RSS 1.0's: beside its channel
	// Atom's.
	Title   atomText    `xml:"title"`
	Entries []atomEntry `xml:"entry"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	About       string `xml:"http://www.w3.org/1999/02/22-rdf-syntax-ns# about,attr"`
	Description string `xml:"description"`
	Content     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	PubDate     string `xml:"pubDate"`
	Date        string `xml:"http://purl.org/dc/elements/1.1/ date"`
	Author      string `xml:"author"`
	Creator     string `xml:"http://purl.org/dc/elements/1.1/ creator"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Body string `xml:",innerxml"`
}

// text is an Atom text construct as text: HTML's (type html, its markup
// escaped) and XHTML's (type xhtml, its markup itself) markup taken out.
func (thisRef atomText) text() string {
	switch thisRef.Type {
	case "html":
		return htmlText(xmlUnescape(thisRef.Body))
	case "xhtml":
		return htmlText(thisRef.Body)
	}
	return strings.TrimSpace(xmlUnescape(stripCDATA(thisRef.Body)))
}

type atomEntry struct {
	ID    string   `xml:"id"`
	Title atomText `xml:"title"`
	Links []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Summary   atomText `xml:"summary"`
	Content   atomText `xml:"content"`
	Published string   `xml:"published"`
	Updated   string   `xml:"updated"`
	Author    struct {
		Name string `xml:"name"`
	} `xml:"author"`
}

// parse reads a feed: RSS 2.0's <rss>, RSS 1.0's <rdf:RDF> or Atom's
// <feed>; in UTF-8, or ISO-8859-1 when it says so.
func parse(data []byte) (document, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity
	decoder.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "utf-8", "utf8", "us-ascii", "ascii":
			return input, nil
		case "iso-8859-1", "latin1", "latin-1", "iso_8859-1":
			raw, err := io.ReadAll(input)
			if err != nil {
				return nil, err
			}
			runes := make([]rune, len(raw))
			for i, b := range raw {
				runes[i] = rune(b)
			}
			return strings.NewReader(string(runes)), nil
		}
		return nil, fmt.Errorf("a feed in %s, which this connector does not read", charset)
	}
	var raw rssDocument
	if err := decoder.Decode(&raw); err != nil {
		return document{}, fmt.Errorf("not a feed: %w", err)
	}
	var out document
	switch strings.ToLower(raw.XMLName.Local) {
	case "rss", "rdf":
		out.title = strings.TrimSpace(raw.Channel.Title)
		for _, item := range append(raw.Channel.Items, raw.Items...) {
			e := entry{title: htmlText(item.Title), link: strings.TrimSpace(item.Link), author: strings.TrimSpace(firstOf(item.Creator, item.Author)),
				text: htmlText(firstOf(item.Description, item.Content)), at: parseTime(firstOf(item.PubDate, item.Date))}
			e.id = firstOf(strings.TrimSpace(item.GUID), strings.TrimSpace(item.About), e.link, e.title+"\x00"+e.text)
			out.entries = append(out.entries, e)
		}
	case "feed":
		out.title = raw.Title.text()
		for _, item := range raw.Entries {
			e := entry{id: strings.TrimSpace(item.ID), title: item.Title.text(), author: strings.TrimSpace(item.Author.Name),
				text: firstOf(item.Summary.text(), item.Content.text()), at: parseTime(firstOf(item.Published, item.Updated))}
			for _, link := range item.Links {
				if link.Rel == "" || link.Rel == "alternate" {
					e.link = strings.TrimSpace(link.Href)
					break
				}
			}
			e.id = firstOf(e.id, e.link, e.title+"\x00"+e.text)
			out.entries = append(out.entries, e)
		}
	default:
		return document{}, fmt.Errorf("not a feed: <%s>", raw.XMLName.Local)
	}
	return out, nil
}

var timeLayouts = []string{time.RFC1123Z, time.RFC1123, time.RFC3339, time.RFC3339Nano, "Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 -0700", "2006-01-02T15:04:05", "2006-01-02"}

func parseTime(text string) time.Time {
	text = strings.TrimSpace(text)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// --- text

var (
	breaks    = regexp.MustCompile(`(?i)<br\s*/?>`)
	blocks    = regexp.MustCompile(`(?i)</(p|div|li|h[1-6]|blockquote|pre)>|<(p|div|li|h[1-6]|blockquote|pre)(\s[^>]*)?>`)
	tags      = regexp.MustCompile(`<[^>]*>`)
	blankRuns = regexp.MustCompile(`\n[ \t]*\n(\s*\n)+`)
	spaceRuns = regexp.MustCompile(`[ \t]+`)
)

// htmlText is an entry's HTML as text: its paragraphs and lines kept, its
// markup taken out, its entities read.
func htmlText(content string) string {
	content = stripCDATA(content)
	content = breaks.ReplaceAllString(content, "\n")
	content = blocks.ReplaceAllString(content, "\n\n")
	content = tags.ReplaceAllString(content, "")
	content = strings.ReplaceAll(html.UnescapeString(content), "\u00a0", " ")
	var lines []string
	for _, line := range strings.Split(content, "\n") {
		lines = append(lines, strings.TrimSpace(spaceRuns.ReplaceAllString(line, " ")))
	}
	content = strings.Join(lines, "\n")
	return strings.TrimSpace(blankRuns.ReplaceAllString(content, "\n\n"))
}

func stripCDATA(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "<![CDATA[") && strings.HasSuffix(text, "]]>") {
		return text[len("<![CDATA[") : len(text)-len("]]>")]
	}
	return text
}

// xmlUnescape reads the entities of XML's own markup (an Atom text's
// inner XML).
func xmlUnescape(text string) string {
	return html.UnescapeString(text)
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
