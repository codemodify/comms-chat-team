// Command comms-chat-team-server is the server daemon: it holds the org
// (users, groups, channels, topics, messages, read state) in SQLite and
// offers it to client daemons over goframework.io's application protocol
// (chatapi.Server), each admitted by a device token.
//
//	comms-chat-team-server init --org Acme --handle ana --name "Ana Ionescu"
//	comms-chat-team-server invite create [--role admin|member|guest] [--expires 7d] [--uses 1]
//	comms-chat-team-server invite list | invite revoke --id ID
//	comms-chat-team-server user add --handle helper --role bot
//	comms-chat-team-server user role --handle bob --role admin
//	comms-chat-team-server user deactivate|reactivate --handle bob
//	comms-chat-team-server token --handle bob --device desktop
//	comms-chat-team-server user password --handle bob
//	comms-chat-team-server org [--name Acme] [--edit-limit 15m] [--delete-limit 0]
//	comms-chat-team-server bridge add|list|edit|pause|resume|retry|remove ...
//	comms-chat-team-server serve
//
// Agents (a user with the bot role) reach the org over MCP at
// http://127.0.0.1:7483/mcp, their device token as the bearer token.
//
// People come in by invites: invite create prints a code, once, which the
// person redeems on a sign-in screen ("I have an invite") or with
// comms-chat-teamd setup --invite, picking their handle and password.
// init, user add and token print a new device's token, once (for the
// owner's first device, bots, and recovery): give it to that user's client
// daemon. Or set the user a password (user password), with which their
// client daemon signs in (comms-chat-teamd setup --handle). Settings: comms-chat-team-server.json in the
// user's config folder for "comms-chat-team-server" (or --config), and
// COMMS_CHAT_TEAM_SERVER_* in the environment.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"github.com/codemodify/comms-chat-team/internal/bridges"
	"github.com/codemodify/comms-chat-team/internal/bridges/mastodon"
	"github.com/codemodify/comms-chat-team/internal/core"
	"github.com/codemodify/comms-chat-team/internal/mcp"
	"github.com/codemodify/comms-chat-team/internal/prompt"
	"github.com/codemodify/comms-chat-team/internal/server"
	app "goframework.io/app-as-service-w-plugins"
	"goframework.io/app-spec/protocol"
	_ "goframework.io/app-spec/protocol/transport/websocket" // ws:// and wss:// listeners
	"goframework.io/cliflags"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	seal "goframework.io/cryptography-seal"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
	"goframework.io/vfs"
	vfstar "goframework.io/vfs-source-archive-tar"
	vfszip "goframework.io/vfs-source-archive-zip"
	disk "goframework.io/vfs-source-disk"
)

// Version is the server's version; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "dev" // the release's date (yyyy.mm.dd), set by build-all.sh's VERSION

// Name names the program, its folders and its settings.
const Name = "comms-chat-team-server"

// Config is the server's settings.
type Config struct {
	// Database is the SQLite file; server.db in the data folder by default.
	Database string `json:"database,omitempty"`
	// Listen are the addresses clients connect to; by default a Unix
	// socket in the runtime folder and ws://127.0.0.1:7480/clients (behind
	// a proxy ending TLS, or for this machine). wss:// and tls:// need TLS.
	Listen []string          `json:"listen,omitempty"`
	TLS    protocol.TLSFiles `json:"tls,omitempty"`
	// Origins are the web pages' origins allowed to connect.
	Origins []string `json:"origins,omitempty"`
	// KeepEvents is how long events are kept for clients that were away;
	// one that was away longer takes a new snapshot. 7 days by default.
	KeepEvents time.Duration `json:"keepEvents,omitempty"`
	// Files is the folder files are kept in (files in the data folder by
	// default); MaxFileMiB the largest file taken, 50 by default.
	Files      string `json:"files,omitempty"`
	MaxFileMiB int64  `json:"maxFileMiB,omitempty"`
	// Connectors are the bridges' connectors: goframework.io plugins, by
	// name, each a program (command), or one listening (dial, token), as
	// app-spec's plugins are set up. Besides these, every bridge-* program
	// beside this one and in the data folder's connectors folder is one,
	// named as its file.
	Connectors []app.Plugin `json:"connectors,omitempty"`
	// MCP is the address agents reach the org at over the Model Context
	// Protocol, http://ADDRESS/mcp, each with its bot's device token;
	// 127.0.0.1:7483 by default, "off" for none.
	MCP string `json:"mcp,omitempty"`
	// SignInWith are the OpenID Connect providers users may sign in
	// through, once each linked their account at one (comms-chat-teamd
	// sign-in-with link); none by default. No account is matched by its
	// email, and none is made at a first sign-in.
	SignInWith []ProviderSettings `json:"signInWith,omitempty"`
	// Passkeys set passkeys up (WebAuthn): the domain they are bound to,
	// and the origins of the pages that add and use them; none by default.
	Passkeys *core.PasskeySettings `json:"passkeys,omitempty"`
	// SecretsKeyFile holds the key the users' two-step keys are sealed
	// under in the database (AES-256-GCM): secrets.key in the data folder
	// by default, made at the first start, only this user may read it. Back
	// it up apart from the database: without it no two-step key opens (each
	// user turns two-step sign-in on again).
	SecretsKeyFile string `json:"secretsKeyFile,omitempty"`
}

