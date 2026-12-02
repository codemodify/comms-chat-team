// Command comms-chat-teamd is the client daemon, one per user and machine:
// it keeps the connection to the server daemon, a cache of what it was
// told, the outbox and the drafts, and offers them to the UIs (terminal,
// desktop, web) over goframework.io's application protocol: the terminal
// and desktop UIs on a Unix socket only this user reaches, the web UI's
// pages on a loopback WebSocket, which comms-chat-team-wui passes them on
// to. Only this user's programs come in: through the socket without a
// token, over a WebSocket with the daemon's token, comms-chat-teamd.token
// in the runtime folder, which only this user may read (goframework R112).
// comms-chat-team-wui serves the page, to the person given its link.
//
//	comms-chat-teamd setup --server wss://chat.example.com/clients --handle ana
//	comms-chat-teamd setup --server wss://chat.example.com/clients --invite [--handle ana]
//	comms-chat-teamd setup --server wss://chat.example.com/clients --token <device token>
//	comms-chat-teamd serve
//	comms-chat-teamd install     # start at every login, as the user's service (and now)
//	comms-chat-teamd uninstall   # stop starting at login
//
// and, talking to the daemon that serves, as a UI does:
//
//	comms-chat-teamd status
//	comms-chat-teamd send --channel general --text "hello"
//	comms-chat-teamd history --channel general [--read]
//	comms-chat-teamd receipts [--off] [--channel general]
//	comms-chat-teamd watch
//	comms-chat-teamd password [remove]
//	comms-chat-teamd two-step on|off
//
// setup --handle signs in with the user's password (and their authenticator
// app's code, when two-step sign-in is on), asked for, for this device's
// token; --token takes one the server's admin printed.
//
// Settings: comms-chat-teamd.json in the user's config folder for
// "comms-chat-team" (or --config), and COMMS_CHAT_TEAMD_* in the
// environment.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/clientapi"
	"github.com/codemodify/comms-chat-team/internal/attach"
	"github.com/codemodify/comms-chat-team/internal/clientconf"
	"github.com/codemodify/comms-chat-team/internal/clientd"
	"github.com/codemodify/comms-chat-team/internal/prompt"
	app "goframework.io/app-as-service"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	_ "goframework.io/app-spec/protocol/transport/websocket" // ws:// and wss://, both ways
	"goframework.io/cliflags"
	qrcode "goframework.io/codecs-image-qrcode"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	logspec "goframework.io/logging-spec"
	"goframework.io/terminal/console"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// Version is the client daemon's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

// Name names the program.
const Name = "comms-chat-teamd"

// Config is the client daemon's settings, shared with the UIs.
type Config = clientconf.Config

type GlobalFlags struct {
	Config *string `flagName:"config" flagShortName:"c" flagDescription:"Settings file, instead of the one in the user's config folder"`
}

type SetupFlags struct {
	Server    string `flagName:"server" flagRequired:"true" flagDescription:"The server daemon's address: wss://host/clients, ws://127.0.0.1:7480/clients, unix:///path"`
	Handle    string `flagName:"handle" flagDescription:"Sign in as this user, with their password, for this device's token"`
	Device    string `flagName:"device" flagDescription:"Names this device, signing in (the machine's name by default)"`
	Token     string `flagName:"token" flagDescription:"This device's token, from the server's admin (instead of signing in)"`
	With      string `flagName:"sign-in-with" flagDescription:"Sign in through this provider the server offers, in a browser on this machine (your account there linked first)"`
	NoBrowser bool   `flagName:"no-browser" flagDescription:"With --sign-in-with: print the address to open, and open no browser (as over SSH)"`
	Invite    bool   `flagName:"invite" flagDescription:"Make your account from an invite's code (asked for, then your new password), and sign in; --handle picks your handle when the invite names none"`
	Name      string `flagName:"name" flagDescription:"With --invite: your name"`
}

type SendFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
	Topic   string `flagName:"topic" flagDescription:"The topic's title, made when there is none"`
	Text    string `flagName:"text" flagDescription:"The message"`
	File    string `flagName:"file" flagDescription:"A file to attach, by its path"`
	Public  bool   `flagName:"public" flagDescription:"In a bridged channel: send it to the platform"`
	Note    bool   `flagName:"note" flagDescription:"In a bridged channel: keep it an internal note"`
}

