// Command comms-chat-team-wui is the web UI: it serves the page, which
// shows the client daemon's org in a browser (as the terminal and desktop
// UIs show it), on the loopback interface by default, and passes the
// page's WebSocket on to the client daemon (comms-chat-teamd serve).
//
//	comms-chat-team-wui [--config file] [--sign-in]
//	comms-chat-team-wui [--config file] [--sign-in] link   prints a new link to the page
//	comms-chat-team-wui [--config file] [--sign-in] open   opens a new link in the default browser
//
// It reads the client side's settings, as the other UIs do
// (comms-chat-teamd.json in the user's config folder for
// "comms-chat-team", and COMMS_CHAT_TEAMD_* in the environment): "wui"
// says where it serves the page (listen, 127.0.0.1:7482 by default) and
// the names it is reached by (hosts), "webClients" where the daemon takes
// the page's connection (ws://127.0.0.1:7481/clients). The daemon takes
// the origins of the same names by default, so both keep one rule.
//
// Sign-in is off by default (the owner, 2026-11-14): the page is at
// http://127.0.0.1:7482/ for every user account on the machine, while the
// Hosts and Origins checks keep other sites' pages out; link prints that
// address and open opens it. With "signIn": true in "wui"
// (COMMS_CHAT_TEAMD_WUI__SIGNIN=true), or --sign-in, the page is for the
// person given its link: a launch link, good once, for ten minutes, which
// the browser exchanges for a session
// (goframework.io/networking-http-server's Launch), ended after 12 hours
// unused or 7 days at most (the page has no Sign out, the owner
// 2026-11-14). comms-chat-team-wui prints one at start when its output is a
// terminal; while it runs, link prints a new one (as comms-chat-teamd web
// does) and open opens one, through a page in the user's runtime folder,
// so that the link is on no command line (give them --sign-in too when
// the server was given it). This is not the team server's sign-in, which
// the page does as before. The links are signed with the key in comms-chat-team-wui.key
// in the runtime folder, which only the user may read. The page's
// connection goes on to the daemon with the daemon's token
// (comms-chat-teamd.token beside it), never the browser's cookie.
//
// It starts comms-chat-teamd when it is not running (the user's service,
// else the program next to this one or on PATH: goframework's
// app-plugin/client/ensure, R115); until it runs, the page's address says
// how that stands, and why it failed, with Retry, and the program serves
// on.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/startd"
	"github.com/codemodify/comms-chat-team/internal/webui"
	app "goframework.io/app-as-service"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
	open "goframework.io/system-open"
)

// Version is the web UI's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "0.0.1"

