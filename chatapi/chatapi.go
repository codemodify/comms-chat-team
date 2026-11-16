// Package chatapi is the contract between the server daemon and its
// clients (the client daemons, and later agents): Server, which the server
// daemon offers over goframework.io's application protocol, and the types
// it carries. Both sides import it; the stub is generated:
//
//	go generate ./chatapi
//
// A client is admitted by its device token, which names the user and the
// device. A client without one may only SignIn, for a token of its own
// (and begin a provider's or a passkey's sign-in for it), or make its
// account from an invite (RedeemInvite). The server keeps its events (goframework.io's kept events: the
// server's log is its database), each an Event named by its Kind: a client
// taking them (OnEvent, for EventKinds) reads the org with Snapshot, follows
// on from the snapshot's LastEventID, and after a disconnect gets every
// event it missed, in order. When it was away longer than the server keeps
// them, it is told to read the org again (its Reload: a new Snapshot).
package chatapi

import (
	"context"
	"errors"
	"io"
	"time"

	"goframework.io/app-spec/protocol"
)

//go:generate go run goframework.io/app-plugin/stub Server

// Version is the version of the Server API.
const Version = "0.6.0"

// Server is offered by the server daemon to its clients. Every call acts
// as the user the client's token names, but SignIn.
type Server interface {
	// SignIn proves a user with their password (and the code of their
	// authenticator app, when they turned two-step sign-in on), and returns
	// a token for a new device of theirs: the one call a client without a
	// token may make. ErrSignIn for a wrong handle, password or code;
	// ErrCodeNeeded when the password was right and a code is wanted;
	// ErrTooManyTries while they come too fast.
	SignIn(ctx context.Context, signIn SignIn) (SignedIn, error)
	// SetPassword sets the user's password, given the current one when
	// they have one; a user who has none but has passkeys proves it is
	// them with one of them (PasswordChange's Passkey).
	SetPassword(ctx context.Context, change PasswordChange) error
	// RemovePassword removes the user's password, given it: they then sign
	// in with their passkeys (or a linked provider). Refused (ErrInvalid)
	// unless they hold two passkeys at least, so that one lost still
	// leaves a way in.
	RemovePassword(ctx context.Context, password string) error
	// StartTwoStep begins turning two-step sign-in on: the key for the
	// user's authenticator app, which ConfirmTwoStep turns on with a code
	// from it. The user needs a password.
	StartTwoStep(ctx context.Context) (TwoStepKey, error)
	// ConfirmTwoStep turns two-step sign-in on, given a code of the key
	// StartTwoStep gave, and returns recovery codes, each good once in
	// place of a code: shown once.
	ConfirmTwoStep(ctx context.Context, code string) ([]string, error)
	// StopTwoStep turns two-step sign-in off, given the user's password.
	StopTwoStep(ctx context.Context, password string) error
	// SignInMethods tells how the user may sign in: password, two-step,
	// the providers the server offers and those linked, passkeys.
	SignInMethods(ctx context.Context) (SignInMethods, error)

	// BeginSignInWith begins signing in through one of the server's OpenID
	// Connect providers (its settings name them): the address the browser
	// opens, which comes back to the redirect, a loopback address of the
	// client's machine (RFC 8252). A client without a token may call it,
	// to sign in (SignIn's With, then); a signed-in one links the
	// provider's account to the user (LinkSignInWith), and proves it is
	// them first (SignInWithBegin's Reauth). Only an account linked so
	// signs in: none is matched by its email.
	BeginSignInWith(ctx context.Context, begin SignInWithBegin) (SignInWithStart, error)
	// LinkSignInWith links the account the provider's answer names to the
	// user, for later sign-ins; ErrForbidden when it is another user's.
	LinkSignInWith(ctx context.Context, answer SignInWithAnswer) error
	// UnlinkSignInWith forgets the user's account at a provider, by the
	// provider's name.
	UnlinkSignInWith(ctx context.Context, provider string) error

	// BeginPasskey begins a passkey's ceremony (WebAuthn), its options
	// for the browser: a client without a token signs in with one (SignIn's
	// Passkey, then; reauth is not used); a signed-in one registers a new
	// one (FinishPasskey), once reauth proved it is the user (ErrForbidden
	// otherwise). ErrInvalid when the server's settings set up no
	// passkeys.
	BeginPasskey(ctx context.Context, reauth Reauth) (PasskeyStart, error)
	// BeginPasskeyCheck begins a ceremony over the signed-in user's own
	// passkeys, whose answer proves it is them (Reauth's Passkey): for a
	// user who has no password.
	BeginPasskeyCheck(ctx context.Context) (PasskeyStart, error)
	// FinishPasskey registers the passkey the browser made for the
	// ceremony BeginPasskey began.
	FinishPasskey(ctx context.Context, answer PasskeyAnswer) (Passkey, error)
	// RemovePasskey removes one of the user's passkeys, by its ID. Refused
	// (ErrInvalid) when the user has no password and fewer than two
	// passkeys would be left.
	RemovePasskey(ctx context.Context, id string) error

	// Snapshot returns what the user sees of the org now, and the event the
	// snapshot is current at.
	Snapshot(ctx context.Context) (Snapshot, error)

	// CreateGroup makes a group; admins only.
	CreateGroup(ctx context.Context, group NewGroup) (Group, error)
	// UpdateGroup renames a group or changes its description; admins only.
	UpdateGroup(ctx context.Context, update GroupUpdate) (Group, error)

	// CreateChannel makes a channel, in a group or at the top level; its
	// creator is its first member.
	CreateChannel(ctx context.Context, channel NewChannel) (Channel, error)
	// UpdateChannel changes a channel's name, purpose, group (moving it in
	// or out of one), topic mode or archived state.
	UpdateChannel(ctx context.Context, update ChannelUpdate) (Channel, error)
	// JoinChannel adds the user to a public channel.
	JoinChannel(ctx context.Context, channelID string) error
	// LeaveChannel takes the user out of a channel.
	LeaveChannel(ctx context.Context, channelID string) error
	// AddMembers adds users to a channel the caller is a member of.
	AddMembers(ctx context.Context, members Members) error
	// OpenDirect returns the direct conversation of the caller and the
	// users given (one or more), making it the first time. A guest may
	// open one only with people they share a channel with.
	OpenDirect(ctx context.Context, userIDs []string) (Channel, error)

	// Topics returns a channel's topics, the most recently active first.
	Topics(ctx context.Context, query TopicQuery) ([]Topic, error)
	// UpdateTopic renames a topic, or resolves or reopens it.
	UpdateTopic(ctx context.Context, update TopicUpdate) (Topic, error)

	// Send posts a message. Sending again with the same ClientMsgID from
	// the same device returns the message already posted.
	Send(ctx context.Context, message Outgoing) (Message, error)
	// Edit changes a message's text; the author only, within the org's
	// edit limit. The text before is kept in the message's history.
	Edit(ctx context.Context, edit MessageEdit) (Message, error)
	// Delete removes a message's content, leaving a tombstone; the author,
	// within the org's limit, or an admin. MessageDeleted tells it, with
	// the thread it started (Event.Topic) when that has replies left: a UI
	// keeps a stub for the thread, else shows nothing. A topic (or a
	// thread) left with no message but tombstones is removed (TopicDeleted).
	Delete(ctx context.Context, messageID string) error
	// MoveToTopic turns a message and its thread into a new topic of a
	// channel whose topics are required: an existing one, or one made on
	// the spot. The messages keep their IDs, authors, times, edits,
	// reactions and files, the replies follow in order, the read state
	// carries over; the source keeps nothing (MessageMovedOut tells its
	// members, MessageMoved the target's). The message's author, the source
	// channel's creator or an admin may; the mover must be in the target.
	// Not in or out of a bridged channel.
	MoveToTopic(ctx context.Context, move TopicMove) (Topic, error)
	// DeleteChannel deletes a channel and everything in it for good: its
	// messages, threads, topics, reactions, edits, mentions, read state,
	// files (from the server's disk, when no other file shares their
	// bytes), search entries and the events that told them. ChannelDeleted
	// tells those who saw it. Its creator or an admin, with Reauth; never
	// #general, a direct conversation, or a bridged channel (remove its
	// bridge first). Kept: an audit entry (who, which channel's ID, when).
	DeleteChannel(ctx context.Context, del ChannelDelete) error
	// DeleteTopic deletes a topic and its messages for good, as
	// DeleteChannel does a channel's (a thread: its replies; the message it
	// started stays). TopicDeleted tells the channel. Its starter, the
	// channel's creator or an admin; not in a bridged channel.
	DeleteTopic(ctx context.Context, topicID string) error
	// History returns a page of a channel's messages, or a topic's.
	History(ctx context.Context, query HistoryQuery) (HistoryPage, error)
	// React adds an emoji to a message, or takes the caller's away; a
	// member of its channel. Each person reacts with an emoji once.
	React(ctx context.Context, reaction Reaction) (Message, error)
	// Approve sends an agent's message awaiting approval to the platform;
	// any person in its channel but a guest may.
	Approve(ctx context.Context, messageID string) (Message, error)
	// Upload keeps a file for a channel the caller is a member of, to
	// attach to a message (Outgoing.Files); at most the server's limit
	// (50 MiB by default).
	Upload(ctx context.Context, file NewFile, data io.Reader) (File, error)
	// Download reads a file the caller may see: one attached to a message
	// of a channel they see, or one they uploaded.
	Download(ctx context.Context, fileID string) (io.ReadCloser, error)
	// EditHistory returns a message's earlier texts, the oldest first.
	EditHistory(ctx context.Context, messageID string) ([]Revision, error)

	// Search finds the messages the user may read whose text has the
	// words asked, the newest first. The query is words (each matched as a
	// word's start, accents and case ignored) and operators: from:@handle,
	// in:#channel, topic:"title", before:2026-11-03, after:2026-11-01.
	Search(ctx context.Context, query SearchQuery) (SearchResults, error)

	// MarkRead moves the user's read pointer in a channel, or a topic,
	// forward to a message's sequence number. It never moves back.
	MarkRead(ctx context.Context, mark ReadMark) error
	// Receipts returns how far the channel's other members read it, and
	// its topics: none while the org, the channel or the caller has
	// receipts off, or for a member who has. ReceiptMoved events tell
	// what changes.
	Receipts(ctx context.Context, channelID string) ([]Receipt, error)
	// SendReceipts switches the caller's read receipts on or off.
	SendReceipts(ctx context.Context, send bool) error

	// SignInOptions tells how this server lets people sign in, for a
	// sign-in screen: the providers it offers, and whether passkeys are
	// set up. A client without a token may call it.
	SignInOptions(ctx context.Context) (SignInOptions, error)
	// UpdateProfile changes the caller's own profile: their name.
	UpdateProfile(ctx context.Context, update ProfileUpdate) (User, error)
	// Devices lists the caller's devices (each signed in, holding a token
	// of its own), the one calling marked Current.
	Devices(ctx context.Context) ([]Device, error)
	// RevokeDevice signs one of the caller's devices out: its token is
	// refused from then on, and its connections end. The caller's own
	// device signs out so too.
	RevokeDevice(ctx context.Context, id string) error

	// Typing says the caller is typing in a channel, or one of its topics:
	// the channel's members connected are told (the TypingEvent event, not
	// kept), for a few seconds (TypingFor); a client says it again while
	// the typing goes on.
	Typing(ctx context.Context, typing Typing) error
	// SetAway says whether the caller's device is away (nobody looking at
	// it): the user is away when every device of theirs connected is
	// (PresenceState).
	SetAway(ctx context.Context, away bool) error
	// SetNotify sets how the caller hears of a channel's messages
	// (NotifyLevel); the PrefsChanged event tells their devices.
	SetNotify(ctx context.Context, notify ChannelNotify) error
	// SetDoNotDisturb switches do-not-disturb on (until a time, or until
	// switched off) or off: no notifications meanwhile, and the user's
	// presence says so.
	SetDoNotDisturb(ctx context.Context, dnd DoNotDisturb) error

	// Reauthenticate proves again that it is the signed-in user, for the
	// sensitive admin calls (admin.go says which): their password, or for
	// a user who has none a passkey's answer to a ceremony
	// BeginPasskeyCheck began. It returns a grant good for ReauthFor, on
	// this device only, which those calls take as their Reauth. A user with
	// neither a password nor a passkey has nothing to prove it with, and
	// may not make those changes (ErrForbidden: set a password first).
	Reauthenticate(ctx context.Context, reauth Reauth) (ReauthGrant, error)

	// People lists everyone in the org, with what an admin sees of them;
	// admins only.
	People(ctx context.Context) ([]Person, error)
	// UpdateUser changes someone's name, role, or whether they are
	// deactivated; admins only. Making or unmaking an owner, and changing
	// an owner, is the owners'; the last owner stays one. A role to or
	// from admin or owner, and deactivating an admin or an owner, needs the
	// actor's Reauth. Deactivating signs every device of theirs out.
	UpdateUser(ctx context.Context, update UserUpdate) (User, error)
	// AddBot adds a bot (an agent) and returns its first device's token,
	// shown once; admins only, with Reauth.
	AddBot(ctx context.Context, bot NewBot) (BotAdded, error)
	// IssueToken returns a token for another device of a bot, shown once;
	// admins only, with Reauth. People come in by invites (CreateInvite)
	// and sign in themselves; their tokens are not issued from a client.
	IssueToken(ctx context.Context, issue TokenIssue) (string, error)
	// SetUserPassword sets someone's password, for them to sign in with
	// (and change); admins only (an admin's or an owner's: owners only),
	// with Reauth. Not for bots or contacts.
	SetUserPassword(ctx context.Context, set UserPassword) error
	// UserDevices lists someone's devices; admins only.
	UserDevices(ctx context.Context, userID string) ([]Device, error)
	// RevokeUserDevice signs one of someone's devices out; admins only (an
	// owner's: owners only).
	RevokeUserDevice(ctx context.Context, device UserDevice) error

	// CreateInvite makes an invite: a code, shown once, with which a
	// person makes their account (RedeemInvite) with the role given;
	// admins only, an admin's invite with Reauth. It expires (InviteFor by
	// default, InviteMaxFor at most) and is good for Uses accounts (1 by
	// default).
	CreateInvite(ctx context.Context, invite NewInvite) (InviteCreated, error)
	// Invites lists the invites, the newest first; admins only.
	Invites(ctx context.Context) ([]Invite, error)
	// RevokeInvite ends an invite before it expires; admins only.
	RevokeInvite(ctx context.Context, id string) error
	// RedeemInvite makes a person's account from an invite's code: their
	// handle (the invite's, when it named one), name and password, and
	// signs them in on a new device: a call a client without a token may
	// make, slowed down as SignIn is. ErrSignIn for a code that is wrong,
	// spent, revoked or expired.
	RedeemInvite(ctx context.Context, redeem Redeem) (SignedIn, error)

	// DeleteGroup deletes a group, its channels moving to the top level;
	// admins only.
	DeleteGroup(ctx context.Context, id string) error
	// RemoveMembers takes people out of a channel; admins, or the
	// channel's creator. Not in a direct conversation.
	RemoveMembers(ctx context.Context, members Members) error
	// ChannelFiles lists the files of a channel's messages the caller
	// sees, the newest first, a page at a time.
	ChannelFiles(ctx context.Context, query FilesQuery) (FilesPage, error)
	// Directory lists the channels to browse and join: the public ones
	// and those the caller is in (admins, with All, every channel), each
	// with how many are in it and when it was last active.
	Directory(ctx context.Context, query DirectoryQuery) ([]DirectoryEntry, error)

	// UpdateOrg changes the org's name, its edit and delete limits, or its
	// read receipts; admins only. OrgUpdated tells everyone.
	UpdateOrg(ctx context.Context, update OrgUpdate) (Org, error)
	// ServerInfo tells admins how the server is set up: what its settings
	// file holds that a client may know (read-only).
	ServerInfo(ctx context.Context) (ServerInfo, error)

	// Connectors lists the bridges' connectors the server found, each
	// with the form it describes itself with; admins only. A client picks
	// among these: it never names a program.
	Connectors(ctx context.Context) ([]Connector, error)
	// Bridges lists the bridges, with their status; admins only. A
	// bridge's credentials never come back: only the keys set.
	Bridges(ctx context.Context) ([]Bridge, error)
	// AddBridge bridges a channel to an account on a platform; admins
	// only, with Reauth when it carries credentials (or CredentialsRef).
	// The channel's messages are in topics from then on.
	AddBridge(ctx context.Context, bridge NewBridge) (Bridge, error)
	// UpdateBridge changes a bridge's settings, credentials (replaced
	// whole, with Reauth), public default or channel; admins only. Its
	// connector is fixed. The connector's session starts again with them.
	UpdateBridge(ctx context.Context, update BridgeUpdate) (Bridge, error)
	// RemoveBridge removes a bridge: the channel stays with its history,
	// the messages waiting to go to the platform are dropped; admins only.
	RemoveBridge(ctx context.Context, id string) error
	// PauseBridge pauses a bridge (nothing read, nothing sent; the queue
	// kept) or resumes it; admins only.
	PauseBridge(ctx context.Context, pause BridgePause) (Bridge, error)
	// RetryBridge puts the sends that failed back in the queue and starts
	// the connector's session again at once; admins only.
	RetryBridge(ctx context.Context, id string) (Bridge, error)
	// TestBridge opens a session of a connector with the settings and
	// credentials given (or a bridge's own, by ID), asks what the platform
	// is and reads once, keeping nothing; admins only.
	TestBridge(ctx context.Context, test BridgeTest) (BridgeTested, error)
	// BeginBridgeAuthorize begins authorizing an account through the
	// platform's OAuth (a connector whose form says OAuth): the server
	// registers its app at the platform for the client's loopback
	// redirect, and returns the address the browser opens. Admins only,
	// with Reauth.
	BeginBridgeAuthorize(ctx context.Context, begin BridgeAuthorizeBegin) (SignInWithStart, error)
	// FinishBridgeAuthorize takes the browser's return: the server gets
	// the account's tokens from the platform and keeps them, for a while,
	// under a reference that AddBridge and UpdateBridge take as their
	// CredentialsRef. The tokens never reach the client.
	FinishBridgeAuthorize(ctx context.Context, answer SignInWithAnswer) (BridgeAuthorized, error)

	// Import uploads another chat's export (its zip, .tar.gz or .jsonl,
	// streamed like Upload) and returns a preview of what importing it
	// would bring; the owners only, with Reauth. The server reads only
	// what is uploaded, never a path on its disk.
	Import(ctx context.Context, start ImportStart, data io.Reader) (ImportPreview, error)
	// RunImport imports an export uploaded, by its preview's ID, and
	// returns what it did; the owners only, with Reauth. Running it again
	// imports nothing twice.
	RunImport(ctx context.Context, run ImportRun) (Imported, error)
}