type ChannelFlags struct {
	Name    string `flagName:"name" flagRequired:"true" flagDescription:"The channel's name"`
	Topics  string `flagName:"topics" flagDefault:"optional" flagDescription:"optional (threads) or required (every message in a topic)"`
	Private bool   `flagName:"private" flagDescription:"Members only"`
}

type DirectFlags struct {
	To   string `flagName:"to" flagRequired:"true" flagDescription:"Handles, comma-separated"`
	Text string `flagName:"text" flagRequired:"true" flagDescription:"The message"`
}

type JoinFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
}

type HistoryFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
	Limit   int    `flagName:"limit" flagDefault:"20" flagDescription:"How many messages"`
	Read    bool   `flagName:"read" flagDescription:"Mark the messages printed read"`
}

type ReceiptsFlags struct {
	Off     bool   `flagName:"off" flagDescription:"Switch them off (else on)"`
	Channel string `flagName:"channel" flagDescription:"A channel's, for everyone in it (admins); else the user's own"`
}

func main() {
	console.AttachParent() // Windows: no console window at logon, a prompt's when run from one
	// --version answers before the configuration is read (goframework R105).
	app.AnswerVersion(Name, Version)
	if err := cliflags.Execute(commands); err != nil {
		fmt.Fprintln(os.Stderr, Name+":", err)
		os.Exit(1)
	}
}

func commands() (*cliflags.Command, error) {
	root := &cliflags.Command{Name: Name, Description: "The comms-chat-team client daemon", Flags: &GlobalFlags{}, Handler: serve}
	twoStep := &cliflags.Command{Name: "two-step", Description: "Two-step sign-in: a code of an authenticator app after the password"}
	if err := twoStep.AddCommand(
		&cliflags.Command{Name: "on", Description: "Turn it on: show the key for the app, check its code, print recovery codes", Handler: twoStepOn},
		&cliflags.Command{Name: "off", Description: "Turn it off, given the password", Handler: twoStepOff},
	); err != nil {
		return nil, err
	}
	signInWith := &cliflags.Command{Name: "sign-in-with", Description: "Sign in through a provider the server offers (OpenID Connect), once your account there is linked"}
	if err := signInWith.AddCommand(
		&cliflags.Command{Name: "link", Description: "Link your account at the provider (your password asked first): sign in there in a browser on this machine", Flags: &LinkFlags{}, Handler: linkProvider},
		&cliflags.Command{Name: "unlink", Description: "Unlink your account at the provider", Flags: &ProviderFlags{}, Handler: unlinkProvider},
	); err != nil {
		return nil, err
	}
	passkey := &cliflags.Command{Name: "passkey", Description: "Passkeys: added in the web UI (a passkey needs a browser), listed by sign-in-methods"}
	if err := passkey.AddCommand(
		&cliflags.Command{Name: "remove", Description: "Remove one of your passkeys", Flags: &PasskeyFlags{}, Handler: removePasskey},
	); err != nil {
		return nil, err
	}
	password := &cliflags.Command{Name: "password", Description: "Set the user's password", Handler: changePassword}
	if err := password.AddCommand(
		&cliflags.Command{Name: "remove", Description: "Remove your password, given it: sign in with your passkeys (two at least) from then on", Handler: removePassword},
	); err != nil {
		return nil, err
	}
	err := root.AddCommand(
		&cliflags.Command{Name: "version", Description: "Print the version", Handler: func(*cliflags.Invocation) error { fmt.Println(Name, Version); return nil }},
		&cliflags.Command{Name: "serve", Description: "Connect to the server and serve the UIs", Handler: serve},
		&cliflags.Command{Name: "setup", Description: "Sign in (or take a token), and save the server's address and this device's token", Flags: &SetupFlags{}, Handler: setup},
		password,
		twoStep,
		signInWith,
		passkey,
		&cliflags.Command{Name: "sign-in-methods", Description: "List how you may sign in: password, two-step, providers, passkeys", Handler: signInMethods},
		&cliflags.Command{Name: "web", Description: "Print a link to the web UI (as comms-chat-team-wui link): its address, or with \"signIn\" in \"wui\" a launch link, good once, for ten minutes", Handler: printWeb},
		&cliflags.Command{Name: "status", Description: "Print the connection, the channels and the outbox", Handler: status},
		&cliflags.Command{Name: "create-channel", Description: "Make a channel", Flags: &ChannelFlags{}, Handler: createChannel},
		&cliflags.Command{Name: "join", Description: "Join a public channel", Flags: &JoinFlags{}, Handler: join},
		&cliflags.Command{Name: "dm", Description: "Send a direct message", Flags: &DirectFlags{}, Handler: direct},
		&cliflags.Command{Name: "send", Description: "Send a message", Flags: &SendFlags{}, Handler: send},
		&cliflags.Command{Name: "history", Description: "Print a channel's latest messages", Flags: &HistoryFlags{}, Handler: history},
		&cliflags.Command{Name: "watch", Description: "Print the updates as they come", Handler: watch},
		&cliflags.Command{Name: "receipts", Description: "Switch read receipts on or off: the user's, or a channel's", Flags: &ReceiptsFlags{}, Handler: receipts},
	)
	if err != nil {
		return nil, err
	}
	// install, uninstall: start at login (install.go)
	return root, root.AddCommand(atLoginCommands()...)
}

