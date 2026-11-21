# comms-chat-team design

Team chat: the best version of Slack, Zulip, Teams and Discord, self-hosted,
built in Go on the local goframework.io. Messenger-type apps are out of
scope (a project of their own). Background and evidence:
[research/team-chat-apps.md](research/team-chat-apps.md).

This file records what the design review decided, in the order it was
decided. Open items are at the end.

## Decided

### D1. Two daemons, three UIs on the client side

```
 TUI ─┐
 GUI ─┼─ Unix socket / loopback ─ client daemon ── network ── server daemon
 WUI ─┘                          (one per user,              (one per org)
                                  per machine)
```

- **Server daemon** holds the org: accounts, groups, channels, threads,
  messages, files, search, permissions, bridges, the event queue. It is the
  only process the network reaches.
- **Client daemon** runs on the user's machine (or a box they reach, as
  commander-wui does). It holds the connection to the server, the local
  cache, the outbox, drafts and notifications, so the UIs open instantly,
  read history offline, and agree with each other.
- **TUI, GUI and WUI** all connect to the client daemon only. They are
  thin: no UI talks to the server directly. The WUI is its own program,
  `comms-chat-team-wui`, as every app of the suite has (the owner,
  2026-11-09; ledger R30): it serves the page on loopback and passes the
  page's WebSocket on to the client daemon (the commander-wui pattern).
  Until 2026-11-10 the client daemon served the page itself.
- **Transport is goframework.io's application protocol** (app.md):
  JSON-RPC 2.0 in its frames, with calls, events, sessions and streams, and
  APIs declared as Go interfaces with generated stubs.
  - UI ↔ client daemon: the client daemon serves clients through
    app-spec's `kit/clienthost`, over a Unix socket for the TUI and GUI
    (`app-plugin/client`) and over loopback WebSocket for the WUI's page
    (app-client-typescript).
  - Client daemon ↔ server daemon: the same protocol over `wss://` with a
    token, the client daemon being one of the server's clients.
  - Resuming after a disconnect is the protocol's kept events
    (goframework-gaps.md #1, fixed upstream; that file is retired, its
    last version at dd24360): the server's
    database is its log (each event read by those it is told to), the
    client daemon follows on from the cursor its cache keeps and reads a
    new snapshot when told the events after it are kept no longer. The
    client daemon's updates to its UIs are kept events too, its cache
    their log: a UI follows on from its last update across the daemon's
    restarts, and reads the state again when told to.
  - `(device_id, client_msg_id)` makes sends idempotent; HTTP carries file
    uploads and downloads.
- Server code links no UI code; the client daemon links no UI code.

### D2. Org → groups (optional) → channels → threads/topics → messages

- A **group** holds channels. Groups are optional: a channel can live at
  the top level and be moved into a group later, or back out.
- A **channel** holds **threads/topics**; messages belong to a thread or topic.
- Scenarios this must serve:
  1. A group per external customer, holding a few channels for that
     customer.
  2. A channel with threads and no group, moved into a group later.
  3. A "social media" group whose channels are each bridged two-way to an
     external social media account (see D5).
- **Loose messages are per channel.** Each channel is either *topics
  required* (Zulip-like: every message in a named thread/topic) or
  *threads optional* (Slack-like: loose messages, any of which can start a
  thread). Bridged social channels are always topics required.
- **External access is configurable**, all three models available, chosen
  by the admin:
  - *group-scoped guests*: a customer's people see only their group's
    channels (or a chosen subset), never the rest of the org, its member
    list or its search;
  - *channel-scoped guests*: guests added channel by channel, the group
    being organisation only;
  - *group members*: each group has its own member list and roles;
    channels inherit from the group unless overridden.

### D3. SQLite now, Postgres later

Pure-Go SQLite (modernc.org/sqlite, no cgo), FTS5 for search, storage
behind an interface so a Postgres backend can be added for large installs.

### D4. Bots and AI agents are members