// SignInOptions are how a server lets people sign in, besides a handle
// and a password (which every server takes).
type SignInOptions struct {
	// Providers are the OpenID Connect providers it offers, by name.
	Providers []string `json:"providers,omitempty"`
	// Passkeys: its settings set passkeys up.
	Passkeys bool `json:"passkeys,omitempty"`
}

// ProfileUpdate changes the caller's profile; nil fields stay as they are.
type ProfileUpdate struct {
	Name *string `json:"name,omitempty"`
}

// Device is one of a user's devices: a place they signed in from, holding
// a token of its own.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
	// Current marks the device asking.
	Current bool `json:"current,omitempty"`
}

// Typing is someone typing in a channel, or in one of its topics: what
// Server.Typing says (UserID set by the server) and TypingEvent tells.
type Typing struct {
	ChannelID string `json:"channelId"`
	TopicID   string `json:"topicId,omitempty"`
	UserID    string `json:"userId,omitempty"`
}

// TypingEvent is the event, not kept, that tells a channel's members
// connected someone is typing (a Typing); TypingFor is how long it holds
// unless said again.
const TypingEvent = "typing"

// TypingFor is how long a Typing holds: a client says it again every
// half of it while the typing goes on.
const TypingFor = 6 * time.Second

// PresenceState is how a user is there.
type PresenceState string

