// Package clientapi is the contract between the client daemon and the UIs
// (terminal, desktop, web): Client, which the client daemon offers over
// goframework.io's application protocol on a Unix socket and a loopback
// WebSocket, and the types it carries. Both sides import it; the stubs are
// generated:
//
//	go generate ./clientapi
//
// The client daemon keeps its updates (goframework.io's kept events, its
// cache their log), each an Update named by its Kind: a UI taking them
// (Taking) reads State as its Reload and follows on from its
// LastUpdateID, and after a disconnect gets every update it missed, in
// order. The client daemon answers from its own cache, so a UI works while the
// server is away: history already fetched reads, and what is sent waits in
// the outbox.
package clientapi

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/codemodify/comms-chat-team/chatapi"
	"goframework.io/app-spec/protocol"
)

//go:generate go run goframework.io/app-plugin/stub Client
//go:generate go run goframework.io/app-plugin/stub -typescript ../web/src/clientapi.ts -events Client=ClientEvents -states Client=ClientStates Client

// Version is the version of the Client API.
const Version = "0.6.0"

// Client is offered by the client daemon to the UIs.
type Client interface {
	// State returns the org as the client daemon knows it, the
	// connection's state, the outbox and the drafts, current at an update.
	State(ctx context.Context) (State, error)

	// History returns a page of a channel's messages or a topic's: from the
	// cache when it holds the page, else from the server (and then kept).
	// Offline, what the cache holds.
	History(ctx context.Context, query chatapi.HistoryQuery) (chatapi.HistoryPage, error)
	// Topics returns a channel's topics; offline, those the cache holds.
	Topics(ctx context.Context, query chatapi.TopicQuery) ([]chatapi.Topic, error)

	// Send puts a message in the outbox and returns it at once, pending:
	// the client daemon sends it when it can, and tells how it went as
	// outbox updates. A message the server refuses stays in the outbox,
	// failed, holding back the channel's later ones, until it is retried
	// or discarded.
	Send(ctx context.Context, draft Outgoing) (OutboxItem, error)
	// Retry sends a failed message again; Discard drops it from the outbox.
	Retry(ctx context.Context, clientMsgID string) error
	Discard(ctx context.Context, clientMsgID string) error

	// SetDraft keeps what is typed in a conversation; an empty text drops
	// the draft.
	SetDraft(ctx context.Context, draft Draft) error

	// These go to the server at once; ErrOffline while it is away.
	Edit(ctx context.Context, edit chatapi.MessageEdit) (chatapi.Message, error)
	Delete(ctx context.Context, messageID string) error
	// MoveToTopic turns a message and its thread into a new topic of a
	// channel whose topics are required (chatapi.Server's).
	MoveToTopic(ctx context.Context, move chatapi.TopicMove) (chatapi.Topic, error)
	// DeleteChannel and DeleteTopic delete for good (chatapi.Server's);
	// DeleteChannel wants a Reauthenticate grant.
	DeleteChannel(ctx context.Context, del chatapi.ChannelDelete) error
	DeleteTopic(ctx context.Context, topicID string) error
	MarkRead(ctx context.Context, mark chatapi.ReadMark) error
	// Receipts returns how far a channel's other members read it
	// (chatapi.Server.Receipts); ReceiptMoved events tell what changes.
	Receipts(ctx context.Context, channelID string) ([]chatapi.Receipt, error)
	// SendReceipts switches the user's read receipts on or off.
	SendReceipts(ctx context.Context, send bool) error
	CreateGroup(ctx context.Context, group chatapi.NewGroup) (chatapi.Group, error)
	UpdateGroup(ctx context.Context, update chatapi.GroupUpdate) (chatapi.Group, error)
	CreateChannel(ctx context.Context, channel chatapi.NewChannel) (chatapi.Channel, error)
	UpdateChannel(ctx context.Context, update chatapi.ChannelUpdate) (chatapi.Channel, error)
	JoinChannel(ctx context.Context, channelID string) error
	LeaveChannel(ctx context.Context, channelID string) error
	AddMembers(ctx context.Context, members chatapi.Members) error
	OpenDirect(ctx context.Context, userIDs []string) (chatapi.Channel, error)
	UpdateTopic(ctx context.Context, update chatapi.TopicUpdate) (chatapi.Topic, error)
	EditHistory(ctx context.Context, messageID string) ([]chatapi.Revision, error)
	React(ctx context.Context, reaction chatapi.Reaction) (chatapi.Message, error)
	// Approve sends an agent's message awaiting approval to the platform.
	Approve(ctx context.Context, messageID string) (chatapi.Message, error)
	// SetPassword, RemovePassword, StartTwoStep, ConfirmTwoStep and
	// StopTwoStep change how the user signs in (chatapi.Server's).
	SetPassword(ctx context.Context, change chatapi.PasswordChange) error
	RemovePassword(ctx context.Context, password string) error
	StartTwoStep(ctx context.Context) (chatapi.TwoStepKey, error)
	ConfirmTwoStep(ctx context.Context, code string) ([]string, error)
	StopTwoStep(ctx context.Context, password string) error
	// SignInMethods, BeginSignInWith, LinkSignInWith, UnlinkSignInWith,
	// BeginPasskey, BeginPasskeyCheck, FinishPasskey and RemovePasskey are
	// chatapi.Server's too. The daemon is signed in, so a provider's flow
	// begun through it links the user's account there, and a passkey's
	// ceremony registers a passkey (the web page runs it: a passkey needs
	// a browser), each once the user proved it is them (chatapi.Reauth).
	SignInMethods(ctx context.Context) (chatapi.SignInMethods, error)
	BeginSignInWith(ctx context.Context, begin chatapi.SignInWithBegin) (chatapi.SignInWithStart, error)
	LinkSignInWith(ctx context.Context, answer chatapi.SignInWithAnswer) error
	UnlinkSignInWith(ctx context.Context, provider string) error
	BeginPasskey(ctx context.Context, reauth chatapi.Reauth) (chatapi.PasskeyStart, error)
	BeginPasskeyCheck(ctx context.Context) (chatapi.PasskeyStart, error)
	FinishPasskey(ctx context.Context, answer chatapi.PasskeyAnswer) (chatapi.Passkey, error)
	RemovePasskey(ctx context.Context, id string) error
	Search(ctx context.Context, query chatapi.SearchQuery) (chatapi.SearchResults, error)
	// Upload and Download go to the server; ErrOffline while it is away.
	Upload(ctx context.Context, file chatapi.NewFile, data io.Reader) (chatapi.File, error)
	Download(ctx context.Context, fileID string) (io.ReadCloser, error)

	// Signing in from a UI, while the daemon is signed out (SignedOut) or
	// has no server set up (Offline): the daemon reaches the server
	// without a token, signs in, keeps this device's token in its settings
	// and connects with it. The cache is read again from the server when
	// the user (or the server) is not the one it held.
	//
	// SignInOptions asks a server (server, or the one set up when empty)
	// how it lets people sign in.
	SignInOptions(ctx context.Context, server string) (chatapi.SignInOptions, error)
	// SignIn signs in with a handle and password (and the authenticator
	// app's code: chatapi.ErrCodeNeeded asks for it, the same sign-in
	// again with Code finishes it), with a passkey's answer to a ceremony
	// BeginPasskeySignIn began, with a token the server's admin printed
	// (bots), or makes the account an invite's code is for (Invite, with
	// the handle, name and password the person picks; chatapi.RedeemInvite)
	// and signs it in.
	SignIn(ctx context.Context, signIn SignIn) (chatapi.User, error)
	// BeginPasskeySignIn begins a passkey's sign-in at a server, its
	// options for the browser (the web UI runs it).
	BeginPasskeySignIn(ctx context.Context, server string) (chatapi.PasskeyStart, error)
	// StartProvider begins a provider's flow in the browser, the browser
	// coming back to a port of this machine the daemon listens on: a
	// sign-in, or (Link, signed in) linking the user's account there. It
	// returns the address the browser opens, which the daemon opens itself
	// when Open says so and a browser could show it (not over SSH, nor
	// without a display, nor with COMMS_CHAT_TEAM_NO_BROWSER set).
	// FinishProvider waits for the browser's return and signs in (or
	// links): chatapi.ErrCodeNeeded asks for the authenticator app's code,
	// and FinishProvider with it finishes. A new StartProvider replaces a
	// flow begun.
	StartProvider(ctx context.Context, start ProviderStart) (chatapi.SignInWithStart, error)
	FinishProvider(ctx context.Context, code string) (chatapi.User, error)
	// SignOut signs this device out: its token revoked at the server (when
	// reachable), dropped from the settings, the cache emptied; the daemon
	// is SignedOut after it.
	SignOut(ctx context.Context) error

	// UpdateProfile, Devices, RevokeDevice, SetNotify and SetDoNotDisturb
	// are chatapi.Server's (ErrOffline while it is away).
	UpdateProfile(ctx context.Context, update chatapi.ProfileUpdate) (chatapi.User, error)
	Devices(ctx context.Context) ([]chatapi.Device, error)
	RevokeDevice(ctx context.Context, id string) error
	SetNotify(ctx context.Context, notify chatapi.ChannelNotify) error
	SetDoNotDisturb(ctx context.Context, dnd chatapi.DoNotDisturb) error
	// Typing says the user is typing in a conversation (every
	// chatapi.TypingFor/2 while it goes on); nothing is said while the
	// server is away. The members typing are the TypingStateName state.
	Typing(ctx context.Context, typing chatapi.Typing) error
	// SetAway says the user is away (or back) on this device. The daemon
	// is away by itself while no UI is connected to it.
	SetAway(ctx context.Context, away bool) error

	// The admins' calls are chatapi.Server's, passed on (ErrOffline while
	// the server is away); the server checks the roles. The sensitive ones
	// take a Reauthenticate grant's token as their Reauth (chatapi's
	// admin.go says which): ask the user's password, Reauthenticate, keep
	// the grant for its life (chatapi.ReauthFor) and give it to each.
	Reauthenticate(ctx context.Context, reauth chatapi.Reauth) (chatapi.ReauthGrant, error)
	People(ctx context.Context) ([]chatapi.Person, error)
	UpdateUser(ctx context.Context, update chatapi.UserUpdate) (chatapi.User, error)
	AddBot(ctx context.Context, bot chatapi.NewBot) (chatapi.BotAdded, error)
	IssueToken(ctx context.Context, issue chatapi.TokenIssue) (string, error)
	SetUserPassword(ctx context.Context, set chatapi.UserPassword) error
	UserDevices(ctx context.Context, userID string) ([]chatapi.Device, error)
	RevokeUserDevice(ctx context.Context, device chatapi.UserDevice) error
	CreateInvite(ctx context.Context, invite chatapi.NewInvite) (chatapi.InviteCreated, error)
	Invites(ctx context.Context) ([]chatapi.Invite, error)
	RevokeInvite(ctx context.Context, id string) error
	DeleteGroup(ctx context.Context, id string) error
	RemoveMembers(ctx context.Context, members chatapi.Members) error
	ChannelFiles(ctx context.Context, query chatapi.FilesQuery) (chatapi.FilesPage, error)
	Directory(ctx context.Context, query chatapi.DirectoryQuery) ([]chatapi.DirectoryEntry, error)
	UpdateOrg(ctx context.Context, update chatapi.OrgUpdate) (chatapi.Org, error)
	ServerInfo(ctx context.Context) (chatapi.ServerInfo, error)
	Connectors(ctx context.Context) ([]chatapi.Connector, error)
	Bridges(ctx context.Context) ([]chatapi.Bridge, error)
	AddBridge(ctx context.Context, bridge chatapi.NewBridge) (chatapi.Bridge, error)
	UpdateBridge(ctx context.Context, update chatapi.BridgeUpdate) (chatapi.Bridge, error)
	RemoveBridge(ctx context.Context, id string) error
	PauseBridge(ctx context.Context, pause chatapi.BridgePause) (chatapi.Bridge, error)
	RetryBridge(ctx context.Context, id string) (chatapi.Bridge, error)
	TestBridge(ctx context.Context, test chatapi.BridgeTest) (chatapi.BridgeTested, error)
	// StartBridgeAuthorize begins authorizing a connector's account in the
	// browser (a connector whose form says OAuth: Mastodon), the browser
	// coming back to a port of this machine the daemon listens on; the
	// server registers its app for it. It returns the address the browser
	// opens, which the daemon opens itself when Open says so (as
	// StartProvider). FinishBridgeAuthorize waits for the browser's return
	// and has the server get the account's tokens: it returns their
	// reference (never the tokens), for AddBridge's or UpdateBridge's
	// CredentialsRef. A new StartBridgeAuthorize replaces one begun.
	StartBridgeAuthorize(ctx context.Context, start BridgeAuthorizeStart) (chatapi.SignInWithStart, error)
	FinishBridgeAuthorize(ctx context.Context) (chatapi.BridgeAuthorized, error)
	// Import streams an export to the server and returns its preview;
	// RunImport imports it (the owners only).
	Import(ctx context.Context, start chatapi.ImportStart, data io.Reader) (chatapi.ImportPreview, error)
	RunImport(ctx context.Context, run chatapi.ImportRun) (chatapi.Imported, error)
}

