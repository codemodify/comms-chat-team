package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	httpserver "goframework.io/networking-http-server"
)

// The server answers to its own names only, and passes on only its own
// page's WebSocket: a page of another site, open in the same browser, or
// one whose name was pointed at this machine, cannot reach the daemon.
func TestOnlyItsOwnPage(t *testing.T) {
	handler, err := New(Config{
		SignIn: true,
		Daemon: "ws://127.0.0.1:1/clients", // nothing there: a request let through is a 502
		Page:   fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		Log:    func(string, ...any) {},
		Listen: "127.0.0.1:7482",
		Hosts:  []string{"chat.lan:7482"},
	})
	if err != nil {
		t.Fatal(err)
	}
	session := signInTo(t, handler, "127.0.0.1:7482")
	for _, c := range []struct {
		name, host, path, origin string
		want                     int
	}{
		{"the page", "127.0.0.1:7482", "/", "", http.StatusOK},
		{"the page by localhost", "localhost:7482", "/", "", http.StatusOK},
		{"the page by [::1]", "[::1]:7482", "/", "", http.StatusOK},
		{"the page by a name given", "chat.lan:7482", "/", "", http.StatusOK},
		{"a rebound name", "evil.example:7482", "/", "", http.StatusMisdirectedRequest},
		{"another port", "127.0.0.1:7483", "/", "", http.StatusMisdirectedRequest},
		{"a rebound name's WebSocket", "evil.example:7482", "/clients", "http://evil.example:7482", http.StatusMisdirectedRequest},
		{"another site's page", "127.0.0.1:7482", "/clients", "https://evil.example", http.StatusForbidden},
		{"another port's page", "127.0.0.1:7482", "/clients", "http://127.0.0.1:8080", http.StatusForbidden},
		{"another site's page by its own name", "127.0.0.1:7482", "/clients", "http://evil.example", http.StatusForbidden},
		{"a sandboxed page", "127.0.0.1:7482", "/clients", "null", http.StatusForbidden},
		{"its own page", "127.0.0.1:7482", "/clients", "http://127.0.0.1:7482", http.StatusBadGateway},
		{"its own page by localhost", "127.0.0.1:7482", "/clients", "http://localhost:7482", http.StatusBadGateway},
		{"its own page by a name given", "chat.lan:7482", "/clients", "http://chat.lan:7482", http.StatusBadGateway},
		{"a program, no Origin", "127.0.0.1:7482", "/clients", "", http.StatusBadGateway},
	} {
		request := httptest.NewRequest(http.MethodGet, "http://"+c.host+c.path, nil)
		if c.origin != "" {
			request.Header.Set("Origin", c.origin)
		}
		request.AddCookie(session)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, recorder.Code, c.want)
		}
	}
}

// The page is sent with its content's ETag and revalidated each time
// (no-cache), so a browser gets a 304 while the page is the same and the
// next build's page at once; every answer carries PagePolicy; a name the
// server does not have is told so (R38).
func TestThePage(t *testing.T) {
	handler, err := New(Config{
		SignIn: true,
		Daemon: "ws://127.0.0.1:1/clients",
		Page:   Files,
		Log:    func(string, ...any) {},
		Listen: "127.0.0.1:7482",
	})
	if err != nil {
		t.Fatal(err)
	}
	session := signInTo(t, handler, "127.0.0.1:7482")
	get := func(host, path, etag string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		if etag != "" {
			request.Header.Set("If-None-Match", etag)
		}
		request.AddCookie(session)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	for path, kind := range map[string]string{"/": "text/html; charset=utf-8", "/app.js": "text/javascript; charset=utf-8"} {
		first := get("127.0.0.1:7482", path, "")
		etag := first.Header().Get("Etag")
		if first.Code != http.StatusOK || etag == "" || first.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d, ETag %q, Cache-Control %q; want 200, an ETag, no-cache", path, first.Code, etag, first.Header().Get("Cache-Control"))
		}
		if got := first.Header().Get("Content-Type"); got != kind {
			t.Errorf("%s: Content-Type %q, want %q", path, got, kind)
		}
		if got := first.Header().Get("Content-Security-Policy"); got != httpserver.PagePolicy {
			t.Errorf("%s: Content-Security-Policy %q, want PagePolicy", path, got)
		}
		if got := first.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q, want nosniff", path, got)
		}
		if again := get("127.0.0.1:7482", path, etag); again.Code != http.StatusNotModified {
			t.Errorf("%s revalidated: %d, want 304", path, again.Code)
		}
	}
	if got := get("127.0.0.1:7482", "/favicon.ico", ""); got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("/favicon.ico: %d %q, want 200 image/svg+xml (a 404 shows in the page's console)", got.Code, got.Header().Get("Content-Type"))
	}
	if got := get("127.0.0.1:7482", "/nothing", ""); got.Code != http.StatusNotFound {
		t.Errorf("/nothing: %d, want 404", got.Code)
	}
	if got := get("evil.example:7482", "/", ""); got.Code != http.StatusMisdirectedRequest || strings.TrimSpace(got.Body.String()) != "Misdirected Request" {
		t.Errorf("a rebound name: %d %q, want 421 Misdirected Request", got.Code, got.Body.String())
	}
}

