// Package webui is comms-chat-team-wui's HTTP side: it serves the web UI's
// page, built from ../../web by web/build.sh into frontend/ and embedded
// (index.html and app.js), and passes the page's WebSocket, at /clients
// beside it (one origin, one port), on to the client daemon's own
// (clientconf's WebClients), as office-calculator-wui and commander-wui
// do.
//
// Every request needs a session (httpserver.Launch, goframework R112): the
// person opens a link carrying a launch token (Link; comms-chat-team-wui
// link, comms-chat-teamd web), good once, for ten minutes, which the
// browser exchanges for a session cookie (HttpOnly, SameSite=Strict, named
// after the port); POST /logout ends it, and the page's WebSocket with it.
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
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	httpserver "goframework.io/networking-http-server"
)

//go:embed frontend/index.html frontend/app.js frontend/app.js.map
var embedded embed.FS

// Files are the page's files: index.html, app.js and its map.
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
// new launch token, good once, for ten minutes.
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
	launch, err := httpserver.NewLaunch(httpserver.LaunchSettings{Cookie: "comms-chat-team-wui-" + port, Key: config.Key})
	if err != nil {
		return nil, err
	}
	origins := httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil), launch.Require)
	mux.Handle("GET /", page)
	mux.Handle("GET /clients", origins(proxy(target, config.Token, config.Log)))
	mux.Handle("POST /logout", origins(launch.Logout()))
	return &Server{handler: mux, launch: launch}, nil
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
