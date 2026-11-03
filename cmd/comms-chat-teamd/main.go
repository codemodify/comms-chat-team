// Command comms-chat-teamd is the client daemon, one per user and machine:
// it keeps the connection to the server daemon, a cache of what it was
// told, the outbox and the drafts, and offers them to the UIs (terminal,
// desktop, web) over goframework.io's application protocol, on a Unix
// socket and a loopback WebSocket that only this machine reaches.
//
//	comms-chat-teamd setup --server wss://chat.example.com/clients --token <device token>
//	comms-chat-teamd serve
//
// and, talking to the daemon that serves, as a UI does:
//
//	comms-chat-teamd status
//	comms-chat-teamd send --channel general --text "hello"
//	comms-chat-teamd history --channel general
//	comms-chat-teamd watch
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
	"github.com/codemodify/comms-chat-team/internal/clientd"
	app "goframework.io/app-as-service"
	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	_ "goframework.io/app-spec/protocol/transport/websocket" // ws:// and wss://, both ways
	"goframework.io/cliflags"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// Version is the client daemon's version.
const Version = "0.1.0-dev"

// Name names the program; Places the folders of the user's it keeps.
const (
	Name   = "comms-chat-teamd"
	Places = "comms-chat-team"
)

// Config is the client daemon's settings.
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

type GlobalFlags struct {
	Config *string `flagName:"config" flagShortName:"c" flagDescription:"Settings file, instead of the one in the user's config folder"`
}

type SetupFlags struct {
	Server string `flagName:"server" flagRequired:"true" flagDescription:"The server daemon's address: wss://host/clients, ws://127.0.0.1:7480/clients, unix:///path"`
	Token  string `flagName:"token" flagRequired:"true" flagDescription:"This device's token, from the server's admin"`
}

type SendFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
	Topic   string `flagName:"topic" flagDescription:"The topic's title, made when there is none"`
	Text    string `flagName:"text" flagRequired:"true" flagDescription:"The message"`
}

type ChannelFlags struct {
	Name    string `flagName:"name" flagRequired:"true" flagDescription:"The channel's name"`
	Topics  string `flagName:"topics" flagDefault:"optional" flagDescription:"optional (threads) or required (every message in a topic)"`
	Private bool   `flagName:"private" flagDescription:"Members only"`
}

type JoinFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
}

type HistoryFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The channel's name"`
	Limit   int    `flagName:"limit" flagDefault:"20" flagDescription:"How many messages"`
}

func main() {
	if err := cliflags.Execute(commands); err != nil {
		fmt.Fprintln(os.Stderr, Name+":", err)
		os.Exit(1)
	}
}

func commands() (*cliflags.Command, error) {
	root := &cliflags.Command{Name: Name, Description: "The comms-chat-team client daemon", Flags: &GlobalFlags{}, Handler: serve}
	err := root.AddCommand(
		&cliflags.Command{Name: "serve", Description: "Connect to the server and serve the UIs", Handler: serve},
		&cliflags.Command{Name: "setup", Description: "Save the server's address and this device's token", Flags: &SetupFlags{}, Handler: setup},
		&cliflags.Command{Name: "status", Description: "Print the connection, the channels and the outbox", Handler: status},
		&cliflags.Command{Name: "create-channel", Description: "Make a channel", Flags: &ChannelFlags{}, Handler: createChannel},
		&cliflags.Command{Name: "join", Description: "Join a public channel", Flags: &JoinFlags{}, Handler: join},
		&cliflags.Command{Name: "send", Description: "Send a message", Flags: &SendFlags{}, Handler: send},
		&cliflags.Command{Name: "history", Description: "Print a channel's latest messages", Flags: &HistoryFlags{}, Handler: history},
		&cliflags.Command{Name: "watch", Description: "Print the updates as they come", Handler: watch},
	)
	return root, err
}

func settingsFile(invocation *cliflags.Invocation, places disk.Places) string {
	if globals, ok := invocation.Globals.(*GlobalFlags); ok && globals.Config != nil {
		return *globals.Config
	}
	return filepath.Join(places.Config, Name+".json")
}

// settings loads the settings and fills in the defaults.
func settings(invocation *cliflags.Invocation) (Config, disk.Places, error) {
	places, err := disk.UserPlaces(Places)
	if err != nil {
		return Config{}, places, err
	}
	var settings Config
	if _, err := config.Load(&settings, source.Open(settingsFile(invocation, places)), source.Environment("COMMS_CHAT_TEAMD")); err != nil {
		return settings, places, err
	}
	if settings.Cache == "" {
		settings.Cache = filepath.Join(places.Data, "cache.db")
	}
	if len(settings.Listen) == 0 {
		settings.Listen = []string{
			"unix://" + filepath.ToSlash(filepath.Join(places.Runtime, "client.sock")),
			"ws://127.0.0.1:7481/clients",
		}
	}
	return settings, places, nil
}

