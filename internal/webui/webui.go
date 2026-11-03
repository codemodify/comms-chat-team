// Package webui serves the web UI's page, built from ../../web by
// web/build.sh into frontend/ and embedded: index.html and app.js, with
// the client daemon's WebSocket for the page at /clients beside them (one
// origin, one port). The page proves itself with the web token its link carries,
// which never reaches this handler (it is the link's fragment).
package webui

import (
	"embed"
	"io/fs"
	"net/http"

	httpserver "goframework.io/networking-http-server"
)

//go:embed frontend/index.html frontend/app.js frontend/app.js.map
var files embed.FS

// Handler serves the page, and clients (clienthost's Handler: the
// WebSocket the page connects to) at /clients.
func Handler(clients http.Handler) http.Handler {
	page, _ := fs.Sub(files, "frontend")
	mux := httpserver.NewMux(httpserver.Recover(nil))
	mux.Handle("GET /clients", clients)
	mux.Handle("GET /", securityHeaders(http.FileServerFS(page)))
	return mux
}

// securityHeaders keeps the page from being framed, and its scripts and
// connections to its own origin (its WebSocket's too).
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Files are read through the client daemon's WebSocket and shown from
		// blob: URLs the page makes.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