const (
	// PresenceOnline: a device of theirs is connected and someone is at it.
	PresenceOnline PresenceState = "online"
	// PresenceAway: every device of theirs connected is away.
	PresenceAway PresenceState = "away"
	// PresenceBusy: connected, with do-not-disturb on.
	PresenceBusy PresenceState = "busy"
	// PresenceOffline: no device of theirs is connected (the users a presence list
	// leaves out).
	PresenceOffline PresenceState = "offline"
)

// Presence is how a user is there, since when.
type Presence struct {
	UserID string        `json:"userId"`
	State  PresenceState `json:"state"`
	Since  time.Time     `json:"since"`
}

// PresenceStateName is the state (goframework.io's protocol states, not an
// event) the server keeps for every client: the users connected, each a
// Presence ([]Presence; one not in it is offline).
const PresenceStateName = "presence"

// NotifyLevel is how a user hears of a channel's messages.
type NotifyLevel string

const (
	// NotifyDefault: as the server does by default: a direct
	// conversation's messages, and the others' mentioning the user.
	NotifyDefault NotifyLevel = ""
	// NotifyAll: every message.
	NotifyAll NotifyLevel = "all"
	// NotifyMentions: only messages mentioning the user (a direct
	// conversation's too).
	NotifyMentions NotifyLevel = "mentions"
	// NotifyNone: none (muted): the channel's unread messages are counted,
	// but not called for.
	NotifyNone NotifyLevel = "none"
)

