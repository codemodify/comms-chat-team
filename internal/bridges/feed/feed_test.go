package feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codemodify/comms-chat-team/bridgeapi"
	codec "goframework.io/codecs-text-feed"
)

// server serves a feed, its ETag the feed's version.
type server struct {
	lock        sync.Mutex
	body        string
	contentType string
	version     int
	hits, fresh int // requests, and those answered with the feed
}

func (thisRef *server) set(body string) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.body = body
	thisRef.version++
}

func (thisRef *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.hits++
	etag := fmt.Sprintf(`"v%d"`, thisRef.version)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	thisRef.fresh++
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", thisRef.contentType)
	fmt.Fprint(w, thisRef.body)
}

func rss(items ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel><title>Acme blog</title><link>https://acme.example/</link>` + strings.Join(items, "\n") + `</channel></rss>`
}

func item(n int) string {
	return fmt.Sprintf(`<item><title>Post %d &amp; more</title><link>https://acme.example/%d</link><guid isPermaLink="false">post-%d</guid>
<description><![CDATA[<p>Hello <b>world</b> %d.</p><p>Second&nbsp;paragraph<br/>line</p>]]></description>
<pubDate>Mon, 0%d Nov 2026 09:00:00 +0000</pubDate><dc:creator>Ana</dc:creator></item>`, n, n, n, n, n)
}

