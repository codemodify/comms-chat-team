// Package clientconf is the settings of the client side, which the client
// daemon and the UIs share: the daemon reads where to serve the UIs, the
// UIs read the same to find it (comms-chat-team-wui, where it serves the
// page and where the daemon takes the page's connection).
package clientconf

import (
	"fmt"
	"path/filepath"
	"strings"

	"goframework.io/app-spec/protocol"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	httpserver "goframework.io/networking-http-server"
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
	// Web is "off" for no web UI: the daemon then takes no web pages'
	// connections, and comms-chat-team-wui does not start. It was where the
	// daemon served the page before comms-chat-team-wui did: such an
	// address is read as WUI.Listen when that is not given.
	Web string `json:"web,omitempty"`
	// WebClients is the daemon's WebSocket for the web UI's pages, which
	// comms-chat-team-wui passes each page's connection on to:
	// ws://127.0.0.1:7481/clients by default. It admits the web token
	// only, from the pages of Origins.
	WebClients string `json:"webClients,omitempty"`
	// Origins are the web UI's pages' origins, which may connect: by
	// default those of WUI's address and names (httpserver.OriginsOf), the
	// rule comms-chat-team-wui keeps too.
	Origins []string `json:"origins,omitempty"`
	// WUI is where comms-chat-team-wui serves the page.
	WUI WUI `json:"wui"`
}

// WUI is where comms-chat-team-wui serves the page.
type WUI struct {
	// Listen is its address: 127.0.0.1:7482 by default.
	Listen string `json:"listen,omitempty"`
	// Hosts are more names the page is reached by ("chat.lan:7482"),
	// beyond Listen's and, on the loopback interface, localhost's: any
	// other is refused, as a site pointed at this machine would be.
	Hosts []string `json:"hosts,omitempty"`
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
	if loaded.WUI.Listen == "" {
		loaded.WUI.Listen = "127.0.0.1:7482"
		if loaded.Web != "" && loaded.Web != "off" { // the page's address, from before comms-chat-team-wui
			loaded.WUI.Listen = loaded.Web
		}
	}
	if loaded.WebClients == "" {
		loaded.WebClients = "ws://127.0.0.1:7481/clients"
	}
	if len(loaded.Origins) == 0 && loaded.Web != "off" {
		origins, err := webOrigins(loaded.WUI)
		if err != nil {
			return loaded, err
		}
		loaded.Origins = origins
	}
	return loaded, nil
}

// webOrigins are the origins of the web UI's pages, given where
// comms-chat-team-wui serves them: an error for a name that is not a Host
// value (host[:port]).
func webOrigins(wui WUI) (list []string, err error) {
	defer func() { // OriginsOf panics on such a name
		if problem := recover(); problem != nil {
			list, err = nil, fmt.Errorf("the web UI's names (wui.listen %q, wui.hosts %q): %v", wui.Listen, wui.Hosts, problem)
		}
	}()
	return httpserver.OriginsOf(wui.Listen, wui.Hosts...), nil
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

// WebURL is the web UI's link, with its token: comms-chat-team-wui's
// address.
func (thisRef Loaded) WebURL(token string) string {
	host := thisRef.WUI.Listen
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	return "http://" + host + "/#token=" + token
}