// ChannelNotify sets how the caller hears of a channel's messages.
type ChannelNotify struct {
	ChannelID string      `json:"channelId"`
	Level     NotifyLevel `json:"level"`
}

// DoNotDisturb switches do-not-disturb on or off: Until, when set, ends it
// at that time; zero, it lasts until switched off.
type DoNotDisturb struct {
	On    bool      `json:"on"`
	Until time.Time `json:"until,omitzero"`
}

// Prefs are a user's own preferences, which every device of theirs
// follows: how they hear of each channel, do-not-disturb.
type Prefs struct {
	// Notify are the channels' levels other than the default, by channel
	// ID.
	Notify       map[string]NotifyLevel `json:"notify,omitempty"`
	DoNotDisturb DoNotDisturb           `json:"doNotDisturb,omitzero"`
}

// Quiet reports whether do-not-disturb holds at the time given.
func (thisRef Prefs) Quiet(at time.Time) bool {
	return thisRef.DoNotDisturb.On && (thisRef.DoNotDisturb.Until.IsZero() || at.Before(thisRef.DoNotDisturb.Until))
}

// Level is how the user hears of a channel.
func (thisRef Prefs) Level(channelID string) NotifyLevel { return thisRef.Notify[channelID] }

// Role is what a user may do in the org.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	RoleGuest  Role = "guest"
	RoleBot    Role = "bot"
	// RoleContact: a person on a bridged platform, who wrote to a bridged
	// channel; never signs in.
	RoleContact Role = "contact"
)

// Admin reports whether the role administers the org.
func (thisRef Role) Admin() bool { return thisRef == RoleOwner || thisRef == RoleAdmin }

// TopicMode is how a channel's messages relate to its topics.
type TopicMode string

const (
	// TopicsOptional: messages are posted to the channel, and any of them
	// can start a thread (Slack-like).
	TopicsOptional TopicMode = "optional"
	// TopicsRequired: every message is in a named topic (Zulip-like).
	TopicsRequired TopicMode = "required"
)

