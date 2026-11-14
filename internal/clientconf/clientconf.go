// Package clientconf is the settings of the client side, which the client
// daemon and the UIs share: the daemon reads where to serve the UIs, the
// UIs read the same to find it (comms-chat-team-wui, where it serves the
// page and where the daemon takes the page's connection).
package clientconf

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"

	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"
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
	// Listen are the addresses the terminal and desktop UIs connect to: a
	// Unix socket in the runtime folder by default, which admits this
	// user's programs; any other (ws://) wants the daemon's token
	// (TokenFile's).
	Listen []string `json:"listen,omitempty"`
	// Web is "off" for no web UI: the daemon then takes no web pages'
	// connections, and comms-chat-team-wui does not start. It was where the
	// daemon served the page before comms-chat-team-wui did: such an
	// address is read as WUI.Listen when that is not given.
	Web string `json:"web,omitempty"`
	// WebClients is the daemon's WebSocket for the web UI's pages, which
	// comms-chat-team-wui passes each page's connection on to:
	// ws://127.0.0.1:7481/clients by default. It admits the daemon's token
	// only (TokenFile's, which comms-chat-team-wui presents), from the
	// pages of Origins.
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
	// SignIn turns on comms-chat-team-wui's launch-link sign-in
	// (comms-chat-team-wui --sign-in does too): off by default, any user
	// account on this machine reaches the page; on, only the person given
	// a link, who can sign out. Turn it on where the machine's other
	// accounts are not trusted. It is not the team server's sign-in.
	SignIn bool `json:"signIn,omitempty"`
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

// TokenFile is the daemon's token file's name in the runtime folder: the
// token the user's programs present over a WebSocket of the daemon's
// (webClients, a ws:// in listen), which every user of the machine
// reaches; its Unix socket needs none (goframework R112).
const TokenFile = "comms-chat-teamd.token"

// KeyFile holds the key comms-chat-team-wui's launch links are signed
// with, in the runtime folder, so that comms-chat-team-wui link and
// comms-chat-teamd web make links the running comms-chat-team-wui takes.
const KeyFile = "comms-chat-team-wui.key"

// Token is the token the daemon admits its WebSocket clients by: the one
// in TokenFile in the runtime folder, made when missing (app-spec's
// transport.TokenFile: only the user may read it). It is the daemon's
// local secret, not this device's token on the server (Token).
func (thisRef Loaded) Token() (string, error) {
	return transport.TokenFile(filepath.Join(thisRef.Places.Runtime, TokenFile))
}

// DaemonToken is the token a UI presents to the daemon at address: given,
// when one is; none for a Unix socket, which only the user reaches and
// which admits the user's programs without one (a token there is checked,
// and a wrong one refused); else Token's.
func (thisRef Loaded) DaemonToken(address, given string) (string, error) {
	if given != "" || strings.HasPrefix(address, "unix://") {
		return given, nil
	}
	return thisRef.Token()
}

// LaunchKey is the key comms-chat-team-wui's launch links are signed with:
// KeyFile's in the runtime folder, made when missing, only the user may
// read it.
func (thisRef Loaded) LaunchKey() ([]byte, error) {
	key, err := transport.TokenFile(filepath.Join(thisRef.Places.Runtime, KeyFile))
	return []byte(key), err
}

// PageAddress is the web UI's address for a link, from where it listens
// (WUI.Listen): an address of every interface (0.0.0.0, ::, none) is
// reached at 127.0.0.1.
func (thisRef Loaded) PageAddress() string {
	host, port, err := net.SplitHostPort(thisRef.WUI.Listen)
	if err != nil {
		return "http://" + thisRef.WUI.Listen + "/"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}

// LaunchLink is a new link to the web UI, signed with LaunchKey's key:
// good once, for ten minutes, while comms-chat-team-wui runs
// (networking-http-server's Launch). With sign-in off (WUI.SignIn, the
// default), the page's plain address: no key made.
func (thisRef Loaded) LaunchLink() (string, error) {
	if !thisRef.WUI.SignIn {
		return thisRef.PageAddress(), nil
	}
	key, err := thisRef.LaunchKey()
	if err != nil {
		return "", err
	}
	return httpserver.LaunchLink(key, thisRef.PageAddress())
}
