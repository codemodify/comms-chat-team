package chatapi

import "time"

// The admins' calls' types: re-authentication, people, invites, the org,
// bridges and imports (Server's calls from Reauthenticate on).
//
// The sensitive calls take a Reauth, a grant Reauthenticate returned:
// AddBot, IssueToken, SetUserPassword; UpdateUser making or unmaking an
// admin or an owner, or deactivating one; CreateInvite for an admin;
// AddBridge and UpdateBridge carrying credentials, UpdateBridge changing
// the settings of a bridge that keeps credentials, TestBridge of a
// bridge's own credentials with other settings, BeginBridgeAuthorize;
// Import and RunImport; DeleteChannel. (A bridge's kept credentials are never shown back,
// but they go where its settings point: pointing them elsewhere is a
// sensitive change.) Without a grant good now, for this user and this
// device, they answer ErrReauth.

// ReauthFor is how long a Reauthenticate grant is good for.
const ReauthFor = 5 * time.Minute

// ReauthGrant is the proof Reauthenticate gives: its token, which the
// sensitive calls take as their Reauth, and when it stops being good.
type ReauthGrant struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

// Person is a user as admins see them (People).
type Person struct {
	User
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
	// Devices is how many devices of theirs are signed in.
	Devices int `json:"devices"`
	// Password, TwoStep and Passkeys: how they sign in.
	Password bool `json:"password,omitempty"`
	TwoStep  bool `json:"twoStep,omitempty"`
	Passkeys int  `json:"passkeys,omitempty"`
	// InvitedBy is the user whose invite they came in by.
	InvitedBy string `json:"invitedBy,omitempty"`
}

// UserUpdate changes someone; nil fields stay as they are. Reauth is a
// Reauthenticate grant's token, needed for a role to or from admin or
// owner, and for deactivating an admin or an owner.
type UserUpdate struct {
	ID          string  `json:"id"`
	Name        *string `json:"name,omitempty"`
	Role        *Role   `json:"role,omitempty"`
	Deactivated *bool   `json:"deactivated,omitempty"`
	Reauth      string  `json:"reauth,omitempty"`
}

// NewBot is a bot (an agent) to add, and the name of its first device.
type NewBot struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
	Device string `json:"device,omitempty"`
	Reauth string `json:"reauth,omitempty"`
}

// BotAdded is a bot added, and its first device's token, shown once.
type BotAdded struct {
	User  User   `json:"user"`
	Token string `json:"token"`
}

// TokenIssue asks for a token for another device of a bot.
type TokenIssue struct {
	UserID string `json:"userId"`
	Device string `json:"device"`
	Reauth string `json:"reauth,omitempty"`
}

// UserPassword sets someone's password.
type UserPassword struct {
	UserID string `json:"userId"`
	New    string `json:"new"`
	Reauth string `json:"reauth,omitempty"`
}

// UserDevice names one of someone's devices.
type UserDevice struct {
	UserID   string `json:"userId"`
	DeviceID string `json:"deviceId"`
}

// InviteFor is how long an invite is good for by default; InviteMaxFor
// the longest; InviteMaxUses the most accounts one makes.
const (
	InviteFor     = 7 * 24 * time.Hour
	InviteMaxFor  = 30 * 24 * time.Hour
	InviteMaxUses = 1000
)

// InvitePrefix starts every invite's code.
const InvitePrefix = "cct-inv-"

// NewInvite is an invite to make: the role the people coming in by it get
// (member by default; admin, member or guest), the handle and name it
// gives (a one-use invite only; else each person picks theirs), how long
// it is good for (InviteFor when 0) and for how many accounts (1 when 0).
type NewInvite struct {
	Role    Role          `json:"role,omitempty"`
	Handle  string        `json:"handle,omitempty"`
	Name    string        `json:"name,omitempty"`
	Expires time.Duration `json:"expires,omitempty"`
	Uses    int           `json:"uses,omitempty"`
	Reauth  string        `json:"reauth,omitempty"`
}