func setup(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*SetupFlags)
	current, places, err := settings(invocation)
	if err != nil {
		return err
	}
	// Keep what the file set; the defaults filled in stay out of it.
	var saved Config
	file := settingsFile(invocation, places)
	if _, err := config.Load(&saved, source.Open(file)); err != nil {
		return err
	}
	saved.Server, saved.Token = flags.Server, flags.Token
	data, err := config.Encode(saved)
	if err != nil {
		return err
	}
	if err := disk.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return err
	}
	fmt.Printf("saved to %s; the cache is %s\n", file, current.Cache)
	return nil
}

// daemon is the client daemon while it runs.
type daemon struct {
	lock    *disk.Lock
	client  *clientd.Daemon
	clients *clienthost.Clients
}

func serve(invocation *cliflags.Invocation) error {
	settings, places, err := settings(invocation)
	if err != nil {
		return err
	}
	for _, folder := range []string{places.Runtime, filepath.Dir(settings.Cache)} {
		if err := disk.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	lock, err := disk.Single(context.Background(), Name)
	if errors.Is(err, vfs.ErrLocked) {
		return errors.New("another comms-chat-teamd runs for this user")
	} else if err != nil {
		return err
	}
	d := &daemon{lock: lock}
	app.Run(app.App[Config]{
		Name:        Name,
		Version:     Version,
		Config:      settings,
		Logging:     logconfig.Config{Level: logconfig.Info},
		StopTimeout: 10 * time.Second,
		Start:       d.start,
		Stop:        d.stop,
	})
	return nil
}

func (thisRef *daemon) start(ctx context.Context, a *app.Context[Config]) error {
	settings := a.Config()
	if settings.Server == "" {
		a.Log.Warningf("no server set up (%s setup): serving the cache, offline", Name)
	}
	var err error
	thisRef.client, err = clientd.Open(clientd.Options{
		Cache: settings.Cache, Server: settings.Server, Token: settings.Token, TLS: settings.TLS,
		Version: Version, Log: a.LogPipe(), Warnf: a.Log.Warningf,
	})
	if err != nil {
		return err
	}
	thisRef.clients = clienthost.NewClients(clienthost.ClientsConfig{
		Listen:  settings.Listen,
		Local:   true, // this user's socket, and the loopback interface
		Origins: settings.Origins,
	}, protocol.Implement[clientapi.Client](thisRef.client, clientapi.Version))
	if err := thisRef.clients.Start(ctx, protocol.Info{Name: a.Name, Version: a.Version}, a.LogPipe()); err != nil {
		thisRef.client.Close()
		return err
	}
	for _, address := range thisRef.clients.Addresses() {
		a.Log.Infof("serving the UIs at %s", address)
	}
	thisRef.client.Start()
	return nil
}

func (thisRef *daemon) stop(ctx context.Context, a *app.Context[Config]) error {
	thisRef.clients.Stop(ctx)
	err := thisRef.client.Close()
	thisRef.lock.Unlock()
	return err
}

// --- the commands that talk to a running daemon, as a UI does

// connect connects to the running daemon's Unix socket.
func connect(invocation *cliflags.Invocation) (clientapi.Client, func(), error) {
	settings, _, err := settings(invocation)
	if err != nil {
		return nil, nil, err
	}
	address := ""
	for _, listen := range settings.Listen {
		if strings.HasPrefix(listen, "unix://") {
			address = listen
		}
	}
	if address == "" {
		address = settings.Listen[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	connection, err := client.Connect(ctx, client.Options{Address: address, Name: "cli", Version: Version})
	if err != nil {
		return nil, nil, fmt.Errorf("reaching the daemon at %s (is %s serve running?): %w", address, Name, err)
	}
	return clientapi.NewClient(connection), func() { connection.Close() }, nil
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
	for _, channel := range state.Channels {
		mark := " "
		if channel.Member {
			mark = "*"
		}
		fmt.Printf(" %s #%-24s %3d unread  %d members\n", mark, channel.Name, channel.Unread, len(channel.Members))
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
	item, err := c.Send(ctx, clientapi.Outgoing{ChannelID: channel.ID, TopicTitle: flags.Topic, Text: flags.Text})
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
	return nil
}

func watch(invocation *cliflags.Invocation) error {
	c, done, err := connect(invocation)
	if err != nil {
		return err
	}
	defer done()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	state, err := c.State(ctx)
	if err != nil {
		return err
	}
	updates, err := c.Updates(ctx, state.LastUpdateID)
	if err != nil {
		return err
	}
	for update, err := range updates {
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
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
	}
	return nil
}
