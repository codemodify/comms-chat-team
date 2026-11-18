// Package webui is comms-chat-team-wui's HTTP side: it serves the web UI's
// page, built from ../../web by web/build.sh into frontend/ and embedded
// (index.html and app.js), and passes the page's WebSocket, at /clients
// beside it (one origin, one port), on to the client daemon's own
// (clientconf's WebClients), as office-calculator-wui and commander-wui
// do.
//
// Sign-in (httpserver.Launch, goframework R112) is off by default (the
// owner, 2026-11-14; goframework R216): every request goes on, and any
// user account on the machine reaches the page; Hosts and Origins stay on,
// keeping out other sites' pages either way. With Config.SignIn every
// request needs a session: the person opens a link carrying a launch
// token (Link; comms-chat-team-wui link, comms-chat-teamd web), good once,
// for ten minutes, which the browser exchanges for a session cookie
// (HttpOnly, SameSite=Strict, named after the port); POST /logout ends it,
// and the page's WebSocket with it. GET /sign-in tells the page which
// ({"on": bool}), so that it notices a session's end only with sign-in.
// The page has no Sign out (the owner, 2026-11-14): a session ends by
// Idle and Lifetime; POST /logout stays, unlinked.
// The page holds no secret: its WebSocket goes on to the daemon with the
// daemon's token (Config.Token, comms-chat-teamd.token), in place of any
// the browser sent, never the session cookie.
//
// This session says only that the browser is this machine's user's, to
// whom the program gave its link. Who that user is in the org stays the
// team server's business: the client daemon acts with this device's token
// (setup's sign-in: a password, a passkey, a provider), and the page's
// "+ passkey" and its re-authentication go to the server as before, the
// server checking the page's origin.
//
// It answers only to its own names (Config.Listen's and Config.Hosts): a
// page of another site whose name was pointed at this machine (DNS
// rebinding) is refused, 421 (httpserver.Hosts); and it passes on only its
// own page's WebSocket: one opened by a page of any other origin is
// refused, 403 (httpserver.Origins, given httpserver.OriginsOf of the same
// names). The page's Origin goes on to the daemon, which checks it again
// against the origins it lists (clientconf's Origins, made by OriginsOf
// from the same address and names). The daemon is told each browser's
// address (httpserver.Forward: the Forwarded header, whatever the browser
// sent replaced), which it takes from this machine alone. Ledger R30,
// R38, R47.
package webui

import (
	"embed"
	"fmt"
	"html"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"goframework.io/graphics-fonts/webfonts"
	httpserver "goframework.io/networking-http-server"
)

//go:embed frontend/index.html frontend/app.js
var embedded embed.FS

// Files are the page's files: index.html and app.js.
var Files, _ = fs.Sub(embedded, "frontend")

// Config is what the server needs.
type Config struct {
	// Daemon is the client daemon's WebSocket for the pages:
	// "ws://127.0.0.1:7481/clients".
	Daemon string
	// Page is the page's files (Files).
	Page fs.FS
	// Log hears what goes wrong.
	Log func(format string, v ...any)
	// Listen is where the server is reached, "127.0.0.1:7482": on the
	// loopback interface, its names are localhost, 127.0.0.1 and [::1] at
	// that port (httpserver.LoopbackNames).
	Listen string
	// Hosts are more names it answers to ("chat.lan:7482"), for a server
	// reached through a proxy or by another name.
	Hosts []string
	// Key signs the launch links (32 bytes or more), so that another
	// program holding it (comms-chat-team-wui link, comms-chat-teamd web)
	// makes them too; empty: a key of the server's own.
	Key []byte
	// Token is the token the daemon admits the pages' WebSocket by
	// (comms-chat-teamd.token), read at each connection passed on; nil:
	// none presented.
	Token func() (string, error)
	// DaemonState, when given, says how starting the client daemon stands
	// (comms-chat-team-wui starts it when it is not running, goframework
	// R115): "" once it runs; else what the page shows in its place, a
	// step ("Starting comms-chat-teamd…") or, failed, why. The page's
	// address then answers with that, and Retry, until the daemon runs.
	DaemonState func() (status string, failed bool)
	// Retry starts the daemon again after a failure (POST /daemon/retry).
	Retry func()
	// SignIn turns the launch link's sign-in on: off by default, every
	// request goes on without a session (Hosts and Origins still checked).
	SignIn bool
}

