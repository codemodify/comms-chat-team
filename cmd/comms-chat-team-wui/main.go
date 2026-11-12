// Command comms-chat-team-wui is the web UI: it serves the page, which
// shows the client daemon's org in a browser (as the terminal and desktop
// UIs show it), on the loopback interface by default, and passes the
// page's WebSocket on to the client daemon (comms-chat-teamd serve).
//
//	comms-chat-team-wui [--config file]
//
// It reads the client side's settings, as the other UIs do
// (comms-chat-teamd.json in the user's config folder for
// "comms-chat-team", and COMMS_CHAT_TEAMD_* in the environment): "wui"
// says where it serves the page (listen, 127.0.0.1:7482 by default) and
// the names it is reached by (hosts), "webClients" where the daemon takes
// the page's connection (ws://127.0.0.1:7481/clients). The daemon takes
// the origins of the same names by default, so both keep one rule.
// comms-chat-teamd web prints the page's link, with this machine's web
// token.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/webui"
	app "goframework.io/app-as-service"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
)

// Version is the web UI's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "0.0.1"

func main() {
	configFile := flag.String("config", "", "the client side's settings file, instead of the one in the user's config folder")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("comms-chat-team-wui", Version)
		return
	}
	loaded, err := clientconf.Load(*configFile)
	if err != nil {
		fail(err)
	}
	if loaded.Web == "off" {
		fail(errors.New("the web UI is off (\"web\": \"off\" in the settings)"))
	}

	var listener net.Listener
	var web *httpserver.Server
	app.Run(app.App[clientconf.Config]{
		Name:    "comms-chat-team-wui",
		Version: Version,
		Config:  loaded.Config,
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[clientconf.Config]) error {
			settings := a.Config()
			handler, err := webui.New(webui.Config{Daemon: settings.WebClients, Page: webui.Files, Log: a.Log.Warningf,
				Listen: settings.WUI.Listen, Hosts: settings.WUI.Hosts})
			if err != nil {
				return err
			}
			if listener, err = net.Listen("tcp", settings.WUI.Listen); err != nil {
				return fmt.Errorf("serving the web UI at %s: %w", settings.WUI.Listen, err)
			}
			web = &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
			a.Log.Infof("serving the web UI at http://%s/ (comms-chat-teamd web prints its link), comms-chat-teamd at %s", listener.Addr(), settings.WebClients)
			return nil
		},
		Run: func(ctx context.Context, a *app.Context[clientconf.Config]) error {
			return web.Serve(listener) // nil once Stop began
		},
		Stop: func(ctx context.Context, a *app.Context[clientconf.Config]) error {
			return web.Shutdown(ctx)
		},
	})
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "comms-chat-team-wui:", err)
	os.Exit(1)
}
