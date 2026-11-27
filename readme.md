# comms-chat-team
Team chat: the best of Slack, Zulip, Teams and Discord, self-hosted, in Go
on [goframework.io](https://goframework.io). Groups hold channels, channels
hold topics and threads, and channels can be bridged to social media and
other chat networks.

The server daemon, the client daemon and the three UIs (terminal, web,
desktop) come with search, direct messages,
mentions and notifications, read receipts, reactions, edits and deletes, files,
importers of Slack, Mattermost and Zulip exports, the bridges with connectors to Bluesky, Mastodon and web feeds, and
agents over MCP; connectors to other platforms are for later releases. The design is
in [docs/design.md](docs/design.md) (bridges: [docs/bridges.md](docs/bridges.md)),
the research behind it in [docs/research](docs/research), and what
goframework.io lacks for it in goframework's one ledger of app requests (`goframework.io/app-requests.md`).
First steps for people using it: [guide.md](guide.md).

# processes
| Program | What it does |
| --- | --- |
| `comms-chat-team-server` | the server daemon: holds the org in SQLite and serves it to client daemons over goframework.io's application protocol, each admitted by a device token |
| `comms-chat-teamd` | the client daemon, one per user and machine: the connection to the server (resumed after any break), the cache, the outbox and the drafts; the UIs talk to it only, over a Unix socket (the web UI's pages over a loopback WebSocket, through `comms-chat-team-wui`) |
| `comms-chat-team-tui` | the terminal UI, on goframework.io's terminal-ui: talks to the client daemon only |
| `comms-chat-team-wui` | the web UI: serves its page on the loopback interface and passes the page's WebSocket on to the client daemon; the page talks to the daemon through goframework.io's TypeScript client; any user account on the machine comes in, or with sign-in on (`--sign-in`, `"wui": {"signIn": true}`) the person given its launch link (`comms-chat-team-wui link`) |
| `comms-chat-team-gui` | the desktop UI, on goframework.io's desktop-ui: talks to the client daemon only |
| `bridge-bluesky`, `bridge-mastodon`, `bridge-feed` | the bridges' connectors: plugins the server daemon starts (see bridges below) |

# layout
- `chatapi/`: the server's API, `Server`, and its types; the stub is
  generated (`go generate ./chatapi`)
- `internal/core/`: the org's model in SQLite: users and devices, groups,
  channels, topics, messages, read pointers, the event log
- `internal/server/`: `chatapi.Server` over the core, and the resumable
  event stream
- `clientapi/`: the client daemon's API for the UIs, `Client`; the stub is
  generated (`go generate ./clientapi`)
- `internal/clientd/`: the client daemon: the connection and its catching
  up, the cache, the outbox, the drafts, the UIs' updates
- `internal/clientconf/`: the client side's settings, which the client
  daemon and the UIs share
- `internal/tui/`: the terminal UI
- `web/`: the web UI's page in TypeScript (`src/clientapi.ts` generated
  from clientapi by `go generate ./clientapi`), built by `web/build.sh`
  (tsc, esbuild) into `internal/webui/frontend`, which the web UI
  embeds; the built files are kept, so `go build` needs no Node
- `internal/webui/`: the web UI's server: the page, and its WebSocket
  passed on to the client daemon
- `internal/gui/`: the desktop UI
- `bridgeapi/`: the connectors' API, `Account` (a session per bridge
  account); the stub is generated (`go generate ./bridgeapi`)
- `internal/bridges/`: runs the bridges in the server; `fake/` is the
  fake platform's connector
- `internal/mcp/`: the agents' MCP endpoint
- `cmd/comms-chat-team-server/`: the server daemon and its admin commands
- `cmd/comms-chat-teamd/`: the client daemon, and commands that talk to it
  as a UI does
- `cmd/comms-chat-team-tui/`: the terminal UI
- `cmd/comms-chat-team-wui/`: the web UI
- `cmd/comms-chat-team-gui/`: the desktop UI
- `cmd/bridge-bluesky/`, `cmd/bridge-mastodon/`, `cmd/bridge-feed/`: the
  connectors, as programs the server daemon starts
- `cmd/bridge-fake/`: the fake platform's connector, as a program: for
  development and tests, not part of the release

# building
Go 1.27. Until goframework.io's modules are published, comms-chat-team
builds against the workspace at `~/go/src/goframework.io`, through a
`go.work` that goframework.io's tool writes (it stays out of git):

```sh
python3 ~/go/src/goframework.io/tools/app-workspace.py .
GOPROXY=off go build -o bin/ ./cmd/...
GOPROXY=off go test ./...
```

SQLite is pure Go (`modernc.org/sqlite`): no cgo.

# running the server
```sh
bin/comms-chat-team-server init --org Acme --handle ana --name "Ana"   # prints ana's token
bin/comms-chat-team-server invite create --role member --expires 7d  # prints an invite's code, once
bin/comms-chat-team-server user password --handle ana                 # gives ana a password (admin changes ask it again)
bin/comms-chat-team-server serve
```