// settings loads the settings, --config's file instead of the default.
func settings(invocation *cliflags.Invocation) (clientconf.Loaded, error) {
	file := ""
	if globals, ok := invocation.Globals.(*GlobalFlags); ok && globals.Config != nil {
		file = *globals.Config
	}
	return clientconf.Load(file)
}

func setup(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*SetupFlags)
	current, err := settings(invocation)
	if err != nil {
		return err
	}
	file := current.File
	token := flags.Token
	given := 0
	for _, flag := range []string{flags.Token, flags.Handle, flags.With} {
		if flag != "" {
			given++
		}
	}
	if flags.Invite && flags.Handle != "" {
		given-- // the handle is the new account's
	}
	if flags.Invite {
		given++
	}
	switch {
	case given != 1:
		return errors.New("give one of --handle, to sign in with a password, --invite, with an invite's code, --sign-in-with, through a provider, or --token")
	case flags.Invite:
		if token, err = redeemInvite(flags.Server, current.TLS, flags.Handle, flags.Name, flags.Device); err != nil {
			return err
		}
	case flags.Handle != "":
		if token, err = signIn(flags.Server, current.TLS, flags.Handle, flags.Device); err != nil {
			return err
		}
	case flags.With != "":
		if token, err = signInWith(flags.Server, current.TLS, flags.With, flags.Device, wantBrowser(flags.NoBrowser)); err != nil {
			return err
		}
	}
	for _, line := range current.Moved {
		fmt.Fprintln(os.Stderr, line)
	}
	if err := saveSignIn(current, flags.Server, token); err != nil {
		return err
	}
	fmt.Printf("saved to %s, this device's token to %s; the cache is %s\n", file, current.DeviceTokenPath(), current.Cache)
	return nil
}

// saveSignIn keeps the server's address in the settings file, what else
// the file set kept as it is (the defaults filled in stay out of it), and
// this device's token (empty: signed out) in its own file in the data
// folder (clientconf.DeviceTokenFile, 0600), never in the settings.
// setup's, and the daemon's when a UI signs in or out
// (clientd.Options.Save).
func saveSignIn(loaded clientconf.Loaded, server, token string) error {
	file := loaded.File
	var saved Config
	if _, err := config.Load(&saved, source.Open(file)); err != nil {
		return err
	}
	saved.Server, saved.Token = server, ""
	data, err := config.Encode(saved)
	if err != nil {
		return err
	}
	if err := disk.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := loaded.SaveDeviceToken(token); err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o600)
}