// Org is the organisation one server holds.
type Org struct {
	Name string `json:"name"`
	// EditLimit and DeleteLimit bound how long after posting a message its
	// author may edit or delete it; 0 means no limit.
	EditLimit   time.Duration `json:"editLimit"`
	DeleteLimit time.Duration `json:"deleteLimit"`
	// NoReceipts switches read receipts off in every channel.
	NoReceipts bool `json:"noReceipts,omitempty"`
}

// User is a person, or a bot or agent, in the org.
type User struct {
	ID          string `json:"id"`
	Handle      string `json:"handle"`
	Name        string `json:"name"`
	Role        Role   `json:"role"`
	Deactivated bool   `json:"deactivated,omitempty"`
	// NoReceipts: the user sends no read receipts (and is shown none).
	NoReceipts bool `json:"noReceipts,omitempty"`
}

// SignIn is a sign-in: a user's handle and password, the code their
// authenticator app shows (or a recovery code) when they turned two-step
// sign-in on, and the name of the device the token is for.
//
// With a provider's answer (With) or a passkey's (Passkey), the handle and
// password are not used: the provider's account, or the passkey, names
// the user. A passkey is two steps on its own (something the user has,
// verified with a PIN or a fingerprint): no code is asked after it. After
// a provider the code is still wanted when two-step sign-in is on; after
// ErrCodeNeeded, the same sign-in again with With's State alone (the
// provider's answer is good once) and the code finishes it, within five
// minutes.
type SignIn struct {
	Handle   string            `json:"handle,omitempty"`
	Password string            `json:"password,omitempty"`
	Code     string            `json:"code,omitempty"`
	Device   string            `json:"device"`
	With     *SignInWithAnswer `json:"with,omitempty"`
	Passkey  *PasskeyAnswer    `json:"passkey,omitempty"`
}

// SignInWithBegin begins a sign-in through a provider: its name, as the
// server's settings call it, and the redirect the browser comes back to,
// http://127.0.0.1:PORT/PATH.
type SignInWithBegin struct {
	Provider    string `json:"provider"`
	RedirectURL string `json:"redirectUrl"`
	// Reauth proves it is the user, linking an account while signed in.
	Reauth *Reauth `json:"reauth,omitempty"`
}

// Reauth proves again that it is the signed-in user, before a change to
// how they sign in: their password, or, for a user who has none, the
// answer of one of their passkeys to a ceremony BeginPasskeyCheck began.
// A user who has neither (made by an admin, signed in by the admin's
// token) has nothing to prove it with, and needs none.
type Reauth struct {
	Password string         `json:"password,omitempty"`
	Passkey  *PasskeyAnswer `json:"passkey,omitempty"`
}

// SignInWithStart is where the browser goes (URL), and the state its
// return carries, which the redirect's listener waits for.
type SignInWithStart struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

// SignInWithAnswer is the browser's return to the redirect: the flow's
// state and the query the provider sent.
type SignInWithAnswer struct {
	State string              `json:"state"`
	Query map[string][]string `json:"query,omitempty"`
}

// PasskeyStart is a passkey ceremony begun: its ID, and its options as
// WebAuthn's JSON, for the browser's
// PublicKeyCredential.parseCreationOptionsFromJSON (a registration) or
// parseRequestOptionsFromJSON (a sign-in).
type PasskeyStart struct {
	Ceremony string `json:"ceremony"`
	Options  string `json:"options"`
}

// PasskeyAnswer is the browser's answer to a ceremony: the credential's
// toJSON(), as text; Name names a new passkey for the user's list.
type PasskeyAnswer struct {
	Ceremony string `json:"ceremony"`
	Response string `json:"response"`
	Name     string `json:"name,omitempty"`
}