// ProviderSettings are a provider users sign in through: the name users
// know it by, its issuer, and this server's client there (its secret in a
// file of its own, not in the settings).
type ProviderSettings struct {
	Name             string   `json:"name"`
	Issuer           string   `json:"issuer"`
	ClientID         string   `json:"clientId"`
	ClientSecretFile string   `json:"clientSecretFile,omitempty"`
	Scopes           []string `json:"scopes,omitempty"`
}

// providers reads the providers' secrets.
func providers(settings Config) ([]core.Provider, error) {
	var list []core.Provider
	for _, p := range settings.SignInWith {
		provider := core.Provider{Name: p.Name, Issuer: p.Issuer, ClientID: p.ClientID, Scopes: p.Scopes}
		if p.ClientSecretFile != "" {
			secret, err := disk.ReadFile(p.ClientSecretFile)
			if err != nil {
				return nil, fmt.Errorf("the sign-in provider %q's secret: %w", p.Name, err)
			}
			provider.ClientSecret = strings.TrimSpace(string(secret))
		}
		list = append(list, provider)
	}
	return list, nil
}

type GlobalFlags struct {
	Config *string `flagName:"config" flagShortName:"c" flagDescription:"Settings file, instead of the one in the user's config folder"`
}

type InitFlags struct {
	Org    string `flagName:"org" flagRequired:"true" flagDescription:"The org's name"`
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The owner's handle"`
	Name   string `flagName:"name" flagDescription:"The owner's name"`
	Device string `flagName:"device" flagDefault:"first device" flagDescription:"Names the device the token is for"`
}

type UserFlags struct {
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The user's handle"`
	Name   string `flagName:"name" flagDescription:"The user's name"`
	Role   string `flagName:"role" flagDefault:"member" flagDescription:"owner, admin, member, guest or bot"`
	Device string `flagName:"device" flagDefault:"first device" flagDescription:"Names the device the token is for"`
}

type BridgeFlags struct {
	Channel   string `flagName:"channel" flagRequired:"true" flagDescription:"The channel to bridge, by name"`
	Connector string `flagName:"connector" flagRequired:"true" flagDescription:"The connector: a plugin's name, such as bridge-fake"`
	Settings  string `flagName:"settings" flagDescription:"The account's settings, key=value,key=value"`
	// Credentials are read from a file, not the command line, which other
	// users see and shells keep.
	Credentials string `flagName:"credentials-file" flagDescription:"A file of the account's credentials, a key=value a line (identifier=…, password=…)"`
	Public      bool   `flagName:"public" flagDescription:"Messages go to the platform unless sent as internal notes (else internal unless sent as public)"`
	// Authorize gets the credentials through the platform's OAuth, in a
	// browser on this machine, instead of a file.
	Authorize bool `flagName:"authorize" flagDescription:"Authorize the account in a browser on this machine (OAuth; bridge-mastodon), instead of a credentials file"`
}

type BridgeEditFlags struct {
	Channel  string `flagName:"channel" flagRequired:"true" flagDescription:"The bridged channel, by name"`
	Settings string `flagName:"settings" flagDescription:"The account's settings, key=value,key=value: all of them, replacing those set"`
	// Credentials are read from a file, as bridge add's.
	Credentials string `flagName:"credentials-file" flagDescription:"A file of the account's credentials, a key=value a line: all of them, replacing those set"`
	Public      bool   `flagName:"public" flagDescription:"Messages go to the platform unless sent as internal notes from now on"`
	Internal    bool   `flagName:"internal" flagDescription:"Messages stay internal unless sent as public from now on"`
	Authorize   bool   `flagName:"authorize" flagDescription:"Authorize the account again in a browser on this machine (OAuth; bridge-mastodon)"`
	MoveTo      string `flagName:"move-to" flagDescription:"Move the bridge to another channel, by name"`
}

type BridgeChannelFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The bridged channel, by name"`
}

type RoleFlags struct {
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The user's handle"`
	Role   string `flagName:"role" flagRequired:"true" flagDescription:"owner, admin, member, guest or bot"`
}

type HandleFlags struct {
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The user's handle"`
}

type InviteFlags struct {
	Role    string `flagName:"role" flagDefault:"member" flagDescription:"admin, member or guest"`
	Expires string `flagName:"expires" flagDefault:"7d" flagDescription:"How long it is good for: 1d, 7d, 30d at most, 12h, 90m"`
	Uses    int    `flagName:"uses" flagDefault:"1" flagDescription:"How many accounts it makes"`
	Handle  string `flagName:"handle" flagDescription:"The handle it gives (a one-use invite); else the person picks one"`
	Name    string `flagName:"name" flagDescription:"The name it gives; the person may change it"`
}

type InviteRevokeFlags struct {
	ID string `flagName:"id" flagRequired:"true" flagDescription:"The invite's ID, as invite list prints it"`
}

type OrgFlags struct {
	Name        string `flagName:"name" flagDescription:"The org's new name"`
	EditLimit   string `flagName:"edit-limit" flagDescription:"How long after posting authors may edit: 15m, 24h, 0 for no limit"`
	DeleteLimit string `flagName:"delete-limit" flagDescription:"How long after posting authors may delete: 15m, 24h, 0 for no limit"`
}

type MoveFlags struct {
	Channel    string `flagName:"channel" flagRequired:"true" flagDescription:"The message's channel, by name"`
	Seq        int64  `flagName:"seq" flagRequired:"true" flagDescription:"The message's number in its channel (comms-chat-teamd history prints it)"`
	To         string `flagName:"to" flagDescription:"An existing channel whose topics are required, by name"`
	NewChannel string `flagName:"new-channel" flagDescription:"Or a new channel, its topics required, by name"`
	Title      string `flagName:"title" flagDescription:"The topic's title (the message's first words by default)"`
}

type ChannelDeleteFlags struct {
	Name string `flagName:"name" flagRequired:"true" flagDescription:"The channel's name"`
	Yes  bool   `flagName:"yes" flagDescription:"Delete without asking (nothing can bring it back)"`
}

type TopicDeleteFlags struct {
	Channel string `flagName:"channel" flagRequired:"true" flagDescription:"The topic's channel, by name"`
	Title   string `flagName:"title" flagRequired:"true" flagDescription:"The topic's title"`
	Yes     bool   `flagName:"yes" flagDescription:"Delete without asking (nothing can bring it back)"`
}

type GroupFlags struct {
	Name string `flagName:"name" flagRequired:"true" flagDescription:"The group's name"`
}

type ImportFlags struct {
	From string `flagName:"from" flagRequired:"true" flagDescription:"The export: its file (a zip, a .tar.gz, a .jsonl), or its folder unpacked"`
}

type ReceiptsFlags struct {
	Off bool `flagName:"off" flagDescription:"Switch them off in every channel (else on)"`
}

type PasswordFlags struct {
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The user's handle"`
}

type TokenFlags struct {
	Handle string `flagName:"handle" flagRequired:"true" flagDescription:"The user's handle"`
	Device string `flagName:"device" flagRequired:"true" flagDescription:"Names the device the token is for"`
}

func main() {
	// --version answers before the configuration is read (goframework R105).
	app.AnswerVersion(Name, Version)
	if err := cliflags.Execute(commands); err != nil {
		fmt.Fprintln(os.Stderr, Name+":", err)
		os.Exit(1)
	}
}

