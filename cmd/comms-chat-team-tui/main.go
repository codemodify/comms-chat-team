// Command comms-chat-team-tui is the terminal UI: it talks to the client
// daemon (comms-chat-teamd serve) on this machine, over its Unix socket,
// as the desktop and web UIs do.
//
//	comms-chat-team-tui [--config file] [--daemon unix:///…/client.sock]
//
// The daemon's address is read from the client side's settings
// (comms-chat-teamd.json in the user's config folder for
// "comms-chat-team"), unless --daemon gives it.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/tui"
	client "goframework.io/app-plugin/client"
	_ "goframework.io/app-spec/protocol/transport/websocket" // a daemon reached at ws://
	ui "goframework.io/terminal-ui"
	"goframework.io/trycatch"
)

// Version is the terminal UI's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "0.0.1"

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

	loaded, err := clientconf.Load(*configFile)
	if err != nil {
		fail(err)
	}
	address := *daemon
	if address == "" {
		address = loaded.DaemonAddress()
	}
	// the socket needs no token (only this user reaches it); a WebSocket,
	// which every user of the machine reaches, the daemon's
	// (comms-chat-teamd.token), unless one is given
	presented, err := loaded.DaemonToken(address, *token)
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	// Reconnect: the UI stays up while the daemon restarts, following on
	// from the last update it had. The updates go to the UI once it is made.
	following := &clientapi.Following{}
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "tui", Version: Version, Token: presented, Reconnect: true,
		Reload: following.Reload, Connected: following.Connected}, following.Parts()...)
	cancel()
	if err != nil {
		fail(fmt.Errorf("reaching the client daemon at %s (is comms-chat-teamd serve running?): %w", address, err))
	}
	defer connection.Close()

	app := ui.New(ui.Options{Mouse: ui.MouseClicks, Title: "comms-chat-team"})
	view := tui.New(app, clientapi.NewClient(connection))
	following.Set(view)
	app.Do(view.Start)
	if err := app.Run(view.Root()); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "comms-chat-team-tui:", err)
	os.Exit(1)
}
