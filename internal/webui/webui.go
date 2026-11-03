// Package webui serves the web UI's page, built from ../../web by
// web/build.sh into frontend/ and embedded: index.html, app.js, and
// config.json, which tells the page where the client daemon's WebSocket
// for it is. The page proves itself with the web token its link carries,
// which never reaches this handler (it is the link's fragment).
package webui

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	httpserver "goframework.io/networking-http-server"
)

//go:embed frontend/index.html frontend/app.js frontend/app.js.map
var files embed.FS

// Handler serves the page; clients is the WebSocket the page connects to.
func Handler(clients string) http.Handler {
	page, _ := fs.Sub(files, "frontend")
	config, _ := json.Marshal(map[string]string{"clients": clients})
	mux := httpserver.NewMux(httpserver.Recover(nil))
	mux.HandleFunc("GET /config.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(config)
	})
	mux.Handle("GET /", securityHeaders(http.FileServerFS(page)))
	return mux
}

// securityHeaders keeps the page from being framed, and its scripts and
// connections to its own origin and the client daemon's loopback.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Files are read through the client daemon's WebSocket and shown from
		// blob: URLs the page makes.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; style-src 'self' 'unsafe-inline'; connect-src 'self' ws://127.0.0.1:* ws://localhost:*; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