func commands() (*cliflags.Command, error) {
	root := &cliflags.Command{Name: Name, Description: "The comms-chat-team server daemon", Flags: &GlobalFlags{}, Handler: serve}
	user := &cliflags.Command{Name: "user", Description: "Manage users"}
	if err := user.AddCommand(
		&cliflags.Command{Name: "add", Description: "Add a user and print their first device's token (people: prefer invite create)", Flags: &UserFlags{}, Handler: addUser},
		&cliflags.Command{Name: "password", Description: "Set a user's password, asked for (or read from standard input), to sign in with", Flags: &PasswordFlags{}, Handler: setPassword},
		&cliflags.Command{Name: "role", Description: "Change a user's role", Flags: &RoleFlags{}, Handler: setRole},
		&cliflags.Command{Name: "deactivate", Description: "Deactivate a user: every device of theirs signed out, no sign-in", Flags: &HandleFlags{}, Handler: deactivate(true)},
		&cliflags.Command{Name: "reactivate", Description: "Reactivate a user (they sign in again)", Flags: &HandleFlags{}, Handler: deactivate(false)},
		&cliflags.Command{Name: "list", Description: "List the org's people", Handler: listUsers},
	); err != nil {
		return nil, err
	}
	invite := &cliflags.Command{Name: "invite", Description: "Manage invites: how people make their accounts"}
	if err := invite.AddCommand(
		&cliflags.Command{Name: "create", Description: "Make an invite and print its code, once", Flags: &InviteFlags{}, Handler: createInvite},
		&cliflags.Command{Name: "list", Description: "List the invites", Handler: listInvites},
		&cliflags.Command{Name: "revoke", Description: "End an invite", Flags: &InviteRevokeFlags{}, Handler: revokeInvite},
	); err != nil {
		return nil, err
	}
	bridge := &cliflags.Command{Name: "bridge", Description: "Manage the bridges to other platforms"}
	if err := bridge.AddCommand(
		&cliflags.Command{Name: "add", Description: "Bridge a channel to an account on a platform", Flags: &BridgeFlags{}, Handler: addBridge},
		&cliflags.Command{Name: "list", Description: "List the bridges", Handler: listBridges},
		&cliflags.Command{Name: "edit", Description: "Change a bridge's settings, credentials, default or channel", Flags: &BridgeEditFlags{}, Handler: editBridge},
		&cliflags.Command{Name: "remove", Description: "Remove a bridge: the channel keeps its history; what waits to be sent is dropped", Flags: &BridgeChannelFlags{}, Handler: bridgeAction("remove")},
		&cliflags.Command{Name: "pause", Description: "Pause a bridge: nothing read or sent until resumed", Flags: &BridgeChannelFlags{}, Handler: bridgeAction("pause")},
		&cliflags.Command{Name: "resume", Description: "Resume a bridge paused", Flags: &BridgeChannelFlags{}, Handler: bridgeAction("resume")},
		&cliflags.Command{Name: "retry", Description: "Put a bridge's failed sends back in its queue and start it again", Flags: &BridgeChannelFlags{}, Handler: bridgeAction("retry")},
	); err != nil {
		return nil, err
	}
	message := &cliflags.Command{Name: "message", Description: "Manage messages"}
	if err := message.AddCommand(
		&cliflags.Command{Name: "move", Description: "Turn a message and its thread into a new topic of a channel whose topics are required", Flags: &MoveFlags{}, Handler: moveToTopic},
	); err != nil {
		return nil, err
	}
	channel := &cliflags.Command{Name: "channel", Description: "Manage channels"}
	if err := channel.AddCommand(
		&cliflags.Command{Name: "delete", Description: "Delete a channel and everything in it, for good (files from disk too)", Flags: &ChannelDeleteFlags{}, Handler: deleteChannel},
	); err != nil {
		return nil, err
	}
	topic := &cliflags.Command{Name: "topic", Description: "Manage topics"}
	if err := topic.AddCommand(
		&cliflags.Command{Name: "delete", Description: "Delete a topic and its messages, for good", Flags: &TopicDeleteFlags{}, Handler: deleteTopic},
	); err != nil {
		return nil, err
	}
	org := &cliflags.Command{Name: "org", Description: "Show the org's settings, or change them", Flags: &OrgFlags{}, Handler: orgSettings}
	group := &cliflags.Command{Name: "group", Description: "Manage groups"}
	if err := group.AddCommand(
		&cliflags.Command{Name: "delete", Description: "Delete a group; its channels move to the top level", Flags: &GroupFlags{}, Handler: deleteGroup},
	); err != nil {
		return nil, err
	}
	imports := &cliflags.Command{Name: "import", Description: "Import from another chat"}
	if err := imports.AddCommand(
		&cliflags.Command{Name: "slack", Description: "Import a Slack export: users, channels, messages, threads, reactions", Flags: &ImportFlags{}, Handler: importSlack},
		&cliflags.Command{Name: "mattermost", Description: "Import a Mattermost bulk export (its .jsonl, or the zip mmctl makes): teams, channels, users, posts, threads, reactions, direct messages, files", Flags: &ImportFlags{}, Handler: importMattermost},
		&cliflags.Command{Name: "zulip", Description: "Import a Zulip export (its .tar.gz, or its folder unpacked): streams as channels of topics, users, messages, reactions, direct messages, files", Flags: &ImportFlags{}, Handler: importZulip},
	); err != nil {
		return nil, err
	}
	err := root.AddCommand(
		&cliflags.Command{Name: "version", Description: "Print the version", Handler: func(*cliflags.Invocation) error { fmt.Println(Name, Version); return nil }},
		&cliflags.Command{Name: "serve", Description: "Serve the org to client daemons", Handler: serve},
		bridge,
		imports,
		&cliflags.Command{Name: "init", Description: "Set up the org and its owner, and print the owner's token", Flags: &InitFlags{}, Handler: initOrg},
		user,
		&cliflags.Command{Name: "token", Description: "Print a token for another device of a user", Flags: &TokenFlags{}, Handler: issueToken},
		&cliflags.Command{Name: "receipts", Description: "Switch read receipts on or off for the whole org", Flags: &ReceiptsFlags{}, Handler: orgReceipts},
		invite,
		org,
		group,
		message,
		channel,
		topic,
	)
	return root, err
}