// BridgeAuthorizeStart begins authorizing a connector's account
// (Client.StartBridgeAuthorize): the connector, its settings (Mastodon's
// instance), the Reauthenticate grant's token; Open asks the daemon to
// open the browser.
type BridgeAuthorizeStart struct {
	Connector string            `json:"connector"`
	Settings  map[string]string `json:"settings,omitempty"`
	Reauth    string            `json:"reauth,omitempty"`
	Open      bool              `json:"open,omitempty"`
}

// SignIn is a sign-in from a UI (Client.SignIn): at Server (the one set up
// when empty), one of a handle and password (Code after
// chatapi.ErrCodeNeeded), a passkey's answer, an admin's token, or an
// invite's code; Device names this device (the machine's name by default).
type SignIn struct {
	Server   string                 `json:"server,omitempty"`
	Handle   string                 `json:"handle,omitempty"`
	Password string                 `json:"password,omitempty"`
	Code     string                 `json:"code,omitempty"`
	Device   string                 `json:"device,omitempty"`
	Passkey  *chatapi.PasskeyAnswer `json:"passkey,omitempty"`
	Token    string                 `json:"token,omitempty"`
	// Invite is an invite's code: the account is made (Handle when the
	// invite names none, Name, Password) and signed in.
	Invite string `json:"invite,omitempty"`
	Name   string `json:"name,omitempty"`
}