// Invite is an invite, without its code (kept as a hash only).
type Invite struct {
	ID        string    `json:"id"`
	Role      Role      `json:"role"`
	Handle    string    `json:"handle,omitempty"`
	Name      string    `json:"name,omitempty"`
	CreatedBy string    `json:"createdBy"`
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires"`
	Uses      int       `json:"uses"`
	Used      int       `json:"used"`
	Revoked   bool      `json:"revoked,omitempty"`
}

// Open reports whether the invite still makes accounts at the time given.
func (thisRef Invite) Open(at time.Time) bool {
	return !thisRef.Revoked && thisRef.Used < thisRef.Uses && at.Before(thisRef.Expires)
}

// InviteCreated is an invite made, and its code, shown once.
type InviteCreated struct {
	Invite Invite `json:"invite"`
	Code   string `json:"code"`
}

// Redeem makes an account from an invite: its code, the handle (when the
// invite names none), the name, the password (MinPassword characters at
// least) and the name of the device signing in.
type Redeem struct {
	Code     string `json:"code"`
	Handle   string `json:"handle,omitempty"`
	Name     string `json:"name,omitempty"`
	Password string `json:"password"`
	Device   string `json:"device,omitempty"`
}

// MinPassword is the fewest characters a password may have.
const MinPassword = 8