// settings loads the settings and fills in the defaults.
func settings(invocation *cliflags.Invocation) (Config, disk.Places, error) {
	places, err := disk.UserPlaces(Name)
	if err != nil {
		return Config{}, places, err
	}
	file := filepath.Join(places.Config, Name+".json")
	if globals, ok := invocation.Globals.(*GlobalFlags); ok && globals.Config != nil {
		file = *globals.Config
	}
	var settings Config
	if _, err := config.Load(&settings, source.Open(file), source.Environment("COMMS_CHAT_TEAM_SERVER")); err != nil {
		return settings, places, err
	}
	if settings.Database == "" {
		settings.Database = filepath.Join(places.Data, "server.db")
	}
	if len(settings.Listen) == 0 {
		// a folder where the socket's whole path fits (vfs-source-disk's
		// SocketFolder, R411), the runtime folder where none does
		sockets, err := disk.SocketFolder(places.Runtime, len("server.sock"))
		if err != nil {
			sockets = places.Runtime
		}
		settings.Listen = []string{
			"unix://" + filepath.ToSlash(filepath.Join(sockets, "server.sock")),
			"ws://127.0.0.1:7480/clients",
		}
	}
	if settings.KeepEvents <= 0 {
		settings.KeepEvents = 7 * 24 * time.Hour
	}
	if settings.Files == "" {
		settings.Files = filepath.Join(places.Data, "files")
	}
	if settings.MCP == "" {
		settings.MCP = "127.0.0.1:7483"
	}
	if settings.SecretsKeyFile == "" {
		settings.SecretsKeyFile = filepath.Join(places.Data, "secrets.key")
	}
	return settings, places, nil
}

// open opens the database, making its folder, with the secrets key
// (secretsKeyFile, made when missing).
func open(settings Config, options core.Options) (*core.Core, error) {
	if err := disk.MkdirAll(filepath.Dir(settings.Database), 0o700); err != nil {
		return nil, err
	}
	key, err := seal.KeyFile(settings.SecretsKeyFile) // the file transport.TokenFile made before: the same key (R215)
	if err != nil {
		return nil, fmt.Errorf("the secrets key %s: %w", settings.SecretsKeyFile, err)
	}
	options.SecretsKey = key
	return core.Open(settings.Database, options)
}

func initOrg(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*InitFlags)
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, token, err := c.Init(ctx, flags.Org, core.NewUser{Handle: flags.Handle, Name: flags.Name}, flags.Device)
		if err != nil {
			return err
		}
		fmt.Printf("org %q set up; owner @%s\ntoken for %q (shown once): %s\n", flags.Org, owner.Handle, flags.Device, token)
		return nil
	})
}

func addUser(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*UserFlags)
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		user, token, err := c.AddUser(ctx, core.NewUser{Handle: flags.Handle, Name: flags.Name, Role: chatapi.Role(flags.Role)}, flags.Device)
		if err != nil {
			return err
		}
		fmt.Printf("user @%s added (%s)\ntoken for %q (shown once): %s\n", user.Handle, user.Role, flags.Device, token)
		return nil
	})
}

func orgReceipts(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*ReceiptsFlags)
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		if err := c.SetOrgReceipts(ctx, !flags.Off); err != nil {
			return err
		}
		fmt.Printf("read receipts %s; client daemons connected now see it once they read the org again\n", map[bool]string{true: "off", false: "on"}[flags.Off])
		return nil
	})
}

func setPassword(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*PasswordFlags)
	secret, err := prompt.NewSecret(fmt.Sprintf("New password for @%s: ", strings.TrimPrefix(flags.Handle, "@")))
	if err != nil {
		return err
	}
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		if err := c.ResetPassword(ctx, flags.Handle, secret); err != nil {
			return err
		}
		fmt.Printf("@%s's password set: comms-chat-teamd setup --server <address> --handle %s signs in with it\n", strings.TrimPrefix(flags.Handle, "@"), strings.TrimPrefix(flags.Handle, "@"))
		return nil
	})
}