// Passkey is one of the user's passkeys.
type Passkey struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Added    time.Time `json:"added"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

// LinkedAccount is the user's account at a provider, which signs them in.
type LinkedAccount struct {
	Provider string    `json:"provider"`
	Added    time.Time `json:"added"`
}

// SignInMethods are how a user may sign in.
type SignInMethods struct {
	Password bool `json:"password,omitempty"`
	TwoStep  bool `json:"twoStep,omitempty"`
	// Providers are those the server offers; Linked the user's accounts
	// at them.
	Providers []string        `json:"providers,omitempty"`
	Linked    []LinkedAccount `json:"linked,omitempty"`
	// PasskeysOn: the server's settings set passkeys up.
	PasskeysOn bool      `json:"passkeysOn,omitempty"`
	Passkeys   []Passkey `json:"passkeys,omitempty"`
}

// SignedIn is a sign-in's answer: the new device's token, and the user.
type SignedIn struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

// PasswordChange sets a password: Current is needed when there is one;
// with none, Passkey, a passkey's answer to a ceremony BeginPasskeyCheck
// began, is needed when the user has passkeys.
type PasswordChange struct {
	Current string         `json:"current,omitempty"`
	New     string         `json:"new"`
	Passkey *PasskeyAnswer `json:"passkey,omitempty"`
}

// TwoStepKey is the key of an authenticator app: URI for its QR code
// (otpauth://), Secret to type in instead.
type TwoStepKey struct {
	URI    string `json:"uri"`
	Secret string `json:"secret"`
	// QR is the URI as a QR code, a PNG data: URI: the client daemon fills
	// it for the web UI (a page has no QR encoder); the server leaves it
	// empty.
	QR string `json:"qr,omitempty"`
}

// Group holds channels. Channels need none.
type Group struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Created     time.Time `json:"created"`
}

// Channel is a conversation of members, in a group or at the top level.
type Channel struct {
	ID      string `json:"id"`
	GroupID string `json:"groupId,omitempty"`
	Name    string `json:"name"`
	Purpose string `json:"purpose,omitempty"`
	Private bool   `json:"private,omitempty"`
	// Direct marks a direct conversation: private, of a fixed set of
	// people (Members), named by them; UIs show the other people's names.
	Direct bool `json:"direct,omitempty"`
	// Bridge names the connector the channel is bridged through ("" for
	// none); BridgePublic says its messages go to the platform unless sent
	// as internal notes (else they stay internal unless sent as public).
	Bridge       string    `json:"bridge,omitempty"`
	BridgePublic bool      `json:"bridgePublic,omitempty"`
	Topics       TopicMode `json:"topics"`
	Archived     bool      `json:"archived,omitempty"`
	// NoReceipts switches read receipts off in the channel.
	NoReceipts bool      `json:"noReceipts,omitempty"`
	CreatedBy  string    `json:"createdBy"`
	Created    time.Time `json:"created"`
	// LastSeq is the sequence number of the channel's newest message.
	LastSeq int64 `json:"lastSeq"`
	// Members are the members' user IDs; set in snapshots and channel
	// events.
	Members []string `json:"members,omitempty"`
}

// Topic is a named thread of a channel. In a channel whose topics are
// optional, a topic started from a message has that message as its Root.
type Topic struct {
	ID        string `json:"id"`
	ChannelID string `json:"channelId"`
	Title     string `json:"title"`
	// RootID is the message the topic was started from, in a channel whose
	// topics are optional; empty for a named topic.
	RootID    string    `json:"rootId,omitempty"`
	Resolved  bool      `json:"resolved,omitempty"`
	CreatedBy string    `json:"createdBy"`
	Created   time.Time `json:"created"`
	// LastSeq is the channel sequence number of the topic's newest
	// message; Replies how many messages it holds.
	LastSeq    int64     `json:"lastSeq"`
	Replies    int       `json:"replies"`
	LastActive time.Time `json:"lastActive"`
}

// Message is one message of a channel.
type Message struct {
	ID        string `json:"id"`
	ChannelID string `json:"channelId"`
	// TopicID is the topic the message is in; empty for a message posted
	// to a channel whose topics are optional, outside any thread.
	TopicID string `json:"topicId,omitempty"`
	// Seq orders a channel's messages: 1, 2, 3, ... in the order the
	// server took them.
	Seq      int64  `json:"seq"`
	AuthorID string `json:"authorId"`
	// Text is markdown (CommonMark and GitHub's extensions), as written.
	Text    string     `json:"text"`
	Created time.Time  `json:"created"`
	Edited  *time.Time `json:"edited,omitempty"`
	// Deleted marks a tombstone: the text is gone.
	Deleted bool `json:"deleted,omitempty"`
	// ClientMsgID is the ID the sending device gave the message.
	ClientMsgID string `json:"clientMsgId,omitempty"`
	// Mentions are the users the message mentions (@handle, or every
	// member for @channel, @here and @all), the author never.
	Mentions []string `json:"mentions,omitempty"`
	// Reactions are the emoji people reacted with, the first used first.
	Reactions []Reactions `json:"reactions,omitempty"`
	// Public: in a bridged channel, a message that is on the platform
	// (came from it, or went to it); ExternalURL its address there.
	Public      bool   `json:"public,omitempty"`
	ExternalURL string `json:"externalUrl,omitempty"`
	// AwaitingApproval: an agent's message meant for the platform, kept
	// internal until a person approves it (Server.Approve).
	AwaitingApproval bool `json:"awaitingApproval,omitempty"`
	// Files are the files attached, in order.
	Files []File `json:"files,omitempty"`
	// HTML is the text, Markdown, as HTML safe to show (raw HTML as text, no
	// unsafe links): the client daemon fills it for the UIs; the server
	// leaves it empty.
	HTML string `json:"html,omitempty"`
}

// Reactions is an emoji on a message and who reacted with it, the first
// first.
type Reactions struct {
	Emoji string   `json:"emoji"`
	Users []string `json:"users"`
}

// Reaction is an emoji to add to a message, or with Remove to take away.
type Reaction struct {
	MessageID string `json:"messageId"`
	Emoji     string `json:"emoji"`
	Remove    bool   `json:"remove,omitempty"`
}

// Mention is a message that mentions the user, not read yet.
type Mention struct {
	ChannelID string `json:"channelId"`
	TopicID   string `json:"topicId,omitempty"`
	Seq       int64  `json:"seq"`
	MessageID string `json:"messageId"`
}

// NewFile is a file to upload: where to, its name and its type.
type NewFile struct {
	ChannelID   string `json:"channelId"`
	Name        string `json:"name"`
	ContentType string `json:"contentType,omitempty"`
}

// File is a file kept: its name, type and size, and its content's SHA-256.
type File struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int64     `json:"size"`
	SHA256      string    `json:"sha256"`
	UploaderID  string    `json:"uploaderId"`
	Created     time.Time `json:"created"`
}

// Revision is a message's text before an edit.
type Revision struct {
	Text     string    `json:"text"`
	Replaced time.Time `json:"replaced"`
}

// ReadState is a user's read pointer in a channel, or in one of its
// topics: every message up to LastReadSeq is read.
type ReadState struct {
	ChannelID   string `json:"channelId"`
	TopicID     string `json:"topicId,omitempty"`
	LastReadSeq int64  `json:"lastReadSeq"`
}

// Snapshot is what a user sees of the org at one event.
type Snapshot struct {
	Org    Org     `json:"org"`
	Me     User    `json:"me"`
	Users  []User  `json:"users"`
	Groups []Group `json:"groups"`
	// Channels are the public channels and the private ones the user is a
	// member of, each with its members.
	Channels []Channel   `json:"channels"`
	Reads    []ReadState `json:"reads"`
	// Mentions are the user's mentions after their read pointers.
	Mentions []Mention `json:"mentions"`
	// Prefs are the user's preferences.
	Prefs Prefs `json:"prefs,omitzero"`
	// LastEventID is the event the snapshot is current at: follow the
	// events on from it (a Reload's cursor).
	LastEventID int64 `json:"lastEventId"`
}

// NewGroup is a group to make.
type NewGroup struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// GroupUpdate changes a group; nil fields stay as they are.
type GroupUpdate struct {
	ID          string  `json:"id"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// NewChannel is a channel to make.
