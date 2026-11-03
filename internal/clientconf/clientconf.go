// Package clientconf is the settings of the client side, which the client
// daemon and the UIs share: the daemon reads where to serve the UIs, the
// UIs read the same to find it.
package clientconf

import (
	"path/filepath"
	"strings"

	"goframework.io/app-spec/protocol"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	disk "goframework.io/vfs-source-disk"
)

// Places names the user's folders the client side keeps: settings in
// <config>/comms-chat-team, the cache in <data>/comms-chat-team, the
// sockets in <runtime>/comms-chat-team.
const Places = "comms-chat-team"

// File is the settings file's name in the config folder.
const File = "comms-chat-teamd.json"

// Environment is the prefix of the settings in the environment.
const Environment = "COMMS_CHAT_TEAMD"

// Config is the client side's settings.
type Config struct {
	// Server is the server daemon's address; Token this device's token;
	// TLS the files of the server's authorities, when not the system's.
	Server string            `json:"server,omitempty"`
	Token  string            `json:"token,omitempty" config:"token,secret"`
	TLS    protocol.TLSFiles `json:"tls,omitempty"`
	// Cache is the cache's file; cache.db in the data folder by default.
	Cache string `json:"cache,omitempty"`
	// Listen are the addresses the terminal and desktop UIs connect to,
	// admitted as this user's: a Unix socket in the runtime folder by
	// default.
	Listen []string `json:"listen,omitempty"`
	// Web is where the web UI's page is served (127.0.0.1:7482 by
	// default; "off" serves none), with the WebSocket it connects to at
	// /clients on the same port, admitted by the web token only; Origins
	// are the pages' origins it takes (the page's own by default).
	Web     string   `json:"web,omitempty"`
	Origins []string `json:"origins,omitempty"`
	// WebClients was the page's WebSocket's own address; it is the page's
	// server's now, and this is read and left unused.
	WebClients string `json:"webClients,omitempty"`
}

// Loaded is the settings, with the defaults filled in, and where they are.
type Loaded struct {
	Config
	Places disk.Places
	// File is the settings file read (or to write).
	File string
}

// Load reads the settings: the file given, else the one in the user's
// config folder, then the environment.
func Load(file string) (Loaded, error) {
	places, err := disk.UserPlaces(Places)
	if err != nil {
		return Loaded{}, err
	}
	if file == "" {
		file = filepath.Join(places.Config, File)
	}
	loaded := Loaded{Places: places, File: file}
	if _, err := config.Load(&loaded.Config, source.Open(file), source.Environment(Environment)); err != nil {
		return loaded, err
	}
	if loaded.Cache == "" {
		loaded.Cache = filepath.Join(places.Data, "cache.db")
	}
	if len(loaded.Listen) == 0 {
		loaded.Listen = []string{"unix://" + filepath.ToSlash(filepath.Join(places.Runtime, "client.sock"))}
	}
	if loaded.Web == "" {
		loaded.Web = "127.0.0.1:7482"
	}
	if len(loaded.Origins) == 0 && loaded.Web != "off" {
		_, port, _ := strings.Cut(loaded.Web, ":")
		loaded.Origins = []string{"http://127.0.0.1:" + port, "http://localhost:" + port}
	}
	return loaded, nil
}

// DaemonAddress is where a UI on this machine reaches the daemon: its Unix
// socket, else its first address.
func (thisRef Loaded) DaemonAddress() string {
	for _, listen := range thisRef.Listen {
		if strings.HasPrefix(listen, "unix://") {
			return listen
		}
	}
	return thisRef.Listen[0]
}

// WebTokenFile is where the web token is kept: the secret the web UI's
// link carries, so that a page is this user's and no other's on the
// machine.
func (thisRef Loaded) WebTokenFile() string { return filepath.Join(thisRef.Places.State, "web-token") }

// WebURL is the web UI's link, with its token.
func (thisRef Loaded) WebURL(token string) string {
	host := thisRef.Web
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	return "http://" + host + "/#token=" + token
}
