// Command comms-chat-team-tui is the terminal UI: it talks to the client
// daemon (comms-chat-teamd serve) on this machine, over its Unix socket,
// as the desktop and web UIs do.
//
//	comms-chat-team-tui [--config file] [--daemon unix:///…/client.sock]
//
// The daemon's address is read from the client side's settings
// (comms-chat-teamd.json in the user's config folder for
// "comms-chat-team"), unless --daemon gives it. It starts comms-chat-teamd
// when it is not running (the user's service, else the program next to
// this one or on PATH: goframework's app-plugin/client/ensure, R115),
// saying so on the screen, and why when it cannot, with Retry.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/layout"
	"github.com/codemodify/comms-chat-team/internal/startd"
	"github.com/codemodify/comms-chat-team/internal/tui"
	client "goframework.io/app-plugin/client"
	_ "goframework.io/app-spec/protocol/transport/websocket" // a daemon reached at ws://
	ui "goframework.io/terminal-ui"
	"goframework.io/trycatch"
	disk "goframework.io/vfs-source-disk"
)

// Version is the terminal UI's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

func main() {
	trycatch.OnPanic(func(p trycatch.Panic) { fmt.Fprintln(os.Stderr, p) })
	trycatch.Run(run)
}

func run() {
	configFile := flag.String("config", "", "the client side's settings file, instead of the one in the user's config folder")
	daemon := flag.String("daemon", "", "the client daemon's address, instead of the one the settings give")
	token := flag.String("token", "", "the token the client daemon admits a ws:// UI by, instead of the one in comms-chat-teamd.token in the user's runtime folder")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("comms-chat-team-tui", Version)
		return
	}

	// The screen first, then the daemon: started when it is not running
	// (goframework R115), then connected; the screen says each step, and
	// why it failed, with Retry.
	// The terminal UI's look in the user's config folder, beside the GUI's
	// theme; what it remembers (the rail's pane, its recent searches) in
	// the data folder, beside the GUI's (the owner, 2026-11-26: state is
	// not a setting; an earlier version's file in the config folder moved
	// there once); Light until Dark is picked (Settings › Appearance).
	stateFile, themeFile := "", ""
	if places, err := disk.UserPlaces(clientconf.Places); err == nil {
		stateFile = filepath.Join(places.Data, "comms-chat-team-tui-state.json")
		themeFile = filepath.Join(places.Config, "comms-chat-team-tui-theme.json")
		layout.Move(filepath.Join(places.Config, "comms-chat-team-tui-state.json"), stateFile)
	}
	app := ui.New(ui.Options{Mouse: ui.MouseClicks, Title: "comms-chat-team", Theme: tui.StartTheme(themeFile, stateFile)})
	tui.TerminalKeys(app)
	host := tui.NewHost("Connecting to comms-chat-teamd…")
	var connection *client.Connection
	defer func() {
		if connection != nil {
			connection.Close()
		}
	}()
	var connect func()
	connect = func() {
		host.Starting("Connecting to comms-chat-teamd…")
		app.Go(func(ctx context.Context) {
			loaded, address, presented, err := target(*configFile, *daemon, *token)
			if err == nil {
				err = startd.Ensure(ctx, loaded, *configFile, address, func() {
					app.Do(func() { host.Starting(startd.Starting) })
				})
			}
			// Reconnect: the UI stays up while the daemon restarts,
			// following on from the last update it had. The updates go to
			// the view once it is made.
			following := &clientapi.Following{}
			var made *client.Connection
			if err == nil {
				dial, cancel := context.WithTimeout(ctx, 10*time.Second)
				made, err = client.Connect(dial, client.Options{Address: address, Name: "tui", Version: Version, Token: presented, Reconnect: true,
					Reload: following.Reload, Connected: following.Connected}, following.Parts()...)
				cancel()
				if err != nil {
					err = fmt.Errorf("reaching the client daemon at %s: %w", address, err)
				}
			}
			app.Do(func() {
				if err != nil {
					host.Failed(err.Error(), connect)
					return
				}
				connection = made
				tui.Version = Version
				view := tui.New(app, clientapi.NewClient(connection))
				if stateFile != "" {
					view.SetStateFile(stateFile)
					view.SetThemeFile(themeFile)
				}
				following.Set(view)
				host.Show(view.Root())
				view.Start()
			})
		})
	}
	app.Do(connect)
	if err := app.Run(host.Root()); err != nil {
		fail(err)
	}
}

// target is where the daemon is, from the settings unless --daemon gives
// it, and the token to present there: none for the socket (only this user
// reaches it); for a WebSocket, which every user of the machine reaches,
// the daemon's (comms-chat-teamd.token), unless one is given.
func target(configFile, daemon, token string) (clientconf.Loaded, string, string, error) {
	loaded, err := clientconf.Load(configFile)
	if err != nil {
		return loaded, "", "", fmt.Errorf("the settings: %w", err)
	}
	address := daemon
	if address == "" {
		address = loaded.DaemonAddress()
	}
	presented, err := loaded.DaemonToken(address, token)
	return loaded, address, presented, err
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "comms-chat-team-tui:", err)
	os.Exit(1)
}
