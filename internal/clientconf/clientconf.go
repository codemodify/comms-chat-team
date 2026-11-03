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
	// Listen are the addresses the UIs connect to: a Unix socket in the
	// runtime folder and ws://127.0.0.1:7481/clients by default.
	Listen []string `json:"listen,omitempty"`
	// Origins are the web UI pages' origins allowed to connect.
	Origins []string `json:"origins,omitempty"`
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
		loaded.Listen = []string{
			"unix://" + filepath.ToSlash(filepath.Join(places.Runtime, "client.sock")),
			"ws://127.0.0.1:7481/clients",
		}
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