// FilesQuery asks for a page of a channel's files: before a file's ID
// (older than it; "" for the newest), at most Limit (50 by default, 200 at
// most).
type FilesQuery struct {
	ChannelID string `json:"channelId"`
	Before    string `json:"before,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// ChannelFile is a file of a channel's message.
type ChannelFile struct {
	File      File   `json:"file"`
	MessageID string `json:"messageId"`
	TopicID   string `json:"topicId,omitempty"`
	Seq       int64  `json:"seq"`
	AuthorID  string `json:"authorId"`
}

// FilesPage is a page of a channel's files, the newest first; More says
// there are older ones.
type FilesPage struct {
	Files []ChannelFile `json:"files"`
	More  bool          `json:"more"`
}

// DirectoryQuery asks for channels to browse: those whose name or
// purpose has Query (case ignored; all when empty), archived ones too with
// Archived, every channel with All (admins only), at most Limit (200 by
// default, 1000 at most).
type DirectoryQuery struct {
	Query    string `json:"query,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	All      bool   `json:"all,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// DirectoryEntry is a channel to browse: the channel (without its
// members), how many are in it, its newest message's time, and whether
// the caller is in it.
type DirectoryEntry struct {
	Channel    Channel   `json:"channel"`
	Members    int       `json:"members"`
	LastActive time.Time `json:"lastActive,omitzero"`
	Member     bool      `json:"member,omitempty"`
}

// OrgUpdate changes the org; nil fields stay as they are. The limits are
// how long after posting authors may edit and delete their messages (0:
// no limit).
type OrgUpdate struct {
	Name        *string        `json:"name,omitempty"`
	EditLimit   *time.Duration `json:"editLimit,omitempty"`
	DeleteLimit *time.Duration `json:"deleteLimit,omitempty"`
	NoReceipts  *bool          `json:"noReceipts,omitempty"`
}

// ServerInfo is how the server is set up, as far as a client may know:
// its settings file says, read-only.
type ServerInfo struct {
	Version    string        `json:"version"`
	MaxFileMiB int64         `json:"maxFileMiB"`
	KeepEvents time.Duration `json:"keepEvents"`
	// Providers are the sign-in providers, by name; Passkeys whether
	// passkeys are set up, PasskeysID their domain (RP ID).
	Providers  []string `json:"providers,omitempty"`
	Passkeys   bool     `json:"passkeys,omitempty"`
	PasskeysID string   `json:"passkeysId,omitempty"`
	// MCP is where agents reach the org ("off" for nowhere).
	MCP string `json:"mcp,omitempty"`
	// Connectors are the bridges' connectors found, by name.
	Connectors []string `json:"connectors,omitempty"`
}

// FieldKind is what a connector's form field takes.
type FieldKind string

const (
	FieldText   FieldKind = "text"
	FieldURL    FieldKind = "url"
	FieldSecret FieldKind = "secret"
	FieldNumber FieldKind = "number"
	FieldSwitch FieldKind = "switch"
	FieldChoice FieldKind = "choice"
)

// ConnectorField is a field of a connector's form: the key it sets, in the
// bridge's settings or, Credential, in its credentials (write-only).
type ConnectorField struct {
	Key        string    `json:"key"`
	Label      string    `json:"label"`
	Kind       FieldKind `json:"kind"`
	Required   bool      `json:"required,omitempty"`
	Default    string    `json:"default,omitempty"`
	Help       string    `json:"help,omitempty"`
	Advanced   bool      `json:"advanced,omitempty"`
	Credential bool      `json:"credential,omitempty"`
	// Choices are a choice field's values.
	Choices []string `json:"choices,omitempty"`
}

// Connector is a bridges' connector the server found, and its form. A
// connector too old to describe itself has no Fields: settings and
// credentials are then keys and values.
type Connector struct {
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"`
	Help     string `json:"help,omitempty"`
	// OAuth: its accounts may be authorized in a browser
	// (BeginBridgeAuthorize) instead of credentials typed in.
	OAuth bool `json:"oauth,omitempty"`
	// ReadOnly: nothing is sent to the platform (a feed).
	ReadOnly bool             `json:"readOnly,omitempty"`
	Fields   []ConnectorField `json:"fields,omitempty"`
}

// BridgeState is how a bridge is doing.
type BridgeState string

const (
	// BridgeWorking: its session is open, or opening, with no error.
	BridgeWorking BridgeState = "working"
	// BridgeRetrying: its last session failed (LastError); it is tried
	// again.
	BridgeRetrying BridgeState = "retrying"
	// BridgeFailing: it failed BridgeFailingAfter times in a row, or sends
	// failed for good: it needs an admin (new credentials, Retry).
	BridgeFailing BridgeState = "failing"
	// BridgePaused: an admin paused it.
	BridgePaused BridgeState = "paused"
)

// BridgeFailingAfter is how many failures in a row make a bridge failing.
const BridgeFailingAfter = 3

// Bridge is a channel's bridge, as admins see it: never its credentials'
// values.
type Bridge struct {
	ID        string            `json:"id"`
	ChannelID string            `json:"channelId"`
	Connector string            `json:"connector"`
	Settings  map[string]string `json:"settings,omitempty"`
	// Credentials are the keys of the credentials set, their values never.
	Credentials   []string    `json:"credentials,omitempty"`
	PublicDefault bool        `json:"publicDefault,omitempty"`
	State         BridgeState `json:"state"`
	LastError     string      `json:"lastError,omitempty"`
	Failures      int         `json:"failures,omitempty"`
	// LastRead is when it last read from the platform; Queued and Failed
	// how many sends wait, and failed for good.
	LastRead time.Time `json:"lastRead,omitzero"`
	Queued   int       `json:"queued,omitempty"`
	Failed   int       `json:"failed,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated,omitzero"`
}

// NewBridge is a bridge to set up: the channel (not direct, not bridged
// already), the connector (one of Connectors), its settings and
// credentials (or CredentialsRef, a FinishBridgeAuthorize's), and whether
// the channel's messages go to the platform unless sent as internal notes
// (else internal unless sent as public). Reauth when it carries
// credentials.
type NewBridge struct {
	ChannelID      string            `json:"channelId"`
	Connector      string            `json:"connector"`
	Settings       map[string]string `json:"settings,omitempty"`
	Credentials    map[string]string `json:"credentials,omitempty"`
	CredentialsRef string            `json:"credentialsRef,omitempty"`
	PublicDefault  bool              `json:"publicDefault,omitempty"`
	Reauth         string            `json:"reauth,omitempty"`
}

// BridgeUpdate changes a bridge; nil fields stay as they are. Settings
// and Credentials are replaced whole (Credentials, or CredentialsRef, with
// Reauth; Settings too with Reauth when the bridge keeps credentials,
// which then go where the new settings say); ChannelID moves it to another
// channel (not direct, not bridged).
type BridgeUpdate struct {
	ID             string            `json:"id"`
	ChannelID      *string           `json:"channelId,omitempty"`
	Settings       map[string]string `json:"settings,omitempty"`
	Credentials    map[string]string `json:"credentials,omitempty"`
	CredentialsRef string            `json:"credentialsRef,omitempty"`
	PublicDefault  *bool             `json:"publicDefault,omitempty"`
	Reauth         string            `json:"reauth,omitempty"`
}

// BridgePause pauses a bridge, or resumes it.
type BridgePause struct {
	ID     string `json:"id"`
	Paused bool   `json:"paused"`
}

// BridgeTest is what TestBridge tries: a bridge's own (ID), its settings
// replaced when given (with Reauth: its kept credentials then go where the
// new settings say); or a connector with settings and credentials (or
// CredentialsRef).
type BridgeTest struct {
	ID             string            `json:"id,omitempty"`
	Connector      string            `json:"connector,omitempty"`
	Settings       map[string]string `json:"settings,omitempty"`
	Credentials    map[string]string `json:"credentials,omitempty"`
	CredentialsRef string            `json:"credentialsRef,omitempty"`
	Reauth         string            `json:"reauth,omitempty"`
}

// BridgeTested is what a test found: the platform's own description, and
// how many events one read brought (kept nowhere).
type BridgeTested struct {
	Platform string `json:"platform"`
	MaxText  int    `json:"maxText,omitempty"`
	DMs      bool   `json:"dms,omitempty"`
	Edits    bool   `json:"edits,omitempty"`
	Events   int    `json:"events"`
}

// BridgeAuthorizeBegin begins an OAuth authorization of a connector's
// account: its settings (the instance), and the redirect the browser
// comes back to, http://127.0.0.1:PORT/PATH on the client's machine.
type BridgeAuthorizeBegin struct {
	Connector   string            `json:"connector"`
	Settings    map[string]string `json:"settings,omitempty"`
	RedirectURL string            `json:"redirectUrl"`
	Reauth      string            `json:"reauth,omitempty"`
}

// BridgeAuthorized is an authorization finished: the reference to the
// credentials the server keeps, until Expires, for AddBridge or
// UpdateBridge.
type BridgeAuthorized struct {
	Ref     string    `json:"ref"`
	Expires time.Time `json:"expires"`
}

// ImportKind names the chat an export is from.
type ImportKind string

const (
	ImportSlack      ImportKind = "slack"
	ImportMattermost ImportKind = "mattermost"
	ImportZulip      ImportKind = "zulip"
)

// ImportStart is an export to upload: the chat it is from, its file's name
// (which tells a zip from a .tar.gz or a .jsonl).
type ImportStart struct {
	Kind   ImportKind `json:"kind"`
	Name   string     `json:"name"`
	Reauth string     `json:"reauth,omitempty"`
}

// ImportPreview is what importing an export uploaded would bring: its
// people (those whose handle is in the org already are matched, the others
// new), channels (new or matched by name) and messages. The upload is kept
// until Expires.
type ImportPreview struct {
	ID          string     `json:"id"`
	Kind        ImportKind `json:"kind"`
	Name        string     `json:"name"`
	Size        int64      `json:"size"`
	Users       int        `json:"users"`
	NewUsers    int        `json:"newUsers"`
	Channels    int        `json:"channels"`
	NewChannels int        `json:"newChannels"`
	Messages    int        `json:"messages"`
	Expires     time.Time  `json:"expires"`
}

// ImportRun runs an import uploaded, by its preview's ID.
type ImportRun struct {
	ID     string `json:"id"`
	Reauth string `json:"reauth,omitempty"`
}

// Imported is what an import did.
type Imported struct {
	Users     int `json:"users"`
	Channels  int `json:"channels"`
	Messages  int `json:"messages"`
	Reactions int `json:"reactions"`
	// Skipped are the messages left out (joins, leaves, bots' own).
	Skipped int `json:"skipped"`
}