// signIn signs in to the server as handle, asking for the password (and
// the authenticator app's code when the server wants one), and returns
// the new device's token.
func signIn(server string, tls protocol.TLSFiles, handle, device string) (string, error) {
	if device == "" {
		device, _ = os.Hostname()
	}
	secret, err := prompt.Secret(fmt.Sprintf("Password for @%s: ", strings.TrimPrefix(handle, "@")))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// No token: the server lets the connection sign in, and nothing else.
	connection, err := client.Connect(ctx, client.Options{Address: server, Name: Name, Version: Version, TLS: tls})
	if err != nil {
		return "", fmt.Errorf("reaching the server at %s: %w", server, err)
	}
	defer connection.Close()
	s := chatapi.NewServer(connection)
	in := chatapi.SignIn{Handle: handle, Password: secret, Device: device}
	signedIn, err := s.SignIn(ctx, in)
	if errors.Is(err, chatapi.ErrCodeNeeded) {
		if in.Code, err = prompt.Line("Code from the authenticator app (or a recovery code): "); err != nil {
			return "", err
		}
		signedIn, err = s.SignIn(ctx, in)
	}
	if err != nil {
		return "", brief(err)
	}
	fmt.Printf("signed in as @%s, this device as %q\n", signedIn.User.Handle, device)
	return signedIn.Token, nil
}

// redeemInvite makes the person's account from an invite's code (asked
// for, then a new password) and returns the new device's token.
func redeemInvite(server string, tls protocol.TLSFiles, handle, name, device string) (string, error) {
	if device == "" {
		device, _ = os.Hostname()
	}
	code, err := prompt.Secret("Invite code: ")
	if err != nil {
		return "", err
	}
	secret, err := prompt.NewSecret("Your new password: ")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// No token: the server lets the connection redeem an invite, and
	// nothing else.
	connection, err := client.Connect(ctx, client.Options{Address: server, Name: Name, Version: Version, TLS: tls})
	if err != nil {
		return "", fmt.Errorf("reaching the server at %s: %w", server, err)
	}
	defer connection.Close()
	signedIn, err := chatapi.NewServer(connection).RedeemInvite(ctx, chatapi.Redeem{Code: code, Handle: handle, Name: name, Password: secret, Device: device})
	if err != nil {
		return "", brief(err)
	}
	fmt.Printf("account @%s made, signed in, this device as %q\n", signedIn.User.Handle, device)
	return signedIn.Token, nil
}

// brief is the server's answer without the calls it went through:
// "the password is not right", not "...Client.StopTwoStep: ...Server.StopTwoStep: chatapi: not allowed: ...".
func brief(err error) error {
	text := err.Error()
	if i := strings.LastIndex(text, "chatapi: "); i >= 0 {
		return errors.New(text[i+len("chatapi: "):])
	}
	return err
}

func changePassword(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	current, err := prompt.Secret("Current password (none: Enter): ")
	if err != nil {
		return err
	}
	next, err := prompt.NewSecret("New password: ")
	if err != nil {
		return err
	}
	if err := c.SetPassword(context.Background(), chatapi.PasswordChange{Current: current, New: next}); err != nil {
		return brief(err)
	}
	fmt.Println("password set")
	return nil
}

func removePassword(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	secret, err := prompt.Secret("Your password: ")
	if err != nil {
		return err
	}
	if err := c.RemovePassword(context.Background(), secret); err != nil {
		return brief(err)
	}
	fmt.Println("password removed: sign in with a passkey from now on")
	return nil
}

func twoStepOn(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	key, err := c.StartTwoStep(ctx)
	if err != nil {
		return brief(err)
	}
	if code, err := qrcode.Encode(key.URI, qrcode.Medium); err == nil {
		fmt.Print(code.TextInverted())
	}
	fmt.Printf("Scan it with an authenticator app, or type in the key: %s\n", key.Secret)
	code, err := prompt.Line("The code the app shows: ")
	if err != nil {
		return err
	}
	recovery, err := c.ConfirmTwoStep(ctx, code)
	if err != nil {
		return brief(err)
	}
	fmt.Println("Two-step sign-in is on. Recovery codes, each good once in place of a code (shown once: keep them somewhere safe):")
	for _, code := range recovery {
		fmt.Println("  " + code)
	}
	return nil
}

func twoStepOff(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	secret, err := prompt.Secret("Password: ")
	if err != nil {
		return err
	}
	if err := c.StopTwoStep(context.Background(), secret); err != nil {
		return brief(err)
	}
	fmt.Println("two-step sign-in is off")
	return nil
}

// daemon is the client daemon while it runs.
type daemon struct {
	loaded  clientconf.Loaded
	lock    *disk.Lock
	client  *clientd.Daemon
	clients *clienthost.Clients // the terminal and desktop UIs
	web     *clienthost.Clients // the web UI's pages, through comms-chat-team-wui
}