Bots/agents are real members with scoped tokens: they can be @-mentioned,
join channels, follow threads. The server exposes an MCP endpoint and a
search API scoped to the agent's permissions. Conventional accounts, no
keypair identities.

### D5. Bridges to social media and chat networks

Designed in [bridges.md](bridges.md); platform evidence in
[research/social-media-bridges.md](research/social-media-bridges.md).

- **Our own model, connectors adapt to it.** The core stores its own
  channels, topics, messages, contacts and publish groups; each platform
  is a connector (a goframework.io plugin, D12) that translates both ways.
  The model and the connector contract are designed and built first, with
  a fake connector; real connectors come later, one platform at a time.
- **Two modes.** *Account*: a channel bound to one account of ours (a
  Facebook Page, an X account); each published post is a topic, comments
  and replies are messages in it, DMs and mentions arrive as topics of
  their own. *Room*: a channel mirrored with an external room (Discord,
  IRC, Slack, Matrix, Telegram group), messages both ways.
- **Post once, publish everywhere**: a publish group's post is one
  canonical post with a variant per channel, published to all of them.
- **Composer**: per-channel default between internal note and public
  reply; it never switches by itself; public replies look different.
- **Agents draft public replies; people approve** (auto-send allowed per
  channel where the platform permits).
- **Intake transports** (stream, poll, webhook, tunnel, relay) are
  deployment, not connector code. A relay service for platforms that need
  one vendor-run app (LinkedIn, TikTok, Pinterest, Reddit, Teams) is not
  built now; decided before those platforms.
- Platforms in order: Bluesky, Mastodon, Telegram, Discord, IRC, email,
  RSS; then X, YouTube, Slack, Matrix, Nostr; then Meta; then the ones
  needing a relay.
- Used for marketing and support.

### D6. No end-to-end encryption now; opt-in later

TLS in transit, optional encryption at rest. Later, an opt-in MLS-based
E2EE mode for DMs and private channels, with the features it loses
(server search, agents, bridges, export/retention) stated in the UI.
Bridged channels can never be E2EE. Design rule from now: deletion and
redaction events never carry content.

### D7. No mobile, no calls

Desktop (GUI), terminal (TUI) and web (WUI) on computers only. No voice,
video or screen share; no push relay.

### D8. Licence: The Free License

The same as comms-mail, comms-chat-lan and commander
([../license](../license)). Code from copyleft projects (Mattermost's
AGPL parts, Postiz, the AGPL mautrix bridges) is not reused, only their
ideas; MIT/Apache/MPL libraries (Chatwoot is MIT, mautrix-go is MPL-2.0)
can be used under their terms.

### D9. No federation now; guests cover cross-company work

External people join as guests under D2's configurable models.
Server-to-server shared channels may come later; interop with other
networks (Matrix included) goes through the bridge framework (D5).

### D10. Read receipts everywhere, configurable

"Seen by" in DMs, group DMs and channels. Admins can switch them off per
org or per channel; each user can stop sending theirs. Stored from the
read pointers the server already keeps, so receipts cost no extra writes
per message.

### D11. Importers: Slack, Mattermost, Zulip, Discord, Teams

Slack's export (ZIP of JSON) first, as the de facto format; then
Mattermost and Zulip bulk exports; then Discord and Teams through their
export tools' formats.

### D12. Extension through goframework.io plugins

The server daemon runs on goframework.io's `app-as-service-w-plugins`:
plugins are separate programs (`app-plugin`) the server starts, supervises
and stops, talking over stdin/stdout, with the contract a Go interface in a
package both import. Each bridge connector (D5) is such a plugin,
implementing one connector interface, so a broken or slow platform
connector cannot take the server down. Anything goframework.io's plugins
lack goes into goframework's one ledger of app requests,
`goframework.io/app-requests.md`.

### D14. Messages, read state, density

- Read state: a read pointer per (user, channel, topic) plus sparse rows
  for mentions and saved messages; unread and mention counts are computed
  from them. Read receipts (D10) read the same pointers.