func next(t *testing.T, a bridgeapi.Account, at string) bridgeapi.Batch {
	t.Helper()
	batch, err := a.Next(context.Background(), bridgeapi.NextRequest{Cursor: at, Wait: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

func TestRSS(t *testing.T) {
	s := &server{contentType: "application/rss+xml"}
	s.set(rss(item(5), item(4), item(3), item(2), item(1)))
	h := httptest.NewServer(s)
	defer h.Close()

	if _, err := open(context.Background(), bridgeapi.Open{Settings: map[string]string{"url": "ftp://x"}}); err == nil {
		t.Fatal("opened an ftp feed")
	}
	a, err := open(context.Background(), bridgeapi.Open{Settings: map[string]string{"url": h.URL, "first": "3"}})
	if err != nil {
		t.Fatal(err)
	}
	// The first read: the newest three, the oldest first.
	first := next(t, a, "")
	var ids []string
	for _, e := range first.Events {
		ids = append(ids, e.ID)
	}
	if strings.Join(ids, " ") != "post-3 post-4 post-5" {
		t.Fatalf("the first read: %v", ids)
	}
	e := first.Events[0]
	if e.Kind != bridgeapi.KindPost || e.Title != "Post 3 & more" || e.Text != "Hello world 3.\n\nSecond paragraph\nline\n\nhttps://acme.example/3" ||
		e.URL != "https://acme.example/3" || e.Author.Name != "Ana" || !e.At.Equal(time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("an entry: %+v", e)
	}
	// Unchanged: a 304, nothing new.
	again := next(t, a, first.Cursor)
	if len(again.Events) != 0 || s.fresh != 1 || s.hits != 2 {
		t.Fatalf("unchanged: %+v (%d of %d answered)", again, s.fresh, s.hits)
	}
	// A new entry; those read before not again, the oldest left out not either.
	s.set(rss(item(6), item(5), item(4), item(3), item(2)))
	more := next(t, a, again.Cursor)
	if len(more.Events) != 1 || more.Events[0].ID != "post-6" {
		t.Fatalf("the new one: %+v", more.Events)
	}
	if _, err := a.Reply(context.Background(), bridgeapi.Reply{Parent: "post-6", Text: "hi"}); !errors.Is(err, errReadOnly) {
		t.Fatalf("a reply: %v", err)
	}
}

func TestAtomAndRDF(t *testing.T) {
	atom := `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title type="text">Release notes</title>
<entry><id>tag:acme.example,2026:v2</id><title type="html">v2 &lt;em&gt;is out&lt;/em&gt;</title>
<link rel="alternate" href="https://acme.example/v2"/><link rel="self" href="https://acme.example/v2.atom"/>
<updated>2026-11-02T10:00:00Z</updated><author><name>Dave</name></author>
<content type="xhtml"><div xmlns="http://www.w3.org/1999/xhtml"><p>Faster &amp; <b>smaller</b>.</p></div></content></entry>
<entry><id>tag:acme.example,2026:v1</id><title>v1</title><link href="https://acme.example/v1"/><updated>2026-10-01T10:00:00Z</updated>
<summary>The first.</summary></entry></feed>`
	document, err := parse([]byte(atom))
	if err != nil {
		t.Fatal(err)
	}
	v2 := document.entries[0]
	if document.title != "Release notes" || v2.title != "v2 is out" || v2.text != "Faster & smaller." || v2.link != "https://acme.example/v2" ||
		v2.author != "Dave" || v2.id != "tag:acme.example,2026:v2" || document.entries[1].text != "The first." {
		t.Fatalf("atom: %+v", document)
	}

	rdf := `<?xml version="1.0" encoding="ISO-8859-1"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel rdf:about="https://news.example/"><title>News</title></channel>
<item rdf:about="https://news.example/1"><title>Caf` + "\xe9" + `</title><link>https://news.example/1</link><dc:date>2026-11-01T08:00:00Z</dc:date></item>
</rdf:RDF>`
	if document, err = parse([]byte(rdf)); err != nil {
		t.Fatal(err)
	}
	if len(document.entries) != 1 || document.entries[0].title != "Café" || document.entries[0].id != "https://news.example/1" || document.entries[0].at.IsZero() {
		t.Fatalf("rdf: %+v", document)
	}
	// A code page refused before: its charset the answer's, over the
	// document's own.
	cp1252 := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rss version=\"2.0\"><channel><title>Notes</title><item><guid>n1</guid><title>\x93Quoted\x94 \x96 done</title></item></channel></rss>"
	if document, err = parse([]byte(cp1252), codec.Charset(charsetOf("application/rss+xml; charset=windows-1252"))); err != nil {
		t.Fatal(err)
	}
	if document.entries[0].title != "“Quoted” – done" {
		t.Fatalf("windows-1252: %q", document.entries[0].title)
	}
	if _, err := parse([]byte(`<html><body>not a feed</body></html>`)); err == nil {
		t.Fatal("read a page as a feed")
	}
}

// TestAnotherAddressAsksAfresh: an admin changed the bridge's feed; the
// first feed's validators are not sent to the second (which may answer
// 304 to them: the same ETag, an older Last-Modified), so its entries come.
func TestAnotherAddressAsksAfresh(t *testing.T) {
	first, second := &server{contentType: "application/rss+xml"}, &server{contentType: "application/rss+xml"}
	first.set(rss(item(1)))
	second.set(rss(item(2))) // the same version, so the same ETag: "v1"
	a, b := httptest.NewServer(first), httptest.NewServer(second)
	defer a.Close()
	defer b.Close()
	reader, err := open(context.Background(), bridgeapi.Open{Settings: map[string]string{"url": a.URL}})
	if err != nil {
		t.Fatal(err)
	}
	read := next(t, reader, "")
	if len(read.Events) != 1 {
		t.Fatalf("the first feed: %+v", read.Events)
	}
	moved, err := open(context.Background(), bridgeapi.Open{Settings: map[string]string{"url": b.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if got := next(t, moved, read.Cursor); len(got.Events) != 1 || got.Events[0].ID != "post-2" {
		t.Fatalf("the second feed after the first's cursor: %+v", got.Events)
	}
	// A cursor of before (no address): its validators still sent.
	old := strings.Replace(read.Cursor, `"u":"`+a.URL+`",`, "", 1)
	if strings.Contains(old, `"u"`) {
		t.Fatalf("the cursor's address not where it was looked for: %s", old)
	}
	if got := next(t, reader, old); len(got.Events) != 0 || first.hits != 2 || first.fresh != 1 {
		t.Fatalf("an old cursor: %+v (%d of %d answered)", got.Events, first.fresh, first.hits)
	}
}