// The built page keeps to PagePolicy: no inline script (an inline style
// is allowed), its one script its own app.js.
func TestThePageHasNoInlineScript(t *testing.T) {
	index, err := fsReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(index)
	for rest := text; ; {
		at := strings.Index(rest, "<script")
		if at < 0 {
			break
		}
		tag := rest[at : at+strings.Index(rest[at:], ">")+1]
		if !strings.Contains(tag, `src="app.js"`) || !strings.HasPrefix(rest[at+len(tag):], "</script>") {
			t.Errorf("index.html: a script PagePolicy refuses: %s", tag)
		}
		rest = rest[at+len(tag):]
	}
	for _, handler := range []string{" onclick=", " onload=", " onerror=", " onsubmit=", " oninput=", " onchange=", "javascript:"} {
		if strings.Contains(text, handler) {
			t.Errorf("index.html: an inline handler PagePolicy refuses: %q", handler)
		}
	}
}

// The page has a Sign out item (id sign-out, named "Sign out") that
// POSTs /logout, and a notice for a session that ended, which names the
// command opening a new one (comms-chat-team-wui open): the page shows it
// in place of reconnecting when its WebSocket is lost and the page itself
// is refused.
func TestThePageCanSignOut(t *testing.T) {
	index, err := fsReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<button type="button" id="sign-out"`, `>Sign out</button>`,
		`<div id="session-ended" class="gate" role="alert" hidden>`,
		`<h2>Session ended</h2>`,
		`<p>This page's session has ended. To open a new one, run <code>comms-chat-team-wui open</code> in a terminal.</p>`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html has no %s", want)
		}
	}
	script, err := fsReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"/logout"`, `method:"POST"`, `"session-ended"`, `"sign-out"`, `redirect:"manual"`} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	if strings.Contains(script, "comms-chat-team-wui link") {
		t.Errorf("app.js still sends a page whose session ended to comms-chat-team-wui link")
	}
	// The notice comes on the click, not after the answer: the handler fires
	// the logout (keepalive, not awaited, its failure dropped) and ends the
	// page's session in its next statement.
	if !signOutAtOnce.MatchString(script) {
		t.Errorf("app.js's Sign out does not fire the logout and end the page at once")
	}
	if strings.Contains(script, `await fetch("/logout"`) {
		t.Errorf("app.js's Sign out waits for the logout's answer")
	}
	// sign-in off by default (the owner, 2026-11-14): Sign out hidden in
	// index.html and shown only when GET /sign-in says on; the page's end
	// does nothing without it
	if !strings.Contains(index, `id="sign-out" class="receipts" title="End this browser's session" hidden>`) {
		t.Errorf("index.html's Sign out is not hidden until sign-in is known on")
	}
	for _, want := range []string{`"/sign-in"`, `.on===!0`} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	if !endsOnlySignedIn.MatchString(script) {
		t.Errorf("app.js's end of the session is not held back with sign-in off")
	}
}

// endsOnlySignedIn is the page's end of the session in the minified app.js:
// nothing done when it has ended already or sign-in is off.
var endsOnlySignedIn = regexp.MustCompile(`function \w+\(\)\{if\(\w+\|\|!\w+\)return;\w+=!0,\w+\.abort\(\)`)

// signOutAtOnce is Sign out's click handler in the minified app.js: the
// logout fetched with keepalive, its promise's failure dropped, then a call
// (the page's end) right after, nothing chained to the answer.
var signOutAtOnce = regexp.MustCompile(`\w+\.addEventListener\("click",\(\)=>\{fetch\("/logout",\{[^}]*keepalive:!0[^}]*\}\)\.catch\(\(\)=>\{\}\),\w+\(\)\}\)`)

// A name that is not a Host value, or a server with no names, is an error,
// not a panic or a server refusing everything.
func TestNamesThatAreNot(t *testing.T) {
	page := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	for _, config := range []Config{
		{Listen: "127.0.0.1:7482", Hosts: []string{"http://chat.lan:7482"}},
		{Listen: "192.0.2.1:7482"},
		{Listen: "127.0.0.1:7482", Daemon: "unix:///run/client.sock"},
	} {
		if config.Daemon == "" {
			config.Daemon = "ws://127.0.0.1:1/clients"
		}
		config.Page, config.Log = page, func(string, ...any) {}
		if _, err := New(config); err == nil {
			t.Errorf("listen %q, hosts %q, daemon %q: no error", config.Listen, config.Hosts, config.Daemon)
		}
	}
}

func fsReadFile(name string) (string, error) {
	data, err := fs.ReadFile(Files, name)
	return string(data), err
}