- Markup: CommonMark + GFM, stored as the author wrote it, rendered by
  codecs-text-markdown (raw HTML omitted).
- Edits and deletes: allowed, within time limits an admin sets; edit
  history kept and visible; a delete leaves a tombstone with no content.
- Density: compact and cozy in the GUI and WUI; the TUI is always compact.

### D13. goframework.io first, everywhere

Every need below is met by a goframework.io module where one exists.
Anything a framework could hold for any application and that
goframework.io lacks is reported in goframework's ledger,
`goframework.io/app-requests.md`, when it is needed,
and is built here only until the framework has it. Third-party code is the
last resort and is named here.

| Need | goframework.io module | Notes |
| --- | --- | --- |
| Daemons' life cycle, services | `app`, `app-as-service`, `app-as-service-w-plugins`, `system-service-*` | both daemons install as user/system services |
| Bridge connectors as plugins | `app-plugin`, `app-w-plugins` | D12 |
| UI ↔ client daemon ↔ server | `app-spec` protocol, `kit/clienthost`, `app-plugin/client`, transports `websocket`/`tls` | D1; resumable events: gap #1 |
| WUI's page talking to the client daemon | `app-client-typescript` | stubs generated from the Go API |
| HTTP (uploads, webhooks, WUI files, OAuth callbacks) | `networking-http-server`, `networking-http-client` | |
| WebSocket | `networking-websocket` | |
| Server TLS certificates | `networking-acme` | Let's Encrypt with no certbot |
| Signed webhooks, ActivityPub requests | `networking-http-signatures` | RFC 9421 |
| Retries, backoff, rate limits (API and bridge queues) | `resilience` | per-action token buckets |
| TUI | `terminal-ui`, `-widgets`, `-text` | |
| TUI over SSH or in a browser from the client daemon | `terminal-ui-serve-ssh`, `terminal-ui-serve-web`, `networking-ssh-server` | a client daemon on a server box serves its TUI to `ssh` |
| Inline images in the TUI | `terminal` (graphics) | |
| Desktop GUI | `desktop-ui`, `-widgets` (and `owntheme`), `-platform-all`, `-themes-all`, `-text-complex` | Breeze light by default; every theme in Account › Appearance, the pick the window's own (R218) |
| Composer with formatting | `desktop-ui-richtext` | |
| Thread/members panels | `desktop-ui-dock` | |
| Tray, desktop notifications | `desktop-ui-platform-freedesktop` (and per OS) | |
| Screen readers | `desktop-ui-a11y` | |
| Icons | `desktop-ui` (its own tool icons, `style.UseToolIcons`) | desktop-ui-icons is gone (the owner) |
| Markdown (CommonMark + GFM), safe HTML | `codecs-text-markdown` | raw HTML omitted by default |
| Image formats for previews | `codecs-image-webp`, `-bmp`, `-ico` | decoding |
| File storage (local disk, S3) | `vfs`, `vfs-source-disk`, `vfs-source-remote-s3`, `vfs-operations` | blob store behind `vfs.FS`; moving between stores with vfs-operations |
| Small state files (client daemon) | `vfs-statefile` | |
| Configuration | `config-all`, `config-cli`, `cliflags` | |
| Logs, metrics, traces | `logging-*`, `metrics-*`, `metrics-exporters-prometheus`, `metrics-tracing-http` | |
| Asking a running daemon what it does | `debug-agent`, `debug-cli` | |
| Panics kept from crashing | `trycatch` | |
| In-process events | `events` | server-internal fan-out |
| Structured concurrency | `flow` | |
| Time-sortable IDs, tokens | `xtend-random` | message IDs, invite tokens |
| Errors with codes | `xtend-errors` | API error codes |
| Debounce/throttle (typing, presence) | `xtend-channel` | |
| Reminders, scheduled send | `xtend-time`, `dsa-collections-queue-priority` | |
| Caches (read state, presence) | `dsa-collections-map-concurrent`, `-map-sorted`, `-set` | |
| Human-readable sizes and times | `xtend-fmt` | |
| Database | none: gap #2 | `modernc.org/sqlite` (third-party) until then |
| Full-text search | none: gap #3 | SQLite FTS5 through the database |
| Passwords, TOTP, WebAuthn, OAuth 2.0 / OIDC | `auth-password`, `auth-totp`, `auth-webauthn`, `auth-oidc`, `auth-oauth2` (gap #4, ledger R18) | sign-in (password, two-step, passkeys, "Sign in with"); the Mastodon bridge's OAuth |
| Platform SDKs (Telegram, Discord, Bluesky, ...) | none, and not framework material | per bridge plugin; third-party or written in the plugin |

### D15. Sign-in (the owner, 2026-11-12)
- "Sign in with" a provider matches only an account the user linked
  while signed in, by issuer and subject: no match by email, no account
  made at a first sign-in.
- The providers shown in the readme: Google and a self-hosted Keycloak
  (OpenID Connect), and GitHub, which is OAuth 2.0 only and so comes in
  through a broker (Keycloak's or Dex's GitHub identity provider).
- A passkey (user verification required) is two steps on its own: no
  two-step code after it. A provider's sign-in still asks the code.
- A user may remove their password once they hold two passkeys; an
  account never ends with no password and fewer than two passkeys (the
  server refuses the removal of the password or of a passkey that would
  leave it so).
- Adding a passkey, linking a provider, and setting a password on an
  account without one ask the user to prove it is them again
  (`chatapi.Reauth`): the password, or, with none, one of their passkeys
  (`BeginPasskeyCheck`).
- The passkeys' domain (RP ID) comes from the settings; changing it
  invalidates every passkey.
- A passkey whose counter goes back is refused.
- Bluesky: both its OAuth (only for a server with a public https
  address, for the client's metadata; not built yet) and app passwords.
- The command line opens the default browser for a provider's sign-in
  and prints the address too; `--no-browser`,
  `COMMS_CHAT_TEAM_NO_BROWSER`, SSH or no display open none.

### D16. Sign-in in the UIs, account, presence, notifications (2026-11-14, the owner's 0.0.1 list)
- The client daemon signs in for the UIs (clientapi's SignIn,
  StartProvider/FinishProvider, BeginPasskeySignIn, SignOut) and keeps
  the device's token in its settings; the UIs never hold it. A token the
  server refuses signs the daemon out (connection state `signed-out`).
- Presence and typing are never kept: the server's presence is a
  protocol state (Clients.SetState) worked out from the devices
  connected, each saying whether it is away; typing is an event to the
  channel's members connected. The daemon passes both on to the UIs as
  states of its own.
- Notification levels and do-not-disturb are the user's preferences, kept
  by the server (schema 13) and told to their devices only (PrefsChanged),
  so every device follows them; the client daemon decides what to notify.
- The two-step keys are kept sealed (AES-256-GCM under `secretsKeyFile`;
  goframework ledger R215 asks for a helper).
- Keys: the terminal's Alt+C (channel) and Alt+M (account); the desktop
  and web UIs add menu items and buttons, no shortcut.

### D17. Everything an admin does, from a client (2026-11-15, the owner; the API round)
- **All features are manageable from the UIs**: chatapi 0.4.0 and
  clientapi 0.4.0 carry people, bots, invites, groups, channels, the org,
  bridges and imports; the server's command line has a command for each
  admin action besides (CLI and UIs level).
- **Invites replace printed device tokens for people**: a code
  (`cct-inv-` and 130 random bits in base32), shown once, kept as its
  SHA-256; a role (admin, member, guest), an expiry (30 days at most),
  uses; redeemed without a token (`RedeemInvite`, bounded by the server's
  sign-in rate) with the handle, name and password the person picks.
  Tokens stay for bots and recovery.
- **Admin checks in the core**, in the transaction that changes things;
  owners only touch owners; the last owner stays.
- **Sensitive calls want a re-authentication grant** (`Reauthenticate`:
  the password, or a passkey for a user with none; good 5 minutes, for
  that user on that device; `ErrReauth` without it): tokens, passwords,
  admin and owner roles, admin invites, bridge credentials (and kept ones
  pointed at other settings), OAuth, imports. A token alone never makes
  them; a user with no password and no passkey cannot.
- **Bridge credentials are write-only and sealed** (AES-256-GCM under
  `secretsKeyFile`, their own HKDF purpose, bound to the bridge's ID); a
  client sees the keys set. OAuth is run by the server for the client's
  loopback redirect; the client gets a reference.
- **A client never names a program**: it picks among the connectors the
  server found, each describing its own form (`bridgeapi.Connector`).
- **Imports read only what is uploaded**, owners only.
- **What stays server-side** (the settings file or the command line):
  connector programs, TLS, listen addresses, the database, the secrets
  key, the passkeys' domain and origins, the providers and their secrets,
  the MCP address, `init`, an owner's recovery.
- **Audit**: every admin call to the server's log (who, which, on what;
  never a secret).

### D18. Moving into topics; deleted messages (2026-11-16, the owner)
- A message outside any topic, with its thread, moves into a new topic of
  a topics-required channel (existing or new); the messages keep their IDs
  and everything hanging on them; the source keeps nothing (no notice;
  MessageMovedOut tells where it went); bridged channels refused both
  ways; the author, the channel's creator or an admin, a member of the
  target.
- A deleted message is not shown, unless it started a thread with replies
  left (a stub); a topic or thread left with tombstones only is removed.

### D19. Deleting for good (2026-11-16, the owner)
- Channels and topics can be deleted with all their content, beside
  archiving: every row, the search entries, the kept events that told
  them, and the files' bytes no other file shares; an audit entry (no
  content) stays. A channel by its creator or an admin with a
  re-authentication; a topic by its starter, the channel's creator or an
  admin. Never #general, a direct conversation, or a bridged channel
  (its bridge removed first).

### Settled by goframework.io and the sibling projects

- Desktop GUI: goframework.io desktop-ui (native), as comms-mail.
- Web UI: a TypeScript page served by `comms-chat-team-wui`, talking to
  the client daemon through app-client-typescript, its WebSocket passed on (commander-wui's layout: `web/` built into
  an embedded frontend).
- Terminal UI: goframework.io terminal-ui.

## Open

- Bridges: test X's reply rule with a paid key before X ships; legal read of Threads' display clause before Threads ships; retention defaults for mirrored content.


## Build plan

Each milestone builds, passes its tests and runs before the next starts.

1. **Server core.** *Done 2026-11-03.* Module layout, `chatapi` (the server's API, Go
   interfaces with goframework.io stubs), SQLite store and migrations
   (org, users, devices and tokens, groups, channels, membership, topics,
   messages, edits, read pointers), the durable event log and its
   resumable stream, idempotent sends, the server daemon on
   `app-as-service` with clienthost on `wss://`/`ws://`, and an admin
   command to create the org and its first users.
2. **Client daemon.** *Done 2026-11-03.* Connection to the server with resume, local cache
   and outbox, the API the UIs use (`clientapi`) on a Unix socket and
   loopback WebSocket.
3. **TUI** on terminal-ui. *Done 2026-11-03.*
4. **WUI**: TypeScript page served by the client daemon. *Done 2026-11-03.*
   Its own program, `comms-chat-team-wui`, since 2026-11-10 (R30, R38).
5. **GUI** on desktop-ui. *Done 2026-11-03.*
6. Search, files, notifications, permissions in depth, agents/MCP,
   bridges' core with a fake connector, importers. *Done 2026-11-03:*
   search, direct messages, mentions and notifications, reactions, edits
   and deletes in the UIs, the bridges' core with the fake connector,
   files, the Slack importer, agents over MCP with their public replies
   approved by people, read receipts, the Bluesky and Mastodon connectors, the Mattermost
   and Zulip importers. Next: the other connectors, the Discord and Teams
   importers.