// ProviderStart begins a provider's flow (Client.StartProvider): at Server
// (signing in; the one set up when empty), through Provider, as the
// server's settings name it. Link links the signed-in user's account
// instead, once Reauth proves it is them. Open asks the daemon to open the
// browser.
type ProviderStart struct {
	Server   string          `json:"server,omitempty"`
	Provider string          `json:"provider"`
	Device   string          `json:"device,omitempty"`
	Link     bool            `json:"link,omitempty"`
	Reauth   *chatapi.Reauth `json:"reauth,omitempty"`
	Open     bool            `json:"open,omitempty"`
}

// TypingStateName is the state the daemon keeps for its UIs of who is
// typing, a []chatapi.Typing (the user's own typing left out); presence is
// chatapi.PresenceStateName's, a []chatapi.Presence, passed on from the
// server (empty while it is away).
const TypingStateName = "typing"

// ClientStates are the states the daemon keeps for its UIs, for the
// generated TypeScript (the stub's -states).
var ClientStates = protocol.States{
	chatapi.PresenceStateName: []chatapi.Presence(nil),
	TypingStateName:           []chatapi.Typing(nil),
}

// Connection is the client daemon's link to the server.
type Connection struct {
	// State: "connecting" (never connected yet, or again after a loss),
	// "syncing" (connected, catching up), "online", "offline" (no server
	// set up), "signed-out" (a server set up, and no token for it, or the
	// server refused it): the UIs show a sign-in screen for the last two.
	State ConnectionState `json:"state"`
	// Server is the server's address.
	Server string `json:"server"`
	// Since is when the state began.
	Since time.Time `json:"since"`
	// Error is why the last connection ended or failed, if it did.
	Error string `json:"error,omitempty"`
}