// Server is the web UI's handler.
type Server struct {
	handler http.Handler
	launch  *httpserver.Launch
}

// ServeHTTP serves a request.
func (thisRef *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	thisRef.handler.ServeHTTP(w, r)
}

// Link returns the page's address base ("http://127.0.0.1:7482/") with a
// new launch token, good once, for ten minutes; base itself with sign-in
// off.
func (thisRef *Server) Link(base string) (string, error) { return thisRef.launch.Link(base) }

// New returns the server. A name in Hosts that is not a Host value
// (host[:port]) is an error, and so is a server with no names: one
// listening off the loopback interface with no Hosts.
func New(config Config) (server *Server, err error) {
	target, err := url.Parse(config.Daemon)
	if err != nil || (target.Scheme != "ws" && target.Scheme != "wss") {
		return nil, fmt.Errorf("the daemon's address %q is not a ws:// or wss:// URL", config.Daemon)
	}
	if _, err := fs.Stat(config.Page, "index.html"); err != nil {
		return nil, err
	}
	// app.js keeps its name from build to build: none is hashed, each is
	// revalidated
	page, err := httpserver.Page(config.Page, httpserver.PageSettings{})
	if err != nil {
		return nil, err
	}
	defer func() { // Hosts and OriginsOf panic on a name that is not a Host value
		if problem := recover(); problem != nil {
			server, err = nil, fmt.Errorf("the web UI's names (listen %q, hosts %q): %v", config.Listen, config.Hosts, problem)
		}
	}()
	names := append(httpserver.LoopbackNames(config.Listen), config.Hosts...)
	if len(names) == 0 { // Hosts would refuse every request
		return nil, fmt.Errorf("the web UI's address %q is not on the loopback interface: give the names it is reached by in wui.hosts", config.Listen)
	}
	// PagePolicy is the page's: its scripts its own, files shown from the
	// blob: URLs it makes of what the daemon sends, its WebSocket at its own
	// origin
	if config.Token == nil {
		config.Token = func() (string, error) { return "", nil }
	}
	// the cookie named after the port: cookies are not kept to a port, so
	// two comms-chat-team-wui (two users') on one machine keep apart
	_, port, _ := net.SplitHostPort(config.Listen)
	launch, err := httpserver.NewLaunch(httpserver.LaunchSettings{Off: !config.SignIn, Cookie: "comms-chat-team-wui-" + port, Key: config.Key})
	if err != nil {
		return nil, err
	}
	origins := httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil), launch.Require)
	mux.Handle("GET /", daemonGate(config.DaemonState, page))
	// the page's typefaces, GoFramework UI and Code (goframework's
	// graphics-fonts/webfonts): each face's WOFF2 under /fonts/, and
	// /fonts/fonts.css, their @font-face rules, which the page links
	faces := webfonts.Default()
	mux.Handle("GET /fonts/", http.StripPrefix("/fonts/", webfonts.Handler(faces)))
	mux.Handle("GET /fonts/fonts.css", webfonts.Stylesheet("/fonts/", faces))
	// the browser asks for it on every page: without it, a 404 in the
	// page's console (the desk VM's browser round, 2026-11-12)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write([]byte(favicon))
	})
	if config.Retry != nil {
		mux.Handle("POST /daemon/retry", origins(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			config.Retry()
			http.Redirect(w, r, "/", http.StatusSeeOther)
		})))
	}
	// the emoji picker's emoji, goframework's table (emoji.go)
	mux.HandleFunc("GET /emoji.json", serveEmoji)
	mux.Handle("GET /clients", origins(proxy(target, config.Token, config.Log)))
	mux.HandleFunc("GET /sign-in", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "{\"on\":%t}\n", !launch.Off())
	})
	mux.Handle("POST /logout", origins(launch.Logout()))
	return &Server{handler: mux, launch: launch}, nil
}