func issueToken(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*TokenFlags)
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		token, err := c.IssueToken(ctx, flags.Handle, flags.Device)
		if err != nil {
			return err
		}
		fmt.Printf("token for @%s's %q (shown once): %s\n", flags.Handle, flags.Device, token)
		return nil
	})
}

func addBridge(invocation *cliflags.Invocation) error {
	flags := invocation.Flags.(*BridgeFlags)
	settings := parseSettings(flags.Settings)
	credentials, err := readCredentials(flags.Credentials)
	if err != nil {
		return err
	}
	if flags.Authorize {
		if flags.Connector != mastodon.Name {
			return fmt.Errorf("--authorize is for %s; give the others a credentials file", mastodon.Name)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		authorized, err := mastodon.Authorize(ctx, settings["instance"], func(address string) {
			fmt.Printf("Open this address in a browser, on this machine, and allow the app there:\n  %s\n", address)
		})
		if err != nil {
			return err
		}
		for key, value := range authorized {
			credentials[key] = value
		}
	}
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, err := c.Owner(ctx)
		if err != nil {
			return err
		}
		channel, err := c.ChannelNamed(ctx, strings.TrimPrefix(flags.Channel, "#"))
		if err != nil {
			return err
		}
		account, err := c.AddBridge(ctx, owner, core.NewBridge{ChannelID: channel.ID, Connector: flags.Connector, Settings: settings,
			Credentials: credentials, PublicDefault: flags.Public})
		if err != nil {
			return err
		}
		fmt.Printf("#%s bridged through %s (account %s); a running server starts it within seconds\n", channel.Name, account.Connector, account.ID)
		return nil
	})
}

func importMattermost(invocation *cliflags.Invocation) error {
	from := invocation.Flags.(*ImportFlags).From
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, err := c.Owner(ctx)
		if err != nil {
			return err
		}
		folder, err := disk.Open(filepath.Dir(from))
		if err != nil {
			return err
		}
		defer folder.Close()
		var export io.ReadCloser
		var files vfs.FS = folder // beside the .jsonl
		if strings.EqualFold(filepath.Ext(from), ".zip") {
			// mmctl's zip: the export's .jsonl at its top, its files beside.
			archive, err := vfszip.Open(ctx, folder, filepath.Base(from))
			if err != nil {
				return err
			}
			defer archive.Close()
			files = archive
			entries, err := vfs.ReadDir(ctx, archive, ".")
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name, ".jsonl") {
					if export, err = archive.Open(ctx, entry.Name); err != nil {
						return err
					}
					break
				}
			}
			if export == nil {
				return fmt.Errorf("%s holds no .jsonl", from)
			}
		} else if export, err = folder.Open(ctx, filepath.Base(from)); err != nil {
			return err
		}
		defer export.Close()
		report, err := c.ImportMattermost(ctx, owner, export, files)
		fmt.Printf("imported %d users, %d channels, %d messages, %d reactions; %d posts in channels the export does not list left out\n",
			report.Users, report.Channels, report.Messages, report.Reactions, report.Skipped)
		if err == nil && report.Users > 0 {
			fmt.Println("the users imported sign in once given a password (user password --handle <handle>), or a token (token --handle <handle> --device <name>)")
		}
		return err
	})
}

func importZulip(invocation *cliflags.Invocation) error {
	from := invocation.Flags.(*ImportFlags).From
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, err := c.Owner(ctx)
		if err != nil {
			return err
		}
		var export vfs.FS
		if info, err := os.Stat(from); err != nil {
			return err
		} else if info.IsDir() {
			folder, err := disk.Open(from)
			if err != nil {
				return err
			}
			defer folder.Close()
			export = folder
		} else {
			folder, err := disk.Open(filepath.Dir(from))
			if err != nil {
				return err
			}
			defer folder.Close()
			archive, err := vfstar.Open(ctx, folder, filepath.Base(from)) // its compression told from its bytes
			if err != nil {
				return err
			}
			defer archive.Close()
			export = archive
		}
		report, err := c.ImportZulip(ctx, owner, export)
		fmt.Printf("imported %d users, %d channels, %d messages, %d reactions; %d messages left out (Zulip's own bots', notes to self)\n",
			report.Users, report.Channels, report.Messages, report.Reactions, report.Skipped)
		if err == nil && report.Users > 0 {
			fmt.Println("the users imported sign in once given a password (user password --handle <handle>), or a token (token --handle <handle> --device <name>)")
		}
		return err
	})
}