type NewChannel struct {
	GroupID string    `json:"groupId,omitempty"`
	Name    string    `json:"name"`
	Purpose string    `json:"purpose,omitempty"`
	Private bool      `json:"private,omitempty"`
	Topics  TopicMode `json:"topics,omitempty"`
}

// ChannelUpdate changes a channel; nil fields stay as they are. GroupID
// set to "" moves the channel to the top level.
type ChannelUpdate struct {
	ID       string     `json:"id"`
	Name     *string    `json:"name,omitempty"`
	Purpose  *string    `json:"purpose,omitempty"`
	GroupID  *string    `json:"groupId,omitempty"`
	Topics   *TopicMode `json:"topics,omitempty"`
	Archived *bool      `json:"archived,omitempty"`
	// NoReceipts switches read receipts off or on; admins only.
	NoReceipts *bool `json:"noReceipts,omitempty"`
}

// Members are users to add to a channel.
type Members struct {
	ChannelID string   `json:"channelId"`
	UserIDs   []string `json:"userIds"`
}

// TopicQuery asks for a channel's topics.
type TopicQuery struct {
	ChannelID string `json:"channelId"`
	// Limit bounds how many come back: 100 by default, 1000 at most.
	Limit int `json:"limit,omitempty"`
}

// TopicUpdate changes a topic; nil fields stay as they are.
type TopicUpdate struct {
	ID       string  `json:"id"`
	Title    *string `json:"title,omitempty"`
	Resolved *bool   `json:"resolved,omitempty"`
}

// Outgoing is a message to post. Where it goes:
//   - TopicID: into that topic;
//   - TopicTitle: into the channel's topic of that title, made when there
//     is none;
//   - ThreadOf: into the thread started from that message, made when there
//     is none (in a channel whose topics are optional);
//   - none of them: into the channel, outside any topic, which a channel
//     whose topics are required refuses.
type Outgoing struct {
	ChannelID   string `json:"channelId"`
	TopicID     string `json:"topicId,omitempty"`
	TopicTitle  string `json:"topicTitle,omitempty"`
	ThreadOf    string `json:"threadOf,omitempty"`
	Text        string `json:"text"`
	ClientMsgID string `json:"clientMsgId"`
	// Public, in a bridged channel: true sends the message to the
	// platform, false keeps it an internal note, nil does as the channel
	// does by default (Channel.BridgePublic).
	Public *bool `json:"public,omitempty"`
	// Files are files uploaded (Upload) to attach, by ID.
	Files []string `json:"files,omitempty"`
}

// MessageEdit is a message's new text.
type MessageEdit struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// HistoryQuery asks for a page of messages: of a channel (TopicID empty:
// all its messages, topics included), or of one topic. BeforeSeq pages
// back from a sequence number (0: from the newest), AfterSeq forward
// from one; not both.
type HistoryQuery struct {
	ChannelID string `json:"channelId"`
	TopicID   string `json:"topicId,omitempty"`
	BeforeSeq int64  `json:"beforeSeq,omitempty"`
	AfterSeq  int64  `json:"afterSeq,omitempty"`
	// Limit bounds how many come back: 50 by default, 500 at most.
	Limit int `json:"limit,omitempty"`
}

// HistoryPage is a page of messages, the oldest first.
type HistoryPage struct {
	Messages []Message `json:"messages"`
	// More says there are messages beyond the page, in the direction
	// asked.
	More bool `json:"more"`
}

// SearchQuery is a search: its text, as Server.Search reads it.
type SearchQuery struct {
	Query string `json:"query"`
	// Limit bounds how many come back: 50 by default, 200 at most.
	Limit int `json:"limit,omitempty"`
}

// SearchResults are the messages found, the newest first.
type SearchResults struct {
	Hits []SearchHit `json:"hits"`
	// More says there are more than the limit.
	More bool `json:"more"`
}

// SearchHit is a message found, with its words found marked in Snippet
// between "\x02" and "\x03" (a UI draws them highlighted).
type SearchHit struct {
	Message Message `json:"message"`
	Snippet string  `json:"snippet"`
}

// Receipt is how far a member read in a channel, or in one of its topics:
// what read receipts are made of.
type Receipt struct {
	UserID    string `json:"userId"`
	ChannelID string `json:"channelId"`
	TopicID   string `json:"topicId,omitempty"`
	Seq       int64  `json:"seq"`
}

// Seen reports whether a receipt covers a message: read in its channel,
// or in its topic, as far as it.
func (thisRef Receipt) Seen(message Message) bool {
	return thisRef.ChannelID == message.ChannelID && thisRef.Seq >= message.Seq &&
		(thisRef.TopicID == "" || thisRef.TopicID == message.TopicID)
}

// ReadMark moves a read pointer.
type ReadMark struct {
	ChannelID string `json:"channelId"`
	TopicID   string `json:"topicId,omitempty"`
	Seq       int64  `json:"seq"`
}

// Event is something that happened, as one user is told it. Kind says
// which; the field of that kind is set.
type Event struct {
	ID   int64     `json:"id"`
	Kind EventKind `json:"kind"`
	At   time.Time `json:"at"`

	User    *User      `json:"user,omitempty"`
	Group   *Group     `json:"group,omitempty"`
	Channel *Channel   `json:"channel,omitempty"`
	Topic   *Topic     `json:"topic,omitempty"`
	Message *Message   `json:"message,omitempty"`
	Read    *ReadState `json:"read,omitempty"`
	Receipt *Receipt   `json:"receipt,omitempty"`
	// Member is the user who joined or left, with Channel set.
	Member string `json:"member,omitempty"`
	// Prefs are the user's preferences, as changed (PrefsChanged).
	Prefs *Prefs `json:"prefs,omitempty"`
	// Org is the org, as changed (OrgUpdated).
	Org *Org `json:"org,omitempty"`
	// Bridge is a bridge, as changed or removed (BridgeChanged,
	// BridgeRemoved), told to admins only.
	Bridge *Bridge `json:"bridge,omitempty"`
	// Move is where a message went from and to (MessageMoved,
	// MessageMovedOut).
	Move *MessageMove `json:"move,omitempty"`
}

