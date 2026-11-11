// Package webui is comms-chat-team-wui's HTTP side: it serves the web UI's
// page, built from ../../web by web/build.sh into frontend/ and embedded
// (index.html and app.js), and passes the page's WebSocket, at /clients
// beside it (one origin, one port), on to the client daemon's own
// (clientconf's WebClients), as office-calculator-wui and commander-wui
// do. The page proves itself to the daemon with the web token its link
// carries, which never reaches this handler as such: it is the link's
// fragment, and the page sends it in the WebSocket's handshake, which
// goes on as it is.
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
	"net/http"
	"net/http/httputil"
	"net/url"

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
}

// New returns the server's handler. A name in Hosts that is not a Host
// value (host[:port]) is an error, and so is a server with no names: one
// listening off the loopback interface with no Hosts.
func New(config Config) (handler http.Handler, err error) {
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
			handler, err = nil, fmt.Errorf("the web UI's names (listen %q, hosts %q): %v", config.Listen, config.Hosts, problem)
		}
	}()
	names := append(httpserver.LoopbackNames(config.Listen), config.Hosts...)
	if len(names) == 0 { // Hosts would refuse every request
		return nil, fmt.Errorf("the web UI's address %q is not on the loopback interface: give the names it is reached by in wui.hosts", config.Listen)
	}
	// PagePolicy is the page's: its scripts its own, files shown from the
	// blob: URLs it makes of what the daemon sends, its WebSocket at its own
	// origin
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(""), httpserver.Recover(nil))
	mux.Handle("GET /", page)
	mux.Handle("GET /clients", httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)(proxy(target, config.Log)))
	return mux, nil
}

// proxy passes the page's WebSocket on to the daemon with the page's Origin
// and its token (in Sec-WebSocket-Protocol) as the browser sent them, so
// that the daemon's own checks (its Origins: the same origins by default;
// the web token) refuse what Origins let through by mistake, 403 or 401,
// which comes back to the browser as it is; and with the browser's address
// in Forwarded, browsers coming to this server directly.
func proxy(target *url.URL, log func(string, ...any)) http.Handler {
	upstream := *target
	upstream.Scheme = map[string]string{"ws": "http", "wss": "https"}[target.Scheme]
	forward := httpserver.Forward(httpserver.Proxies{})
	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme, request.Out.URL.Host, request.Out.URL.Path = upstream.Scheme, upstream.Host, upstream.Path
			request.Out.URL.RawPath = ""
			request.Out.Host = upstream.Host
			forward(request.Out, request.In)
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log("passing a page's connection on to comms-chat-teamd: %v", err)
			http.Error(w, "comms-chat-teamd cannot be reached", http.StatusBadGateway)
		},
	}
}