People come in by **invites** (the owner, 2026-11-15): an admin makes one
(here, or in a UI's Admin page) with a role (admin, member or guest), an
expiry (7 days by default, 30 at most) and a number of uses; its code,
`cct-inv-…`, is shown once and kept only as a hash. The person redeems it
on a sign-in screen ("I have an invite") or with `comms-chat-teamd setup
--invite`, picking their handle (unless the invite names one) and
password. Device tokens stay for bots (`user add --role bot`, `token`) and
for recovery; `user add` still prints a token for anyone.

It listens on a Unix socket in the user's runtime folder and on
`ws://127.0.0.1:7480/clients` (for a proxy ending TLS in front of it, or
`wss://` with `tls` set). Settings: `comms-chat-team-server.json` in the
user's config folder, or `--config`, and `COMMS_CHAT_TEAM_SERVER_*`:

```json
{
  "database": "/var/lib/comms-chat-team/server.db",
  "listen": ["wss://0.0.0.0:7443/clients"],
  "tls": {"certificate": "server.pem", "key": "server-key.pem"},
  "keepEvents": "168h"
}
```

# running the client daemon
Signed in with the user's password (asked for; with two-step sign-in on,
the authenticator app's code after it), with an invite's code (asked for,
then a new password: the account is made), or with the token the server's
admin printed for this device:

```sh
bin/comms-chat-teamd setup --server wss://chat.example.com/clients --handle bob
bin/comms-chat-teamd setup --server wss://chat.example.com/clients --invite --handle bob --name "Bob"
bin/comms-chat-teamd setup --server wss://chat.example.com/clients --token cct_…
bin/comms-chat-teamd serve
bin/comms-chat-teamd install     # or: start at every login, as your user service (and now)
bin/comms-chat-teamd uninstall   # stop starting it at login
```

It listens for the UIs on a Unix socket in the user's runtime folder (and
for the web UI's pages on `ws://127.0.0.1:7481/clients`, which
`comms-chat-team-wui` passes them on to), and works offline from its cache: history
already read, and an outbox that sends when the server is back (once: each
message carries its own ID). The same program talks to it:

```sh
bin/comms-chat-teamd status
bin/comms-chat-teamd create-channel --name support --topics required
bin/comms-chat-teamd join --channel general
bin/comms-chat-teamd send --channel support --topic "Login fails" --text "since 9:00"
bin/comms-chat-teamd history --channel general
bin/comms-chat-teamd watch
```