// ConnectionState names a Connection's state.
type ConnectionState string

const (
	Connecting ConnectionState = "connecting"
	Syncing    ConnectionState = "syncing"
	Online     ConnectionState = "online"
	Offline    ConnectionState = "offline"
	SignedOut  ConnectionState = "signed-out"
)

// SignInWanted reports whether the UIs show the sign-in screen: no server
// set up, or none signed in to.
func (thisRef Connection) SignInWanted() bool {
	return thisRef.State == Offline || thisRef.State == SignedOut
}

// State is what the client daemon knows, at one update.
type State struct {
	Connection Connection `json:"connection"`
	// Known reports whether the org was ever read from the server; until
	// it was, the org's fields are empty.
	Known    bool                `json:"known"`
	Org      chatapi.Org         `json:"org"`
	Me       chatapi.User        `json:"me"`
	Users    []chatapi.User      `json:"users"`
	Groups   []chatapi.Group     `json:"groups"`
	Channels []Channel           `json:"channels"`
	Reads    []chatapi.ReadState `json:"reads"`
	Outbox   []OutboxItem        `json:"outbox"`
	Drafts   []Draft             `json:"drafts"`
	// Prefs are the user's preferences: how they hear of each channel,
	// do-not-disturb.
	Prefs chatapi.Prefs `json:"prefs,omitzero"`
	// LastUpdateID is the update the state is current at: follow the
	// updates on from it (a Reload's cursor).
	LastUpdateID int64 `json:"lastUpdateId"`
}