func importSlack(invocation *cliflags.Invocation) error {
	from := invocation.Flags.(*ImportFlags).From
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		owner, err := c.Owner(ctx)
		if err != nil {
			return err
		}
		var export vfs.FS
		if info, err := os.Stat(from); err != nil {
			return err
		} else if info.IsDir() {
			folder, err := disk.Open(from)
			if err != nil {
				return err
			}
			defer folder.Close()
			export = folder
		} else {
			folder, err := disk.Open(filepath.Dir(from))
			if err != nil {
				return err
			}
			defer folder.Close()
			archive, err := vfszip.Open(ctx, folder, filepath.Base(from))
			if err != nil {
				return err
			}
			defer archive.Close()
			export = archive
		}
		report, err := c.ImportSlack(ctx, owner, export)
		fmt.Printf("imported %d users, %d channels, %d messages, %d reactions; %d messages of other kinds left out\n",
			report.Users, report.Channels, report.Messages, report.Reactions, report.Skipped)
		if err == nil && report.Users > 0 {
			fmt.Println("the users imported sign in once given a password (user password --handle <handle>), or a token (token --handle <handle> --device <name>)")
		}
		return err
	})
}

func listBridges(invocation *cliflags.Invocation) error {
	return withCore(invocation, func(ctx context.Context, c *core.Core) error {
		accounts, err := c.BridgeAccounts(ctx)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			state := "ok"
			if account.LastError != "" {
				state = account.LastError
			}
			fmt.Printf("%s  channel %s  %s  cursor %q  %s\n", account.ID, account.ChannelID, account.Connector, account.Cursor, state)
		}
		return nil
	})
}

// withCore runs do on the database. A server running meanwhile sees the
// change, but its streams hear of the events it appended at its next own
// commit. Its files are the server's (an import keeps files).
func withCore(invocation *cliflags.Invocation, do func(context.Context, *core.Core) error) error {
	settings, _, err := settings(invocation)
	if err != nil {
		return err
	}
	if err := disk.MkdirAll(settings.Files, 0o700); err != nil {
		return err
	}
	blobs, err := disk.Open(settings.Files)
	if err != nil {
		return err
	}
	defer blobs.Close()
	c, err := open(settings, core.Options{Blobs: blobs, MaxFile: settings.MaxFileMiB << 20})
	if err != nil {
		return err
	}
	defer c.Close()
	return do(context.Background(), c)
}

// daemon is the server while it runs.
type daemon struct {
	wake    server.Wake
	live    *server.Live
	core    *core.Core
	clients *app.Clients
	plugins *app.Plugins
	bridges *bridges.Host
	blobs   *disk.FS
	lock    *disk.Lock
	mcp     *httpserver.Server
}

func serve(invocation *cliflags.Invocation) error {
	settings, places, err := settings(invocation)
	if err != nil {
		return err
	}
	if err := disk.MkdirAll(places.Runtime, 0o700); err != nil {
		return err
	}
	lock, err := disk.Single(context.Background(), Name)
	if errors.Is(err, vfs.ErrLocked) {
		return errors.New("another comms-chat-team-server runs for this user")
	} else if err != nil {
		return err
	}
	d := &daemon{lock: lock}
	// The connectors: plugins named, and bridge-* programs found beside this
	// one and in the data folder's connectors folder, as they come.
	folders := []app.PluginFolder{{Path: filepath.Join(places.Data, "connectors"), Pattern: "bridge-*", Poll: app.Duration(30 * time.Second)}}
	if executable, err := os.Executable(); err == nil {
		folders = append(folders, app.PluginFolder{Path: filepath.Dir(executable), Pattern: "bridge-*", Poll: app.Duration(30 * time.Second)})
	}
	if err := disk.MkdirAll(filepath.Join(places.Data, "connectors"), 0o700); err != nil {
		return err
	}
	d.plugins = app.NewPlugins(app.PluginsConfig{Plugins: settings.Connectors, Folders: folders, Kinds: app.ExternalOnly})
	app.Run(app.App[Config]{
		Name:        Name,
		Version:     Version,
		Config:      settings,
		Logging:     logconfig.Config{Level: logconfig.Info},
		StopTimeout: 20 * time.Second,
		Start:       d.start,
		Run:         d.run,
		Stop:        d.stop,
	}, d.plugins)
	return nil
}