# signing in
A user signs in with a password, and, once they turn it on, a code of an
authenticator app (TOTP) after it: `two-step on` shows the app's key as a
QR code and as text, checks a code from the app, and prints ten recovery
codes, each good once in place of a code. Each sign-in gives the device a
token of its own, which the client daemon keeps. The server keeps
passwords as Argon2id hashes and recovery codes hashed one by one
(goframework.io's auth-password and auth-totp), takes each code once, and
slows a handle down after five wrong tries. The authenticator apps' keys
are kept sealed in the database (AES-256-GCM, each bound to its user)
under a key in a file of its own, `secrets.key` in the server's data
folder (the settings' `secretsKeyFile`), made at the first start, only the
server's user may read it. Back it up apart from the database: without it
no two-step key opens, and each user turns two-step sign-in on again.

```sh
bin/comms-chat-teamd password       # the current one (if any), then the new one twice
bin/comms-chat-teamd two-step on
bin/comms-chat-teamd two-step off   # with the password
bin/comms-chat-teamd sign-in-methods
```

**Sign in with a provider** (OpenID Connect; goframework.io's auth-oidc).
The server's settings name the providers; a user links their account at
one while signed in, then signs in through it. Only a linked account
signs in, matched by the provider's issuer and subject: none is matched
by its email, and none is made at a first sign-in (decided, the owner,
2026-11-12). Linking asks for the password again (with no password, one
of the user's passkeys: see below). The browser comes back to a port of
the user's machine (RFC 8252), so the provider's client takes
`http://127.0.0.1` redirects on any port. With two-step sign-in on, the
authenticator app's code is still asked after the provider.

The command line opens the default browser by itself and prints the
address too, to open by hand (from another machine's session, say). It
opens none with `--no-browser`, with `COMMS_CHAT_TEAM_NO_BROWSER` set, over
SSH, or without a display (no `DISPLAY` or `WAYLAND_DISPLAY` on Linux and
the BSDs).

```sh
bin/comms-chat-teamd sign-in-with link --provider Google        # the password, then the browser
bin/comms-chat-teamd setup --server wss://chat.example.com/clients --sign-in-with Google
bin/comms-chat-teamd setup --server wss://chat.example.com/clients --sign-in-with Google --no-browser
bin/comms-chat-teamd sign-in-with unlink --provider Google
```

Three providers, worked through (the shapes below follow each provider's
documentation; none was tried against the real provider here, only
against a test provider on loopback):

- **Google** (OpenID Connect). In Google Cloud's console, APIs & Services
  › Credentials › Create OAuth client ID, type *Desktop app*: Google takes
  loopback redirects on any port for that type. Its client secret goes in
  a file only the server reads.

  ```json
  "signInWith": [{"name": "Google", "issuer": "https://accounts.google.com",
                  "clientId": "1234-abc.apps.googleusercontent.com",
                  "clientSecretFile": "/etc/comms-chat-team/google-secret"}]
  ```
- **A self-hosted Keycloak** (OpenID Connect). A client in the realm with
  client authentication on and the standard flow; valid redirect URI
  `http://127.0.0.1/*`, the port left out (the command line takes a free
  port each time; RFC 8252 section 7.3 says the server ignores it: check
  that your Keycloak version does). The issuer is the realm's address.

  ```json
  "signInWith": [{"name": "Acme SSO", "issuer": "https://sso.example.com/realms/acme",
                  "clientId": "chat", "clientSecretFile": "/etc/comms-chat-team/sso-secret"}]
  ```
- **GitHub** is not OpenID Connect for signing people in: it is OAuth 2.0
  with an API of its own for who the user is, no ID token and no
  discovery document. The server signs in through OpenID Connect only, so
  GitHub is not named in `signInWith` directly. It works through a broker
  that is OpenID Connect towards the server and signs in at GitHub: add
  GitHub as an identity provider in the Keycloak above (Identity
  providers › GitHub, a GitHub OAuth app whose callback is Keycloak's),
  and the "Acme SSO" entry signs GitHub's users in. Dex does the same.

**Passkeys** (WebAuthn; auth-webauthn), when the server's settings set
them up. A passkey is bound to a domain (the settings' `id`, WebAuthn's
RP ID), and its ceremonies run in a browser: the web UI's "+ passkey"
adds one, at an origin the settings name, once the user gave their
password again (with no password, one of their passkeys). For the web UI
of the user's own machine that is `http://localhost:PORT` (a passkey
takes no IP address: open the web UI by `localhost`, not `127.0.0.1`).

```json
"passkeys": {"id": "localhost", "name": "Acme chat", "origins": ["http://localhost:7482"]}
```

- **Changing `id` invalidates every passkey made under the old one**:
  each is bound to its RP ID by the authenticator, and signs in nowhere
  else. Users then sign in another way and add their passkeys again.
- User verification is required (a PIN or a fingerprint), so a passkey is
  two steps on its own: with two-step sign-in on, **no code is asked after
  a passkey** (a password or a provider still asks it).
- A passkey whose counter goes back (the authenticator says it was used
  fewer times than the server saw: perhaps a copy of it) is **refused**,
  for signing in and for proving it is the user. Remove it and add it
  again.
- **Without a password.** A user who holds two passkeys at least may
  remove their password (`password remove`, given it). From then on they
  sign in with a passkey (or a linked provider). The server never lets
  an account end up with no password and fewer than two passkeys:
  removing the password with fewer is refused, and so is removing a
  passkey that would leave one. Adding a passkey, linking a provider or
  setting a password again then wants one of their passkeys in place of
  the password, which needs a browser (the web UI asks for it when
  adding a passkey; the command line cannot). Two-step sign-in, if on,
  stays on (a provider's sign-in still asks the code); turning it off
  needs a password set again. A user an admin made without a password,
  signed in by the admin's token, has nothing to prove it with, and is
  not asked.
- `passkey remove --id ID` removes one; `sign-in-methods` lists them.
  Signing in with a passkey is the web UI's sign-in screen's "Sign in
  with a passkey" (a passkey needs a browser).

```sh
bin/comms-chat-teamd password remove     # two passkeys at least first
bin/comms-chat-teamd passkey remove --id ID
```

**Signing in from the UIs.** While the client daemon has no server set
up, or holds no token for it (never signed in, signed out, or its token
revoked from elsewhere: the server refusing it signs the daemon out),
every UI shows a sign-in screen in place of the chat: the server's
address, a handle and password, the authenticator app's code when the
server asks, a button per provider the server offers (the daemon opens
the provider's page in the browser, as the command line does, and shows
the address too; the web UI opens it in a tab), "Sign in with a passkey"
in the web UI, and a token the admin gave. The daemon keeps the device's
token in its settings, as `setup` does, and reads the org again when
another user (or another server) signs in. The UIs never hold the token.

**Account.** The terminal's Alt+M, the desktop's Settings (the gear), the web
UI's Account button: the user's name, password (set, changed, removed
holding two passkeys), two-step sign-in (the key as a QR code and as
text; the recovery codes shown once), providers linked and unlinked,
passkeys (added in the web UI, removed anywhere), the devices signed in
(each signed out: its token revoked, its connections ended), do not
disturb, and signing this device out (its token revoked, its cache
emptied). The web UI has no Sign out of its own launch session (that
ends by idle or lifetime); Account's "Sign this device out" signs the
device out of the team server.

# channels, presence, notifications
The terminal's Alt+C, the desktop's About (ⓘ in the conversation's header), the web UI's
Settings in the conversation's header: a channel's name, purpose,
archived, members (added by handle), leaving or joining, how the user
hears of it, and (terminal) the topic open resolved or reopened.

- **Presence.** A user is online while a device of theirs is connected
  and someone is at it, away when every device of theirs is (a client
  daemon with no UI connected is away), busy with do-not-disturb on,
  offline otherwise. The UIs mark it on direct conversations and members
  (● online, ◐ away, ⊘ busy, ○ offline) and say the user's own in the
  status line. The server keeps it in memory, never in the database.
- **Typing.** "@bob is typing…" above the composer, for the conversation
  open; told to the channel's members connected, for six seconds unless
  said again, never kept.
- **Notifications.** Per channel: the default (direct messages and
  mentions), every message, mentions only, or nothing (muted: counted,
  dimmed, not called for). **Do not disturb** for 30 minutes, an hour,
  8 hours or until switched off: no notifications on any device, and the
  others see the user as busy. Both are the user's, kept by the server,
  followed by every device of theirs.

# search
Every UI searches the messages its user may read (Ctrl+F): words, matched
as a word's start, accents and case ignored, the newest first, the words
found marked; and operators, `from:@bob`, `in:#support`, `topic:"Login
fails"`, `before:2026-11-03`, `after:2026-11-01`. The server indexes the
messages with SQLite's FTS5 as they are posted, edited and deleted.

# administering
Admins (and owners) manage the org from the UIs' Admin page, through the
client daemon (clientapi), or from the server's command line on its
machine. Every admin call checks the caller's role on the server, in the
same transaction as the change, and is written to the server's log (who,
which call, on what; never a secret).

- **People**: the list (role, active or deactivated, devices, how they
  sign in, who invited them), a role changed, a name, deactivated (every
  device signed out at once) or reactivated, a password set, someone's
  devices listed and revoked. Owners are made, unmade and changed by
  owners only; the last owner stays one; nobody deactivates themselves.
- **Bots** (agents): added with their first token (shown once), more
  tokens issued; people get no token from a client: they are invited.
- **Invites**: made, listed (used, spent, expired, revoked), revoked.
- **Groups** deleted (their channels move to the top level); people taken
  out of a channel (by admins, or by the one who made it); a channel's
  files listed; a directory of the channels to browse and join.
- **The org**: its name, the edit and delete limits, read receipts.
- **Bridges** and **imports**: below.

**Sensitive changes ask the password again.** Issuing a token, setting
someone's password, making or unmaking an admin or an owner (or
deactivating one), an admin's invite, a bridge's credentials (or pointing
the credentials a bridge keeps at other settings), an OAuth authorization
and an import want a re-authentication: the UI asks the user's password
(or a passkey, for a user with none) and gets a grant good for 5 minutes,
on that device only. A user with neither a password nor a passkey cannot
make these changes from a client: give them a password first. The server's
command line needs none (whoever runs it holds the database).

What stays in the server's settings file, never set from a client: which
connectors may run (a client picks among those the server found), TLS, the
listen addresses, the database, `secretsKeyFile`, the passkeys' domain and
origins, the sign-in providers and their secrets, the MCP address. Making
the org (`init`) and an owner locked out (`user password`) stay on the
command line.

```sh
bin/comms-chat-team-server user list
bin/comms-chat-team-server user role --handle bob --role admin
bin/comms-chat-team-server user deactivate --handle bob      # reactivate to undo
bin/comms-chat-team-server invite create --role guest --expires 1d --uses 5
bin/comms-chat-team-server invite list
bin/comms-chat-team-server invite revoke --id <id>
bin/comms-chat-team-server org --name "Acme Corp" --edit-limit 15m --delete-limit 0
bin/comms-chat-team-server receipts --off
bin/comms-chat-team-server group delete --name Eng
```

# importing from Slack, Mattermost and Zulip
A Slack export (Slack's admin settings › Import/Export), the zip or its
folder unpacked: users (matched by handle, or added), channels, messages at
their times, threads, reactions, mentions; joins and the like left out. It
can be run again: nothing is imported twice. The users added sign in once
an admin gives them a token or a password.

```sh
bin/comms-chat-team-server import slack --from ~/Downloads/acme-slack-export.zip
```

A Mattermost bulk export (`mmctl export create`, then `mmctl export
download`), the zip or its `.jsonl`: teams become groups, their channels
the groups' (named `team-channel` when there are several teams, as each
has a town-square), users (an admin's role kept), posts at their times,
replies as threads, reactions, direct and group messages as direct
conversations, files attached (from the zip, or the folder beside the
`.jsonl`).

```sh
bin/comms-chat-team-server import mattermost --from ~/Downloads/export.zip
```

A Zulip export (the organization's settings › Data exports, or
`manage.py export`), the `.tar.gz` or its folder unpacked: streams become
channels whose messages are in topics, as Zulip's are (an archived
stream archived), users (matched by their e-mail's name; owners and
admins as admins, guests as guests, bots as bots), messages at their
times with Zulip's mentions and links as ours, reactions, direct and group
messages as direct conversations. Zulip's own bots' messages (welcome-bot)
and notes to self are left out. The files messages link to are attached
to them (a file too large for the server, or not in the export, stays a
link). Imports keep files in the server's files folder.

```sh
bin/comms-chat-team-server import zulip --from ~/Downloads/zulip-export-q1.tar.gz
```

From a UI (Admin › Imports, owners only, the password asked again): the
export's file is uploaded over the connection (a zip for Slack, a zip or a
`.jsonl` for Mattermost, a `.tar.gz` for Zulip; 4 GiB at most), into the
server's files folder, never read from a path on the server; a preview
says how many people (and how many are new), channels and messages it
brings; importing runs from the upload, which is then deleted (an upload
not run is dropped after an hour).

# bridges
A channel can be bridged to an account on another platform, through a
connector: a goframework.io plugin the server starts. Each post there is a
topic here, its comments the topic's messages; a direct conversation with
the account is a topic too; the platform's people are contacts (they never
sign in). A message in a bridged channel is an internal note or a public
reply, as the channel does by default (`--public` when bridging: public
unless a note), switched per channel with Ctrl+P in every UI and drawn
differently while public; a public reply answers the post or the
conversation, a public message in a new topic is a new post. The platform's
edits and deletes come in too; its echo of our own sends is matched, not
taken for new messages.

```sh
bin/comms-chat-team-server bridge add --channel social --connector bridge-fake --settings folder=/tmp/fake-platform
bin/comms-chat-team-server bridge list
bin/comms-chat-team-server bridge edit --channel social --settings folder=/tmp/other --public
bin/comms-chat-team-server bridge pause --channel social          # resume to go on
bin/comms-chat-team-server bridge retry --channel social          # failed sends queued again
bin/comms-chat-team-server bridge remove --channel social         # the channel keeps its history
```

Bridges are managed from the UIs too (Admin › Bridges): each with its
status (working; retrying, with its last error; failing, after three
failures in a row or a send refused for good; paused), when it last read,
how many sends wait and failed; added from a form each connector describes
itself (its fields, which of them are credentials, which advanced), tested
(a session opened, the platform described, one read, nothing kept), edited
(settings and credentials replaced whole, the public default, moved to
another channel; its session starts again), paused and resumed, retried,
removed (the messages waiting to go out are dropped). A bridge's
**credentials are write-only** from clients: a UI sees which keys are set,
never their values, and they are **sealed at rest** (AES-256-GCM under
`secretsKeyFile`, as the two-step keys; those kept plain by older
versions are sealed at the server's next start). Mastodon's OAuth runs
from a UI: the browser comes back to the client daemon on the admin's
machine, and the server exchanges the code and keeps the tokens; the UI
gets only a reference to them for the bridge it saves. A channel's
default (internal notes or public replies) is kept on the server, for
every member's composer.

The connectors are `bridge-*` programs beside the server or in its data
folder's `connectors` folder, found as they come, and those the settings
name (`connectors`). The real platforms come one at a time
([docs/bridges.md](docs/bridges.md), section 10):

- `bridge-bluesky`: a Bluesky account. Its posts (those made in Bluesky's
  apps too) are topics, the replies in their threads their messages, a
  post mentioning or quoting it a topic of its own, each direct
  conversation a topic; a public message is a post, a reply in the
  topic's post's thread, or a direct message. Links, mentions and tags
  are marked as Bluesky shows them. It polls every 20 seconds (`poll`);
  `service` is another PDS than bsky.social; `dms=off` leaves direct
  messages out. Its credentials, an app password (allowed direct
  messages, for them), from a file:

  ```sh
  printf 'identifier=acme.bsky.social\npassword=xxxx-xxxx-xxxx-xxxx\n' > bsky.credentials
  bin/comms-chat-team-server bridge add --channel bluesky --connector bridge-bluesky --credentials-file bsky.credentials
  ```

  Bluesky has two ways in, and both are kept (decided, the owner,
  2026-11-12). An **app password** (Settings › Privacy and security › App
  passwords) works for any server, reachable from the internet or not:
  it is what the connector takes today. **Bluesky's OAuth** signs the
  account in without a password the server keeps, but Bluesky fetches
  the client's metadata from a public https address, so it applies only
  to a server with one (its own domain and certificate); it is not built
  yet. A server on a private network uses an app password.
- `bridge-mastodon`: a Mastodon account (or GoToSocial's, Akkoma's,
  Pleroma's): the same, a private ("direct") thread a topic; a reply
  mentions who it answers, as Mastodon's apps do, and a send is made once
  however often it is retried (Idempotency-Key). Settings `instance`
  (https://mastodon.social) and `poll`; credentials `token=`, an access
  token with the read and write scopes (Preferences › Development), or
  `--authorize`: an app registered on the instance and the account
  authorized in a browser on the machine the command runs on (OAuth with
  PKCE, goframework.io's auth-oauth2):

  ```sh
  bin/comms-chat-team-server bridge add --channel social --connector bridge-mastodon --settings instance=https://mastodon.social --authorize
  ```
- `bridge-feed`: a web feed (RSS 2.0, RSS 1.0, Atom), read-only: each
  entry a topic, its summary and link the first message. It asks every
  15 minutes (`poll`, in seconds) with the validators it was last given,
  so an unchanged feed costs a 304; the first read takes the newest 10
  (`first`). Nothing is sent to a feed: a public message is refused.

  ```sh
  bin/comms-chat-team-server bridge add --channel releases --connector bridge-feed --settings url=https://go.dev/blog/feed.atom
  ```
- `bridge-fake`: a platform that is a folder, for trying the bridges:
  what happens there is a line appended to its `inbox.jsonl`, what it
  publishes appears in its `outbox.jsonl`.

# agents
An AI agent is a member with the bot role, reaching the org over MCP
(Streamable HTTP, answered as JSON) at `http://127.0.0.1:7483/mcp` (the
setting `mcp`; `off` for none), its device token as the bearer token. It
sees and does what its member may: the tools `list_channels`,
`read_messages`, `search_messages`, `my_mentions`, `send_message` and
`react`. A web page's request is refused unless its origin is in the
settings' `origins` (against DNS rebinding). An agent's public message
in a bridged channel does not go to
the platform: it waits, internal and marked awaiting approval, until a
person in the channel approves it (`a` on it in the terminal, Conversation
› Approve in the desktop, its button in the web).

```sh
bin/comms-chat-team-server user add --handle helper --name "Helper" --role bot   # prints its token
claude mcp add --transport http chat http://127.0.0.1:7483/mcp --header "Authorization: Bearer cct_…"
```

# files
Files are attached to messages: the terminal's Alt+U (a path) and `s` on a
message to save its files into the downloads folder; the desktop's
Conversation › Attach a file (Ctrl+U, desktop-ui's file dialog) and Save the
message's files (Ctrl+Shift+S); the web's 📎 or a drop on the composer,
images shown, a click downloading; `comms-chat-teamd send --file`. The
server keeps each file by its content's SHA-256 (the same bytes kept once)
in its `files` folder, up to `maxFileMiB` (50); only those who see a
message with the file read it. Uploads and downloads stream over the same
connections as everything else.

# reactions, edits, deletes
Any member reacts to a message with an emoji, once per emoji (the same one
again takes it back); authors edit their messages (the text before is
kept, "(edited)" shown) and delete them (a tombstone stays, its text, its
edits and its reactions gone), within the limits an admin sets. In the
terminal, on a message selected with Up and Down in the messages: `+` 👍,
`r` another emoji, `e` edit, `Delete`; Up in the empty composer edits the
last message. In the desktop UI they are on a message's hover bar (👍 👀
✅ 🔥, more reactions, reply, edit in place, delete with a question beside
it, save its files), the reactions a chip each (a click toggles yours),
"(edited)" a link to the earlier texts, and Up in the empty composer. In the web UI they are on a message's
hover, the reactions a chip each, and Up in the empty composer.

# moving a message into a topic
A message (outside any topic) and its thread can be turned into a new
topic of a channel whose topics are required, an existing one or one made
on the spot: by the message's author, the channel's creator or an admin,
who must be in the target. The messages keep their authors, times, edits,
reactions and files, the replies follow in order, and who had read them
still has; nothing is left behind in the source. Not in or out of a
bridged channel.

```sh
bin/comms-chat-team-server message move --channel general --seq 12 --to support --title "Login fails"
bin/comms-chat-team-server message move --channel general --seq 40 --new-channel incidents
```

A deleted message disappears from the UIs, unless it started a thread
with replies left (a stub keeps the thread reachable); a topic, or a
thread, whose messages are all deleted is removed.

# deleting a channel or a topic
Beside archiving (which keeps everything, read-only), a channel can be
deleted for good, by its creator or an admin who re-authenticates: its
messages, threads, topics, reactions, edits, mentions, read state, search
entries and files (off the server's disk, unless another file has the same
bytes) go; an audit entry stays (who, which, when; no content). Never
#general, a direct conversation, or a bridged channel (remove its bridge
first). A topic is deleted the same way by its starter, the channel's
creator or an admin (a thread: its replies; the message it started stays).

```sh
bin/comms-chat-team-server topic delete --channel support --title "Old ticket"
bin/comms-chat-team-server channel delete --name scratch
```

# direct messages
A direct conversation is of two to nine people, private, and keeps its
people: opened again by any of them it is the same one. Ctrl+O in every UI
(the web's + beside "Direct messages"), or `comms-chat-teamd dm --to bob
--text "…"`. Every message in one notifies its other people, as a mention
does. A guest writes directly only to people of a channel they are in.

# mentions
`@handle` mentions a member of the channel; `@channel`, `@here` and `@all`
mention every member but the author. The server keeps who each message
mentions; the client daemon counts each channel's unread mentions and
tells the UIs of a new one: a toast in the terminal, a desktop
notification (a click opens the conversation), a browser notification
once allowed, `@2` beside the channel and the message marked.

# formatting
Messages are Markdown as GitHub reads it: `**bold**`, `_italic_`,
`` `code` ``, fenced code blocks, quotes, lists, tables, links. The client
daemon renders it for the UIs with goframework.io's codecs-text-markdown,
safe (HTML typed in a message is shown as text, unsafe links are
emptied) for the web, which shows it as HTML. The terminal shows it
through goframework.io's Transcript (laid out by codecs-text-markdown),
the desktop through its own layout (internal/mdlines): bold, italic,
struck and code text in their styles, links underlined (a terminal that
knows hyperlinks opens them, the desktop opens them on a click), quotes
behind a bar, lists behind their bullets. In all three a line break typed
is kept, as chat keeps it (internal/chatmd).

# read receipts
Under a conversation's newest message, who else read it: "✓ seen by @bob"
in the terminal, "✓ Seen by Bob Smith" in the desktop and the web. They
are the read pointers the server keeps anyway, so no write per message;
another member reading further tells the channel at once. They are on
unless switched off: by the org, by an admin for a channel, or by each
user for themselves (who sends none sees none). Alt+E in the terminal,
Conversation › Read receipts in the desktop, the switch under one's name in
the web, or:

```sh
bin/comms-chat-teamd receipts --off                       # mine
bin/comms-chat-teamd receipts --off --channel general     # a channel's, an admin
bin/comms-chat-team-server receipts --off                 # the org's
bin/comms-chat-teamd history --channel general --read     # print, and mark read
```

# the terminal UI
With the client daemon serving:

```sh
bin/comms-chat-team-tui
```

```
╭─ Acme ───────────────────╮ #general  —  everything                                      ╭─ Threads ──────────────────╮
│ #general                 │                                                              │ All of #general            │
│ #support                 │                                                              │ ↳ live from bob          1 │
│                          │                                                              │                            │
│                          │02:58 @bob hello from bob                                     │                            │
│                          │02:58 @ana hi team                                            │                            │
│                          │02:58 @bob live from bob                                      │                            │
│                          │           ↳ 1 reply                                          │                            │
│                          │╭────────────────────────────────────────────────────────────╮│                            │
│                          ││Message #general                                            ││                            │
╰──────────────────────────╯╰────────────────────────────────────────────────────────────╯╰────────────────────────────╯
  Acme · @ana · ● online
```

(The screen internal/tui's test draws, its empty rows left out.)

The GUI's keys, and only those (the owner, 2026-11-18):

| Keys | Do |
| --- | --- |
| Shift+Enter, Enter | send; a new line |
| Ctrl+K | switch to a channel, filtered as typed |
| Ctrl+F | search: the rail's Search pane, the results in the conversation's place |
| Alt+Up, Alt+Down, Alt+A | the channel before, after, the next with messages unread |
| Tab | between the rail, the channels, the messages, the topics and the composer |
| Up, Down (in the messages) | select a message: its hover bar under it |
| Ctrl+R; Ctrl+Shift+Y, R, E, D, A, S | on the message selected: reply; 👍, react, edit, delete, approve, save its files |
| Escape | from a topic, a thread, Browse or the results back to the conversation |
| Ctrl+O, Ctrl+N, Ctrl+T, Ctrl+J, Ctrl+Shift+J | a direct message, a new channel, a new topic, join the channel open, Browse |
| Ctrl+P | the channel open public or internal |
| Ctrl+U, Ctrl+I, Ctrl+, | attach a file; the channel's About; Settings |
| Alt+R; Escape twice | retry; discard the messages the server refused (the first Escape says "Press Escape again to discard") |
| Alt+X | quit |

A terminal without the kitty keyboard protocol cannot send Shift+Enter,
Ctrl+Shift+letter, Ctrl+, or Ctrl+I: there the same is on Alt+ that key,
and a line at the bottom says so. The TUI has none of a terminal's own
keys (no Ctrl+C quit, Ctrl+L redraw or Ctrl+Z suspend); Alt+X quits, as
in every suite TUI.

A channel whose every message is in a topic asks for one when a message
has none. What is typed is kept as a draft per conversation, in the client
daemon, while another is open.

**Admin in the terminal UI** (admins and owners): in Settings (Ctrl+,),
after the account's buttons (the owner, 2026-11-16: no key of its own),
Admin's pages, each a dialog of rows: People (Manage…: role, devices, a
password or a bot's token, deactivate), Invites (Create invite…: the code
shown once; Revoke), Roles, Groups, Channels (Delete…: the name typed
back), Bridges (each with its status; New bridge…: the connector's own
form; Edit…, Pause, Retry, Test, Remove…; Authorize… prints Mastodon's
address), Imports (owners: an export's path), Agents (the token with the
`claude mcp add` line), Server. Changes like a role, a password, a token,
a bridge's credentials or a channel's delete ask your password first
(it holds five minutes). The sign-in screen has **I have an invite…**.

# the web UI
`comms-chat-team-wui` serves it on `127.0.0.1:7482`, with the client
daemon serving.

**Sign-in is off by default** (the owner, 2026-11-14): `bin/comms-chat-team-wui
open` opens `http://127.0.0.1:7482/` (`link` and `comms-chat-teamd web`
print it), and every user account on this machine can reach the page,
and through it the client daemon, as you. Its checks of its own names and
its own page's connection (below) stay on either way, so other sites'
pages are kept out. Turn the sign-in on where the machine's other
accounts are not trusted (a shared machine): `"wui": {"signIn": true}` in
`~/.config/comms-chat-team/comms-chat-teamd.json`
(`COMMS_CHAT_TEAMD_WUI__SIGNIN=true`), or `comms-chat-team-wui --sign-in`
(give `link` and `open` the flag too, before the command, when the
setting is not in the file). This is the web UI's own sign-in, not the
team server's: your account on the server signs in as before.

With it on, the page is for the person given its link: it prints one when
started on a terminal, and while it runs

```sh
bin/comms-chat-team-wui --sign-in &
bin/comms-chat-team-wui --sign-in link   # http://127.0.0.1:7482/?launch=…, good once, for ten minutes
bin/comms-chat-team-wui --sign-in open   # opens one in the default browser
```

(`comms-chat-teamd web` prints one too, with the setting). The browser
exchanges the link for a session cookie (`comms-chat-team-wui-<port>`,
HttpOnly, SameSite=Strict), which ends after 12 hours unused, 7 days at
most (goframework's networking-http-server `Launch`; the page has no
Sign out, the owner 2026-11-14). When the session ends,
comms-chat-team-wui restarted, or expired, the page says so ("Session ended") and stops reconnecting;
`comms-chat-team-wui open` opens a new one. The links are signed with
`comms-chat-team-wui.key` in the runtime folder; `open` goes through a
page there, so a link is on no command line. The page holds no secret.

The page's WebSocket (`/clients`, beside the page: one origin) goes on to
the client daemon's `ws://127.0.0.1:7481/clients`, which admits only the
daemon's token, `comms-chat-teamd.token` in the runtime folder (only the
user may read it), which comms-chat-team-wui presents, never the
browser's cookie, and only from the page's origin: other users of the
machine, and other sites in the browser, are refused. The daemon's Unix
socket admits the user's programs (the terminal and desktop UIs, the
commands) without a token; a ws:// address given in `listen` wants the
token too, which the UIs present (`--token` gives another).

Two sign-ins, one over the other: the web UI's session says only that the
browser is this machine's user's, as the socket's permissions say it of
the terminal and desktop UIs. Who that user is in the org is the server's
business, as before: the client daemon acts with this device's token
(`setup`: a password, a passkey, a provider), and the page's "+ passkey"
and its re-authentication go to the server, which checks the page's
origin (the passkeys' `origins`). Signing out of the web UI ends the
browser's session, not the device's token. The web UI answers only to
its own names (421 to any other: a site whose name was pointed at this
machine) and passes on only its own page's WebSocket (403); the daemon
checks the page's origin again. Both take their rule from the same
settings, the client side's `comms-chat-teamd.json`, which the web UI
reads as the other UIs do:

```json
{"wui": {"listen": "127.0.0.1:7482", "hosts": ["chat.lan:7482"]},
 "webClients": "ws://127.0.0.1:7481/clients"}
```

`wui.hosts` adds names the page is reached by (a proxy's, a LAN name):
the daemon's default `origins` are made from `wui.listen` and
`wui.hosts`, so a name is given once (`origins`, when given, replaces
that default whole). A web UI listening off the loopback interface must
name itself in `wui.hosts`. `"web": "off"` in the settings turns the web
UI off: the daemon takes no pages, and `comms-chat-team-wui` does not
start (a `"web"` address from older settings is read as `wui.listen`).
Shift+Enter sends, Enter starts a line, Ctrl+K switches
channel, Ctrl+F (or the box above the channels) searches, Alt+Up and Alt+Down go through the channels, Alt+A to the next
unread one, Escape leaves a thread or a topic; a message's "Reply in
thread" starts a thread.

![the web UI](docs/screenshots/web-thread.png)

**Admin in the web UI** (admins and owners): the sidebar's Admin opens a
page in place of the chat, its sections on the left (← Back to chat, or
Escape): the same sections as the terminal's and the desktop's, bridges
as cards with their status, Authorize in the browser… opening Mastodon's
page in a new tab, an import's file chosen in the browser. The sign-in
form has **I have an invite…**.

# the desktop UI
With the client daemon serving:

```sh
bin/comms-chat-team-gui            # Breeze light, until a theme is picked in Settings › Appearance
bin/comms-chat-team-gui --headless shot.png   # paints offscreen once the org is read
```

It builds without cgo (`CGO_ENABLED=0`; Wayland and X11 are spoken in Go).
No menu bar and no status bar (the owner's redesign, 2026-11-15): every
action sits where the thing it acts on is.

- **The rail**, at the far left: **Direct messages**, **Channels** and
  **Search** (Ctrl+F: the field and your recent searches), each a pane of
  the sidebar, unread counts on the first two; the last one is
  remembered.
- **The title bar** (the window's caption): the org, your **avatar** (your presence; do not disturb for 30 min, 1
  hour, 8 hours or until you turn it off; Account and security; Sign
  out), **Admin** (admins and owners) and **Settings** (the gear, Ctrl+,)
  before the caption buttons.
- **The sidebar**: Channels with **+** (new channel, Ctrl+N) and
  **explore** (browse and join, Ctrl+Shift+J) on its header, each group
  with its **+**; Direct messages (its own pane) with its **+** (Ctrl+O); bold while
  unread, a pill for mentions, dimmed when muted, a bell on the row under
  the pointer mutes it.
- **The conversation**: its header opens the details panel on the right:
  threads (or topics), members, files, About (name and purpose edited in
  place, notifications, members, More: group, conversations, read
  receipts; Leave, Archive and Delete, which asks the channel's name typed
  back and your password). **A click on a message opens its thread
  there**, a new one when it has none; **threads and topics open there**, with
  their own composer (a topic's title, rename and Resolve at its top),
  never in place of the messages. A channel that keeps every message in a
  topic shows its topic list in the middle (Open, Resolved, All; New
  topic, Ctrl+T). A deleted message leaves nothing (a deleted thread's
  first message leaves a quiet line, so its replies stay reachable).
  **Move to topic…** on a message's hover bar moves it and its thread into
  a topic of a topics channel (or a new one), its title proposed from the
  message.
- **The composer**: Enter is a new line, **Shift+Enter sends**; attach
  (Ctrl+U, or drop files), emoji, files as chips; in a bridged channel
  Internal note or Public on the platform (Ctrl+P). A message not sent
  says so on itself with Retry and Discard (Alt+R; Escape twice: the first
  says "Press Escape again to discard", the second discards).
- **Search** shows its results in the conversation's place; **Browse
  channels** previews a channel before you join (Ctrl+J).
- **Settings**: profile, sign-in and security (password, two-step,
  providers, passkeys), devices, notifications, privacy (read receipts),
  appearance, about.
- **Admin**: a full page with Back to chat: people and roles, groups (new,
  rename, describe), channels; invites, bridges, imports, agents and the
  server's settings come with the server's admin calls.
- A problem (the daemon or the server unreachable, catching up) shows in a
  strip under the title bar while it lasts.

Keys: Ctrl+K jumps to a channel or a person, Alt+Up, Alt+Down and Alt+A go
through the channels, Ctrl+R (or Return on a message selected with Up and
Down) replies in its thread, Ctrl+Shift+Y 👍, Ctrl+Shift+R more reactions,
Ctrl+Shift+E edit, Ctrl+Shift+D delete, Ctrl+Shift+S save its files,
Ctrl+Shift+A approve an agent's message, Ctrl+I the details panel, Escape
steps back (a popover, the panel, search or browse, Admin, a topic).

Its look is **Breeze light** by default, whatever the look every
desktop-ui program shares (look.json) says. Settings › Appearance lists
every theme goframework has (desktop-ui-themes-all) and a pick applies at
once to this window alone, kept in `comms-chat-team-gui-theme.json` in the
settings folder (`~/.config/comms-chat-team/` on Linux); "Use the shared
theme" there gives the window look.json's. Corners, icons and fonts follow
look.json either way.

![the desktop UI](docs/screenshots/desktop.png)

# licence
[The Free License](license).