// Unread reports whether a topic has messages after the user's read
// pointers: its channel's and its own.
func (thisRef State) Unread(topic chatapi.Topic) bool {
	read, member := int64(0), false
	for _, c := range thisRef.Channels {
		if c.ID == topic.ChannelID {
			member = c.Member
		}
	}
	for _, r := range thisRef.Reads {
		if r.ChannelID == topic.ChannelID && (r.TopicID == "" || r.TopicID == topic.ID) {
			read = max(read, r.LastReadSeq)
		}
	}
	return member && topic.LastSeq > read
}

// Channel is a channel with what the user has not read of it.
type Channel struct {
	chatapi.Channel
	// Member reports whether the user is a member.
	Member bool `json:"member"`
	// Unread is how many messages came after the user's read pointer;
	// Mentions how many of them mention the user.
	Unread   int64 `json:"unread"`
	Mentions int64 `json:"mentions"`
}

// Notification is a message the user should hear of: it mentions them.
type Notification struct {
	Message chatapi.Message `json:"message"`
	// Title and Body are what a desktop notification says.
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Outgoing is a message to send: where, as chatapi.Outgoing says, and its
// text. The client daemon gives it its client message ID.
type Outgoing struct {
	ChannelID  string `json:"channelId"`
	TopicID    string `json:"topicId,omitempty"`
	TopicTitle string `json:"topicTitle,omitempty"`
	ThreadOf   string `json:"threadOf,omitempty"`
	Text       string `json:"text"`
	// Public, in a bridged channel: see chatapi.Outgoing.
	Public *bool `json:"public,omitempty"`
	// Files are files uploaded (Upload) to attach, by ID.
	Files []string `json:"files,omitempty"`
}

// OutboxItem is a message on its way to the server.
type OutboxItem struct {
	ClientMsgID string    `json:"clientMsgId"`
	Message     Outgoing  `json:"message"`
	State       SendState `json:"state"`
	Queued      time.Time `json:"queued"`
	Attempts    int       `json:"attempts"`
	// Error is why the server refused it, when State is Failed.
	Error string `json:"error,omitempty"`
	// Sent is the message as posted, when State is Sent.
	Sent *chatapi.Message `json:"sent,omitempty"`
}

// SendState names an OutboxItem's state.
type SendState string

const (
	// Pending: waiting to be sent, or being sent.
	Pending SendState = "pending"
	// Failed: the server refused it; Retry or Discard.
	Failed SendState = "failed"
	// Sent: posted; the item leaves the outbox with this update.
	Sent SendState = "sent"
	// Discarded: dropped from the outbox; it leaves with this update.
	Discarded SendState = "discarded"
)

// Draft is what is typed and not sent in a conversation: a channel, or one
// of its topics.
type Draft struct {
	ChannelID string    `json:"channelId"`
	TopicID   string    `json:"topicId,omitempty"`
	Text      string    `json:"text"`
	Saved     time.Time `json:"saved"`
}

// Update is something that changed, as the UIs are told it: an event from
// the server, the connection's state, an outbox item, a draft.
type Update struct {
	ID   int64      `json:"id"`
	Kind UpdateKind `json:"kind"`
	At   time.Time  `json:"at"`

	Event      *chatapi.Event `json:"event,omitempty"`
	Connection *Connection    `json:"connection,omitempty"`
	Outbox     *OutboxItem    `json:"outbox,omitempty"`
	Draft      *Draft         `json:"draft,omitempty"`
	Notify     *Notification  `json:"notify,omitempty"`
}

// UpdateKind names what an Update tells.
type UpdateKind string

const (
	// ServerEvent: Event happened on the server.
	ServerEvent UpdateKind = "server"
	// Resynced: the client daemon read the org again from the server
	// (after being away longer than the server keeps events, or for the
	// first time): read State again.
	Resynced UpdateKind = "resynced"
	// ConnectionChanged: the connection's state changed.
	ConnectionChanged UpdateKind = "connection"
	// OutboxChanged: an outbox item was queued, sent, failed or dropped.
	OutboxChanged UpdateKind = "outbox"
	// DraftChanged: a draft was saved or dropped.
	DraftChanged UpdateKind = "draft"
	// Notify: a message the user should hear of (Notify): one mentioning
	// them, told as it comes, not when caught up with after a while away.
	Notify UpdateKind = "notify"
)

// KeepOlder is a conversation's newest page read again with the older
// messages a UI shows of it kept before it (scrolled up to, read page by
// page), when they reach it: shown is what the UI shows, the oldest first,
// and more whether it had older still. A page that does not reach them
// (more came than a page holds) is the page alone.
func KeepOlder(shown []chatapi.Message, more bool, page chatapi.HistoryPage) chatapi.HistoryPage {
	if len(page.Messages) == 0 {
		return page
	}
	oldest := page.Messages[0].ID
	for i, message := range shown {
		if message.ID == oldest {
			if i == 0 {
				return page
			}
			page.Messages = append(append([]chatapi.Message{}, shown[:i]...), page.Messages...)
			page.More = more
			return page
		}
	}
	return page
}

// UpdateKinds are the kinds of updates the client daemon keeps.
var UpdateKinds = []UpdateKind{ServerEvent, Resynced, ConnectionChanged, OutboxChanged, DraftChanged, Notify}

// ClientEvents are Client's events, an Update of each of UpdateKinds, for
// the generated TypeScript (the stub's -events).
var ClientEvents = protocol.Events{
	string(ServerEvent):       Update{},
	string(Resynced):          Update{},
	string(ConnectionChanged): Update{},
	string(OutboxChanged):     Update{},
	string(DraftChanged):      Update{},
	string(Notify):            Update{},
}

// Taking returns the parts a UI's connection takes the updates with
// (client.OnEvent of each kind): each is given to take, its ID set.
func Taking(take func(ctx context.Context, update Update)) []protocol.Part {
	parts := make([]protocol.Part, 0, len(UpdateKinds))
	for _, kind := range UpdateKinds {
		parts = append(parts, protocol.OnEvent(string(kind), func(ctx context.Context, update Update) {
			cursor, _ := protocol.KeptOf(ctx)
			update.ID = int64(cursor.ID)
			take(ctx, update)
		}))
	}
	return parts
}

// Cursor is where a UI follows on from the state given: its Reload's
// answer.
func Cursor(state State) protocol.Cursor { return protocol.Cursor{ID: uint64(state.LastUpdateID)} }

// The errors the client daemon answers, besides chatapi's (which pass
// through from the server).
var (
	// ErrOffline: the call needs the server, which is away.
	ErrOffline = errors.New("clientapi: the server is not reachable now")
)

func init() {
	protocol.DeclareErrors(map[string]error{
		"chatclient.offline": ErrOffline,
	})
}