func main() {
	configFile := flag.String("config", "", "the client side's settings file, instead of the one in the user's config folder")
	version := flag.Bool("version", false, "print the version and exit")
	signIn := flag.Bool("sign-in", false, "turn on the launch link's sign-in (\"signIn\" in \"wui\"): only the person given a link reaches the page")
	flag.Parse()
	if *version {
		fmt.Println("comms-chat-team-wui", Version)
		return
	}
	loaded, err := clientconf.Load(*configFile)
	if err != nil {
		fail(err)
	}
	loaded.WUI.SignIn = loaded.WUI.SignIn || *signIn
	if loaded.Web == "off" {
		fail(errors.New("the web UI is off (\"web\": \"off\" in the settings)"))
	}
	if flag.NArg() == 1 && (flag.Arg(0) == "link" || flag.Arg(0) == "open") {
		var server []string // what the server started for "open" needs of the flags
		if *configFile != "" {
			server = append(server, "--config", *configFile)
		}
		if *signIn {
			server = append(server, "--sign-in")
		}
		if err := giveLink(flag.Arg(0), loaded, server...); err != nil {
			fail(err)
		}
		return
	} else if flag.NArg() > 0 {
		fail(fmt.Errorf("%q: the commands are link and open", flag.Arg(0)))
	}

	var listener net.Listener
	var web *httpserver.Server
	// the client daemon, started when it is not running (goframework
	// R115): the page says how that stands, and why it failed, with Retry;
	// this program serves on meanwhile
	daemon := &daemonState{status: "Connecting to comms-chat-teamd…"}
	daemon.ensure = func() {
		if !daemon.begin() {
			return
		}
		go func() {
			err := startd.Ensure(context.Background(), loaded, *configFile, loaded.DaemonAddress(), func() { daemon.set(startd.Starting, false) })
			if err != nil {
				daemon.set(err.Error(), true)
				return
			}
			daemon.set("", false)
		}()
	}
	app.Run(app.App[clientconf.Config]{
		Name:    "comms-chat-team-wui",
		Version: Version,
		Config:  loaded.Config, // --sign-in in WUI.SignIn
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[clientconf.Config]) error {
			settings := a.Config()
			var key []byte // made only with sign-in on
			if settings.WUI.SignIn {
				made, err := loaded.LaunchKey()
				if err != nil {
					return err
				}
				key = made
			}
			handler, err := webui.New(webui.Config{Daemon: settings.WebClients, Page: webui.Files, Log: a.Log.Warningf,
				Listen: settings.WUI.Listen, Hosts: settings.WUI.Hosts, Key: key, Token: loaded.Token,
				DaemonState: daemon.state, Retry: daemon.ensure, SignIn: settings.WUI.SignIn})
			if err != nil {
				return err
			}
			if listener, err = net.Listen("tcp", settings.WUI.Listen); err != nil {
				return fmt.Errorf("serving the web UI at %s: %w", settings.WUI.Listen, err)
			}
			web = &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
			daemon.ensure()
			a.Log.Infof("serving the web UI at http://%s/, comms-chat-teamd at %s", listener.Addr(), settings.WebClients)
			// the link is printed where only the person sees it: a terminal,
			// not a log or a service's journal
			if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				served := loaded
				served.WUI.Listen = listener.Addr().String()
				link, err := handler.Link(served.PageAddress())
				if err != nil {
					return err
				}
				if settings.WUI.SignIn {
					fmt.Printf("comms-chat-team-wui: open %s (good once, for ten minutes; comms-chat-team-wui link gives another)\n", link)
				} else {
					fmt.Printf("comms-chat-team-wui: open %s\n", link)
				}
			} else {
				a.Log.Infof("for the page's link, run comms-chat-team-wui link (or comms-chat-team-wui open)")
			}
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

// daemonState is how starting the client daemon stands, for the page.
type daemonState struct {
	lock     sync.Mutex
	status   string // "" once it runs
	failed   bool
	starting bool // an ensure in flight
	ensure   func()
}

// begin marks an ensure in flight: false when one already is.
func (thisRef *daemonState) begin() bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.starting {
		return false
	}
	thisRef.starting = true
	if thisRef.failed {
		thisRef.status, thisRef.failed = "Connecting to comms-chat-teamd…", false
	}
	return true
}

// set is a step (failed false, an ensure still in flight unless status is
// ""), or the end of one.
func (thisRef *daemonState) set(status string, failed bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.status, thisRef.failed = status, failed
	if failed || status == "" {
		thisRef.starting = false
	}
}

func (thisRef *daemonState) state() (string, bool) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.status, thisRef.failed
}

// giveLink prints a new launch link ("link"), or opens it in the default
// browser ("open") through a page in the runtime folder that sends the
// browser on, so that the link is never on a command line other users of
// the machine may read (xdg-open's, the browser's). With sign-in off, the
// page's plain address, printed or opened as it is: it holds no secret.
//
// "open" first starts the server when none answers (serving), with the
// settings file and the sign-in it was given, so that App Katalog's Run
// reaches the page whether it runs or not.
func giveLink(how string, loaded clientconf.Loaded, args ...string) error {
	if how == "open" {
		if err := serving("comms-chat-team-wui", loaded.WUI.Listen, args, loaded.Places); err != nil {
			return err
		}
	}
	link, err := loaded.LaunchLink()
	if err != nil {
		return err
	}
	if how == "link" {
		fmt.Println(link)
		return nil
	}
	if !loaded.WUI.SignIn {
		return openAddress(link)
	}
	page, err := writeOpenPage(loaded.Places.Runtime, link)
	if err != nil {
		return err
	}
	return open.File(page)
}

// openAddress opens the page's plain address in the default browser; a
// variable, for tests.
var openAddress = func(address string) error { return open.URI(address, "http") }

// writeOpenPage writes comms-chat-team-wui-open.html in folder, only the
// user may read it, a page refreshing to link at once, and returns its
// path.
func writeOpenPage(folder, link string) (string, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	page := filepath.Join(folder, "comms-chat-team-wui-open.html")
	escaped := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(link)
	content := "<!doctype html><meta charset=utf-8><meta name=referrer content=no-referrer><meta http-equiv=refresh content=\"0;url=" + escaped + "\"><title>comms-chat-team</title><a href=\"" + escaped + "\">comms-chat-team</a>\n"
	os.Remove(page)
	file, err := os.OpenFile(page, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := file.WriteString(content); err != nil {
		file.Close()
		return "", err
	}
	return page, file.Close()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "comms-chat-team-wui:", err)
	os.Exit(1)
}