// ChannelDelete deletes a channel: its ID, and a Reauthenticate grant's
// token.
type ChannelDelete struct {
	ID     string `json:"id"`
	Reauth string `json:"reauth,omitempty"`
}

// TopicMove turns a message (outside any topic) and its thread into a new
// topic: the message (in ChannelID), the target (TargetID, an existing
// channel whose topics are required, or NewChannel, made with its topics
// required), the topic's title (the message's first words when empty).
type TopicMove struct {
	ChannelID  string      `json:"channelId"`
	MessageID  string      `json:"messageId"`
	TargetID   string      `json:"targetId,omitempty"`
	NewChannel *NewChannel `json:"newChannel,omitempty"`
	Title      string      `json:"title,omitempty"`
}

// MessageMove is where a moved message was, and is.
type MessageMove struct {
	FromChannelID string `json:"fromChannelId"`
	FromTopicID   string `json:"fromTopicId,omitempty"`
	FromSeq       int64  `json:"fromSeq"`
	ToChannelID   string `json:"toChannelId"`
	ToTopicID     string `json:"toTopicId"`
	ToSeq         int64  `json:"toSeq"`
}

// EventKind names what an Event tells.
type EventKind string

const (
	UserAdded      EventKind = "user.added"
	UserUpdated    EventKind = "user.updated"
	GroupCreated   EventKind = "group.created"
	GroupUpdated   EventKind = "group.updated"
	ChannelCreated EventKind = "channel.created"
	ChannelUpdated EventKind = "channel.updated"
	MemberJoined   EventKind = "channel.joined"
	MemberLeft     EventKind = "channel.left"
	TopicCreated   EventKind = "topic.created"
	TopicUpdated   EventKind = "topic.updated"
	MessagePosted  EventKind = "message.posted"
	MessageEdited  EventKind = "message.edited"
	MessageDeleted EventKind = "message.deleted"
	MessageReacted EventKind = "message.reacted"
	ReadMoved      EventKind = "read.moved"
	// ReceiptMoved: another member read further (Receipt).
	ReceiptMoved EventKind = "receipt.moved"
	// PrefsChanged: the user's preferences changed (Prefs), told to them
	// only.
	PrefsChanged EventKind = "prefs.changed"
	// GroupDeleted: a group was deleted (Group); its channels moved to the
	// top level, each told as a ChannelUpdated.
	GroupDeleted EventKind = "group.deleted"
	// OrgUpdated: the org's name, limits or receipts changed (Org).
	OrgUpdated EventKind = "org.updated"
	// BridgeChanged: a bridge was added or changed, or its status did
	// (Bridge); BridgeRemoved: it was removed. Told to admins only.
	BridgeChanged EventKind = "bridge.changed"
	BridgeRemoved EventKind = "bridge.removed"
	// MessageMoved: a message moved into a channel (Message, as it is now;
	// Move), told to the target's members; MessageMovedOut: one moved out
	// (Message, only its ID, channel, topic and seq where it was; Move),
	// told to the source's, who drop it.
	MessageMoved    EventKind = "message.moved"
	MessageMovedOut EventKind = "message.moved-out"
	// TopicDeleted: a topic (or a thread) was removed (Topic): emptied by
	// deletes, or moved.
	TopicDeleted EventKind = "topic.deleted"
	// ChannelDeleted: a channel was deleted with all it held (Channel: its
	// ID only); drop it and everything of it.
	ChannelDeleted EventKind = "channel.deleted"
)

// EventKinds are the kinds of events the server keeps: a client taking
// them all takes each (OnEvent).
var EventKinds = []EventKind{UserAdded, UserUpdated, GroupCreated, GroupUpdated, ChannelCreated, ChannelUpdated,
	MemberJoined, MemberLeft, TopicCreated, TopicUpdated, MessagePosted, MessageEdited, MessageDeleted, MessageReacted,
	ReadMoved, ReceiptMoved, PrefsChanged, GroupDeleted, OrgUpdated, BridgeChanged, BridgeRemoved,
	MessageMoved, MessageMovedOut, TopicDeleted, ChannelDeleted}

// The errors the server answers, matched with errors.Is on either side.
var (
	ErrNotFound      = errors.New("chatapi: not found")
	ErrForbidden     = errors.New("chatapi: not allowed")
	ErrInvalid       = errors.New("chatapi: invalid request")
	ErrTopicRequired = errors.New("chatapi: this channel's messages need a topic")
	ErrTooLate       = errors.New("chatapi: the time to change this message is over")
	ErrArchived      = errors.New("chatapi: the channel is archived")
	ErrTooLarge      = errors.New("chatapi: the file is larger than the server takes")
	ErrSignIn        = errors.New("chatapi: wrong handle, password or code")
	ErrCodeNeeded    = errors.New("chatapi: the code of the user's authenticator app is needed")
	ErrTooManyTries  = errors.New("chatapi: too many tries: wait a minute")
	// ErrReauth: a sensitive admin call wants a Reauthenticate grant good
	// now (its Reauth): ask the password again.
	ErrReauth = errors.New("chatapi: prove it is you again: re-authenticate")
)

func init() {
	protocol.DeclareErrors(map[string]error{
		"chat.not-found":      ErrNotFound,
		"chat.forbidden":      ErrForbidden,
		"chat.invalid":        ErrInvalid,
		"chat.topic-required": ErrTopicRequired,
		"chat.too-late":       ErrTooLate,
		"chat.archived":       ErrArchived,
		"chat.too-large":      ErrTooLarge,
		"chat.sign-in":        ErrSignIn,
		"chat.code-needed":    ErrCodeNeeded,
		"chat.too-many-tries": ErrTooManyTries,
		"chat.reauth":         ErrReauth,
	})
}