func (thisRef *daemon) start(ctx context.Context, a *app.Context[Config]) error {
	settings := a.Config()
	var err error
	if err := disk.MkdirAll(settings.Files, 0o700); err != nil {
		return err
	}
	if thisRef.blobs, err = disk.Open(settings.Files); err != nil {
		return err
	}
	signInWith, err := providers(settings)
	if err != nil {
		return err
	}
	if thisRef.core, err = open(settings, core.Options{Appended: thisRef.wake.Appended, Blobs: thisRef.blobs, MaxFile: settings.MaxFileMiB << 20, Outbound: func() {
		if thisRef.bridges != nil {
			thisRef.bridges.Wake()
		}
	}, SignInWith: signInWith, Passkeys: settings.Passkeys}); err != nil {
		return err
	}
	thisRef.bridges = bridges.New(thisRef.core, bridges.PluginOpener{Named: func(name string) protocol.Opener { return thisRef.plugins.Named(name) },
		List: thisRef.plugins.Names, Caller: func(name string) protocol.Caller { return thisRef.plugins.Named(name) }}, a.Log.Warningf)
	if _, err := thisRef.core.Org(ctx); errors.Is(err, core.ErrNoOrg) {
		thisRef.core.Close()
		return fmt.Errorf("no org in %s yet: run %s init first", settings.Database, Name)
	} else if err != nil {
		thisRef.core.Close()
		return err
	}
	info := chatapi.ServerInfo{Version: Version, MaxFileMiB: settings.MaxFileMiB, KeepEvents: settings.KeepEvents, MCP: settings.MCP}
	if info.MaxFileMiB <= 0 {
		info.MaxFileMiB = core.DefaultMaxFile >> 20
	}
	if settings.MCP != "off" {
		info.MCP = "http://" + settings.MCP + "/mcp"
	}
	if settings.Passkeys != nil {
		info.PasskeysID = settings.Passkeys.ID
	}
	served := server.NewWith(thisRef.core, server.Options{Bridges: thisRef.bridges, Info: info, Authorize: bridges.NewAuthorizers(),
		Audit: a.Log.Infof})
	live := served.Live()
	thisRef.clients = app.NewClients(app.ClientsConfig{
		Listen:  settings.Listen,
		TLS:     settings.TLS,
		Origins: settings.Origins,
		Admit:   server.Admit(thisRef.core),
		Kept:    server.Kept(thisRef.core),
		// Who is there: the presence state (Live).
		Connected: live.Connected,
		Disconnected: func(client *app.Client, err error) {
			live.Disconnected(client, err)
			a.Log.Debugf("client %d (%s, %s) left: %v", client.ID(), client.Name(), client.Identity(), err)
		},
	}, app.Implement[chatapi.Server](served, chatapi.Version))
	thisRef.wake.Follow(thisRef.clients)
	live.Follow(thisRef.clients)
	thisRef.live = live
	if err := thisRef.clients.Start(ctx, app.Info{Name: a.Name, Version: a.Version}, a.LogPipe()); err != nil {
		thisRef.core.Close()
		return err
	}
	for _, address := range thisRef.clients.Addresses() {
		a.Log.Infof("serving clients at %s", address)
	}
	if settings.MCP != "off" {
		listener, err := net.Listen("tcp", settings.MCP)
		if err != nil {
			thisRef.clients.Stop(ctx)
			thisRef.core.Close()
			return fmt.Errorf("serving agents (MCP) at %s: %w", settings.MCP, err)
		}
		mux := httpserver.NewMux(httpserver.Recover(nil))
		mux.Handle("/mcp", mcp.Handler(thisRef.core, Version, settings.Origins))
		thisRef.mcp = &httpserver.Server{HTTP: &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}}
		go thisRef.mcp.Serve(listener)
		a.Log.Infof("serving agents (MCP) at http://%s/mcp", listener.Addr())
	}
	return nil
}

// run runs the bridges, and prunes the events older than the settings
// keep, every hour.
func (thisRef *daemon) run(ctx context.Context, a *app.Context[Config]) error {
	go thisRef.bridges.Run(ctx)
	go thisRef.live.Run(ctx) // do-not-disturb ends at its time
	keep := a.Config().KeepEvents
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if deleted, err := thisRef.core.PruneEvents(ctx, time.Now().Add(-keep)); err != nil {
			a.Log.Warningf("pruning events: %v", err)
		} else if deleted > 0 {
			a.Log.Infof("pruned %d events older than %s", deleted, keep)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (thisRef *daemon) stop(ctx context.Context, a *app.Context[Config]) error {
	if thisRef.mcp != nil {
		thisRef.mcp.Shutdown(ctx)
	}
	thisRef.clients.Stop(ctx)
	err := thisRef.core.Close()
	thisRef.blobs.Close()
	thisRef.lock.Unlock()
	return err
}