func serve(invocation *cliflags.Invocation) error {
	loaded, err := settings(invocation)
	if err != nil {
		return err
	}
	for _, folder := range []string{loaded.Places.Runtime, filepath.Dir(loaded.Cache)} {
		if err := disk.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	// the lock in the client side's runtime folder, beside its socket: one
	// folder for every program of the client side (disk.Single's would be
	// a folder of comms-chat-teamd's own)
	lock, err := disk.LockPath(context.Background(), filepath.Join(loaded.Places.Runtime, Name+".lock"))
	if errors.Is(err, vfs.ErrLocked) {
		return errors.New("another comms-chat-teamd runs for this user")
	} else if err != nil {
		return err
	}
	d := &daemon{loaded: loaded, lock: lock}
	app.Run(app.App[Config]{
		Name:        Name,
		Version:     Version,
		Config:      loaded.Config,
		Logging:     logconfig.Config{Level: logconfig.Info},
		StopTimeout: 10 * time.Second,
		Start:       d.start,
		Stop:        d.stop,
	})
	return nil
}

func (thisRef *daemon) start(ctx context.Context, a *app.Context[Config]) error {
	settings := a.Config()
	for _, line := range thisRef.loaded.Moved {
		a.Log.Infof("%s", line)
	}
	switch {
	case settings.Server == "":
		a.Log.Warningf("no server set up: serving the cache, offline, until a UI signs in (or %s setup)", Name)
	case settings.Token == "":
		a.Log.Warningf("signed out of %s: until a UI signs in (or %s setup)", settings.Server, Name)
	}
	var err error
	thisRef.client, err = clientd.Open(clientd.Options{
		Cache: settings.Cache, Server: settings.Server, Token: settings.Token, TLS: settings.TLS,
		Version: Version, Log: a.LogPipe(), Warnf: a.Log.Warningf,
		// A UI's sign-in and sign-out are kept in the settings file, as
		// setup's are.
		Save: func(server, token string) error { return saveSignIn(thisRef.loaded, server, token) },
		OpenBrowser: func(address string) bool {
			return wantBrowser(false) && openBrowser(address) == nil
		},
	})
	if err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			thisRef.stopServing(context.Background())
			thisRef.client.Close()
		}
	}()
	if err := thisRef.serveUIs(ctx, settings, protocol.Info{Name: a.Name, Version: a.Version}, a.LogPipe(), a.Log.Infof); err != nil {
		return err
	}
	thisRef.client.Start()
	started = true
	return nil
}

// serveUIs serves the UIs. The terminal and desktop UIs: this user's
// socket, which only this user reaches, admits them without a token
// (LocalSockets); any other listener given (ws://) wants the daemon's
// token (clientconf's Token). The web UI's pages, which
// comms-chat-team-wui passes on: a WebSocket on the loopback interface,
// which every program on the machine reaches, so it admits the daemon's
// token only, which comms-chat-team-wui presents, from the pages'
// origins; comms-chat-team-wui says where each browser is (R47).
func (thisRef *daemon) serveUIs(ctx context.Context, settings Config, info protocol.Info, log logspec.Logger, infof func(string, ...any)) error {
	token, err := thisRef.loaded.Token()
	if err != nil {
		return err
	}
	// the web token of older versions, which the page's link carried: the
	// daemon's token replaces it
	os.Remove(filepath.Join(thisRef.loaded.Places.State, "web-token"))
	thisRef.clients = thisRef.client.Clients(clienthost.ClientsConfig{Listen: settings.Listen, LocalSockets: true,
		Tokens: map[string]string{token: "owner"}})
	if err := thisRef.clients.Start(ctx, info, log); err != nil {
		return err
	}
	for _, address := range thisRef.clients.Addresses() {
		infof("serving the UIs at %s", address)
	}
	if settings.Web == "off" {
		return nil
	}
	thisRef.web = thisRef.client.Clients(clienthost.ClientsConfig{
		Listen: []string{settings.WebClients}, Origins: settings.Origins, Tokens: map[string]string{token: "web"},
		Proxies: clienthost.Proxies{Trusted: []string{clienthost.Loopback}},
	})
	if err := thisRef.web.Start(ctx, info, log); err != nil {
		return fmt.Errorf("serving the web UI's pages at %s: %w", settings.WebClients, err)
	}
	for _, address := range thisRef.web.Addresses() {
		infof("serving the web UI's pages at %s, through comms-chat-team-wui (comms-chat-team-wui link prints its link)", address)
	}
	return nil
}