// daemonGate serves the page, or, at its address while the client daemon
// is starting or could not be, a page saying so: a step, refreshed every
// two seconds; a failure with its reason, what to do by hand and Retry.
// No script: PagePolicy holds.
func daemonGate(state func() (string, bool), page http.Handler) http.Handler {
	if state == nil {
		return page
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, failed := "", false
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			status, failed = state()
		}
		if status == "" {
			page.ServeHTTP(w, r)
			return
		}
		var body strings.Builder
		body.WriteString("<!doctype html><meta charset=utf-8><title>comms-chat-team</title>")
		if failed {
			body.WriteString("<h1>comms-chat-team cannot reach its client daemon</h1><p>")
			body.WriteString(html.EscapeString(status))
			body.WriteString("</p><p>comms-chat-teamd runs the client side: it is started next to comms-chat-team-wui or from PATH, or as your user service. To set it up by hand: comms-chat-teamd setup --server &lt;address&gt; --handle &lt;you&gt;, then comms-chat-teamd serve.</p>")
			body.WriteString("<form method=post action=/daemon/retry><button>Retry</button></form>")
		} else {
			body.WriteString("<meta http-equiv=refresh content=2><h1>comms-chat-team</h1><p>")
			body.WriteString(html.EscapeString(status))
			body.WriteString("</p>")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, body.String())
	})
}

// proxy passes the page's WebSocket on to the daemon with the page's Origin
// as the browser sent it, so that the daemon's own check (its Origins: the
// same origins by default) refuses what Origins let through by mistake,
// 403, which comes back to the browser as it is; with the browser's
// address in Forwarded, browsers coming to this server directly; and with
// the daemon's token (token) in Authorization, the browser's Cookie,
// Authorization and token subprotocol dropped (R112).
func proxy(target *url.URL, token func() (string, error), log func(string, ...any)) http.Handler {
	upstream := *target
	upstream.Scheme = map[string]string{"ws": "http", "wss": "https"}[target.Scheme]
	forward := httpserver.Forward(httpserver.Proxies{})
	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme, request.Out.URL.Host, request.Out.URL.Path = upstream.Scheme, upstream.Host, upstream.Path
			request.Out.URL.RawPath = ""
			request.Out.Host = upstream.Host
			forward(request.Out, request.In)
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("Authorization")
			withoutTokens(request.Out.Header)
			if token, err := token(); err != nil {
				log("the daemon's token: %v", err)
			} else if token != "" {
				request.Out.Header.Set("Authorization", "Bearer "+token)
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log("passing a page's connection on to comms-chat-teamd: %v", err)
			http.Error(w, "comms-chat-teamd cannot be reached", http.StatusBadGateway)
		},
	}
}

// tokenSubprotocol begins a token subprotocol (app-spec's
// websocket.TokenSubprotocol), named here so that the web UI does not link
// the WebSocket transport for it.
const tokenSubprotocol = "bearer."

// withoutTokens takes a token subprotocol (websocket.TokenSubprotocol's
// "bearer.…") out of a handshake's Sec-WebSocket-Protocol: the browser's
// own token, if a page sent one, does not go on.
func withoutTokens(header http.Header) {
	kept := []string{}
	for _, value := range header.Values("Sec-WebSocket-Protocol") {
		for _, item := range strings.Split(value, ",") {
			if item = strings.TrimSpace(item); item != "" && !strings.HasPrefix(item, tokenSubprotocol) {
				kept = append(kept, item)
			}
		}
	}
	header.Del("Sec-WebSocket-Protocol")
	if len(kept) > 0 {
		header.Set("Sec-WebSocket-Protocol", strings.Join(kept, ", "))
	}
}

// favicon is a speech bubble, the page's icon.
const favicon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><path d="M6 5h20a3 3 0 0 1 3 3v12a3 3 0 0 1-3 3H14l-6 5v-5H6a3 3 0 0 1-3-3V8a3 3 0 0 1 3-3z" fill="#4a5bd4"/><g fill="#fff"><circle cx="11" cy="14" r="2"/><circle cx="16" cy="14" r="2"/><circle cx="21" cy="14" r="2"/></g></svg>`
