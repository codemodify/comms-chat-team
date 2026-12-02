// Command comms-chat-team is the desktop UI, on goframework.io's
// desktop-ui: it talks to the client daemon (comms-chat-teamd serve) on
// this machine, over its Unix socket, as the terminal and web UIs do.
//
//	comms-chat-team [--config file] [--daemon unix:///…/client.sock] [--light]
//	comms-chat-team --headless shot.png   # paints offscreen once the org is read, writes the PNG
//
// It starts comms-chat-teamd when it is not running (the user's service,
// else the program next to this one or on PATH: goframework's
// app-plugin/client/ensure, R115), saying so in the window, and why when
// it cannot, with Retry.
//
// The look is Breeze light (the owner's light default for every app,
// 2026-11-15) until a theme is picked in Settings › Appearance, kept in
// comms-chat-team-gui-theme.json in the client side's settings folder
// (goframework R218, desktop-ui-widgets/owntheme); "Use the shared theme"
// there gives the window the look every desktop-ui program on the machine
// shares (look.json). What the pick leaves out (corners, icons, fonts)
// follows look.json while it changes.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/gui"
	"github.com/codemodify/comms-chat-team/internal/startd"
	client "goframework.io/app-plugin/client"
	_ "goframework.io/app-spec/protocol/transport/websocket" // a daemon reached at ws://
	ui "goframework.io/desktop-ui"
	_ "goframework.io/desktop-ui-platform-all" // Wayland and X11, Win32 or AppKit
	_ "goframework.io/desktop-ui-text-complex" // shaping, right-to-left text, colour emoji, font fallback
	_ "goframework.io/desktop-ui-themes-all"   // every theme, for Settings › Appearance (the owner: the full list in every app), Breeze light the default
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

// Version is the desktop UI's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

func main() {
	style.UseToolIcons() // its bars, menus and buttons draw the toolkit's tool icons
	configFile := flag.String("config", "", "the client side's settings file, instead of the one in the user's config folder")
	daemon := flag.String("daemon", "", "the client daemon's address, instead of the one the settings give")
	token := flag.String("token", "", "the token the client daemon admits a ws:// UI by, instead of the one in comms-chat-teamd.token in the user's runtime folder")
	light := flag.Bool("light", false, "start with the light look")
	headless := flag.String("headless", "", "paint offscreen once the org is read, write this PNG and exit")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("comms-chat-team-gui", Version)
		return
	}

	for _, note := range []string{style.MissingThemeNote(style.LoadAppearance().Name)} {
		if note != "" {
			fmt.Fprintln(os.Stderr, "comms-chat-team:", note)
		}
	}
	var look style.LookAndFeel = style.LoadAppearance().Look()
	if *light {
		look = style.WithTheme(look, style.ThemeLight)
	}
	themeFile, err := gui.ThemeFile()
	if err != nil {
		fail(err)
	}
	a := ui.New(ui.Options{Look: look, Theme: gui.StartTheme(themeFile), Headless: *headless != "", WatchLook: true, AppID: "comms-chat-team"})
	// No window-menu button in the caption desktop-ui draws (the suite's
	// title bars, the owner 2026-11-14): the gear and the caption buttons.
	a.SetHideWindowMenu(true)
	gui.Version = Version
	win, err := a.NewWindow(platform.WindowOptions{Title: "comms-chat-team", Width: 1200, Height: 700, MinWidth: 900, MinHeight: 520})
	if err != nil {
		fail(err)
	}
	// Desktop notifications (the notification portal, or the desktop's
	// server); a click on one opens its conversation.
	notifier := platform.NewNotifier(platform.NotifierOptions{AppName: "comms-chat-team", DesktopEntry: "comms-chat-team"})

	// The window first, then the daemon: started when it is not running
	// (goframework R115), then connected; the window says each step, and
	// why it failed, with Retry.
	var (
		connection *client.Connection
		view       *gui.GUI
		failure    error
		connect    func()
	)
	connect = func() {
		failure = nil
		win.SetContent(gui.Startup("Connecting to comms-chat-teamd…"))
		go func() {
			loaded, address, presented, err := target(*configFile, *daemon, *token)
			if err == nil {
				err = startd.Ensure(context.Background(), loaded, *configFile, address, func() {
					a.Post(func() { win.SetContent(gui.Startup(startd.Starting)) })
				})
			}
			// Reconnect: the window stays up while the daemon restarts,
			// following on from the last update it had. The updates go to
			// the view once it is made.
			following := &clientapi.Following{}
			var made *client.Connection
			if err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				made, err = client.Connect(ctx, client.Options{Address: address, Name: "desktop", Version: Version, Token: presented, Reconnect: true,
					Reload: following.Reload, Connected: following.Connected}, following.Parts()...)
				cancel()
				if err != nil {
					err = fmt.Errorf("reaching the client daemon at %s: %w", address, err)
				}
			}
			a.Post(func() {
				if err != nil {
					failure = err
					win.SetContent(gui.StartupFailed(err.Error(), connect))
					return
				}
				connection = made
				view = gui.New(clientapi.NewClient(connection), a.Post)
				view.SetWindow(win)
				if stateFile, err := gui.StateFile(); err == nil {
					view.SetStateFile(stateFile)
				}
				view.SetAppearance(a, themeFile)
				following.Set(view)
				view.SetNotifier(func(title, body string, open func()) {
					notifier.Send(platform.DesktopNotification{Title: title, Body: body, IconName: "mail-message-new",
						Actions:    []platform.NotificationAction{{ID: "open", Label: "Open"}},
						OnActivate: func(string) { a.Post(open); win.Raise() },
					})
				})
				win.SetContent(view.Root())
				view.Start()
			})
		}()
	}
	connect()
	defer func() {
		if view != nil {
			view.Close()
		}
		if connection != nil {
			connection.Close()
		}
	}()

	if *headless != "" {
		// No run loop offscreen: run what the view posts until it shows
		// the org, then paint.
		deadline := time.Now().Add(30 * time.Second)
		for failure == nil && (view == nil || !view.Ready()) && time.Now().Before(deadline) {
			a.DrainPosted()
			time.Sleep(20 * time.Millisecond)
		}
		a.DrainPosted()
		if err := win.WritePNG(*headless); err != nil {
			fail(err)
		}
		fmt.Println("wrote", *headless)
		if failure != nil {
			fail(failure)
		}
		return
	}
	if err := a.Run(); err != nil {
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
	fmt.Fprintln(os.Stderr, "comms-chat-team:", err)
	os.Exit(1)
}