func (thisRef *daemon) stopServing(ctx context.Context) {
	if thisRef.web != nil {
		thisRef.web.Stop(ctx)
	}
	if thisRef.clients != nil {
		thisRef.clients.Stop(ctx)
	}
}

func (thisRef *daemon) stop(ctx context.Context, a *app.Context[Config]) error {
	thisRef.stopServing(ctx)
	err := thisRef.client.Close()
	thisRef.lock.Unlock()
	return err
}

func printWeb(invocation *cliflags.Invocation) error {
	loaded, err := settings(invocation)
	if err != nil {
		return err
	}
	if loaded.Web == "off" {
		return errors.New("the web UI is off (\"web\": \"off\" in the settings)")
	}
	link, err := loaded.LaunchLink()
	if err != nil {
		return err
	}
	fmt.Println(link)
	return nil
}

// --- the commands that talk to a running daemon, as a UI does

// connect connects to the running daemon's Unix socket.
func connect(invocation *cliflags.Invocation) (clientapi.Client, func(), error) {
	loaded, err := settings(invocation)
	if err != nil {
		return nil, nil, err
	}
	address := loaded.DaemonAddress()
	token, err := loaded.DaemonToken(address, "")
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "cli", Version: Version, Token: token})
	if err != nil {
		return nil, nil, fmt.Errorf("reaching the daemon at %s (is %s serve running?): %w", address, Name, err)
	}
	return clientapi.NewClient(connection), func() { connection.Close() }, nil
}

// follow connects to the daemon taking its updates, from the state now
// on: each is given to take, until the connection ends.
func follow(invocation *cliflags.Invocation, take func(context.Context, clientapi.Update)) (*client.Connection, error) {
	loaded, err := settings(invocation)
	if err != nil {
		return nil, err
	}
	address := loaded.DaemonAddress()
	token, err := loaded.DaemonToken(address, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "cli", Version: Version, Token: token,
		Reload: func(ctx context.Context, connection *client.Connection) (protocol.Cursor, error) {
			state, err := clientapi.NewClient(connection).State(ctx)
			return clientapi.Cursor(state), err
		}}, clientapi.Taking(take)...)
	if err != nil {
		return nil, fmt.Errorf("reaching the daemon at %s (is %s serve running?): %w", address, Name, err)
	}
	return connection, nil
}

func status(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	state, err := c.State(context.Background())
	if err != nil {
		return err
	}
	connection := state.Connection
	fmt.Printf("server %s: %s since %s", connection.Server, connection.State, connection.Since.Local().Format(time.TimeOnly))
	if connection.Error != "" {
		fmt.Printf(" (%s)", connection.Error)
	}
	fmt.Println()
	if !state.Known {
		fmt.Println("the org is not known yet")
		return nil
	}
	fmt.Printf("%s, as @%s\n", state.Org.Name, state.Me.Handle)
	handles := map[string]string{}
	for _, user := range state.Users {
		handles[user.ID] = user.Handle
	}
	for _, channel := range state.Channels {
		mark := " "
		if channel.Member {
			mark = "*"
		}
		name := "#" + channel.Name
		if channel.Direct {
			var others []string
			for _, id := range channel.Members {
				if id != state.Me.ID {
					others = append(others, "@"+handles[id])
				}
			}
			name = strings.Join(others, ",")
		}
		fmt.Printf(" %s %-25s %3d unread  %d mentions  %d members\n", mark, name, channel.Unread, channel.Mentions, len(channel.Members))
	}
	for _, item := range state.Outbox {
		fmt.Printf(" outbox: %s %q %s\n", item.State, item.Message.Text, item.Error)
	}
	return nil
}

// channelNamed finds a channel by name in the daemon's state.
func channelNamed(state clientapi.State, name string) (clientapi.Channel, error) {
	name = strings.TrimPrefix(name, "#")
	for _, channel := range state.Channels {
		if strings.EqualFold(channel.Name, name) {
			return channel, nil
		}
	}
	return clientapi.Channel{}, fmt.Errorf("no channel #%s", name)
}

func send(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*SendFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	channel, err := channelNamed(state, flags.Channel)
	if err != nil {
		return err
	}
	out := clientapi.Outgoing{ChannelID: channel.ID, TopicTitle: flags.Topic, Text: flags.Text}
	if flags.File != "" {
		file, err := attach.Upload(ctx, c, channel.ID, flags.File)
		if err != nil {
			return err
		}
		out.Files = []string{file.ID}
	}
	if flags.Public || flags.Note {
		public := flags.Public
		out.Public = &public
	}
	item, err := c.Send(ctx, out)
	if err != nil {
		return err
	}
	fmt.Printf("queued %s (%s)\n", item.ClientMsgID, state.Connection.State)
	return nil
}

func createChannel(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*ChannelFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	channel, err := c.CreateChannel(context.Background(), chatapi.NewChannel{Name: flags.Name, Private: flags.Private, Topics: chatapi.TopicMode(flags.Topics)})
	if err != nil {
		return err
	}
	fmt.Printf("made #%s\n", channel.Name)
	return nil
}

func join(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*JoinFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	channel, err := channelNamed(state, flags.Channel)
	if err != nil {
		return err
	}
	return c.JoinChannel(ctx, channel.ID)
}

func direct(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*DirectFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	var ids []string
	for _, handle := range strings.Split(flags.To, ",") {
		handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
		found := ""
		for _, user := range state.Users {
			if strings.EqualFold(user.Handle, handle) {
				found = user.ID
			}
		}
		if found == "" {
			return fmt.Errorf("no one is @%s", handle)
		}
		ids = append(ids, found)
	}
	channel, err := c.OpenDirect(ctx, ids)
	if err != nil {
		return err
	}
	item, err := c.Send(ctx, clientapi.Outgoing{ChannelID: channel.ID, Text: flags.Text})
	if err != nil {
		return err
	}
	fmt.Printf("queued %s\n", item.ClientMsgID)
	return nil
}

func history(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*HistoryFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	channel, err := channelNamed(state, flags.Channel)
	if err != nil {
		return err
	}
	page, err := c.History(ctx, chatapi.HistoryQuery{ChannelID: channel.ID, Limit: flags.Limit})
	if err != nil {
		return err
	}
	handles := map[string]string{}
	for _, user := range state.Users {
		handles[user.ID] = user.Handle
	}
	for _, message := range page.Messages {
		text := message.Text
		if message.Deleted {
			text = "(deleted)"
		}
		fmt.Printf("%5d %s @%s: %s\n", message.Seq, message.Created.Local().Format("Jan 2 15:04"), handles[message.AuthorID], text)
	}
	if flags.Read && len(page.Messages) > 0 {
		return c.MarkRead(ctx, chatapi.ReadMark{ChannelID: channel.ID, Seq: page.Messages[len(page.Messages)-1].Seq})
	}
	return nil
}

func receipts(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*ReceiptsFlags)
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx := context.Background()
	if flags.Channel == "" {
		return c.SendReceipts(ctx, !flags.Off)
	}
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	channel, err := channelNamed(state, flags.Channel)
	if err != nil {
		return err
	}
	_, err = c.UpdateChannel(ctx, chatapi.ChannelUpdate{ID: channel.ID, NoReceipts: &flags.Off})
	return err
}

func watch(invocation *cliflags.Invocation) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	connection, err := follow(invocation, func(_ context.Context, update clientapi.Update) {
		switch update.Kind {
		case clientapi.ServerEvent:
			fmt.Printf("%d %s", update.ID, update.Event.Kind)
			if update.Event.Message != nil {
				fmt.Printf(" %q", update.Event.Message.Text)
			}
			fmt.Println()
		case clientapi.ConnectionChanged:
			fmt.Printf("%d connection: %s %s\n", update.ID, update.Connection.State, update.Connection.Error)
		case clientapi.OutboxChanged:
			fmt.Printf("%d outbox: %s %q %s\n", update.ID, update.Outbox.State, update.Outbox.Message.Text, update.Outbox.Error)
		default:
			fmt.Printf("%d %s\n", update.ID, update.Kind)
		}
	})
	if err != nil {
		return err
	}
	defer connection.Close()
	select {
	case <-ctx.Done():
		return nil
	case <-connection.Done(): // the daemon went away
		return connection.Err()
	}
}
