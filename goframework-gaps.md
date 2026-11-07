# goframework.io gaps found building comms-chat-team

Gaps and rough edges in goframework.io hit while building this team chat
application (server daemon, client daemon, terminal UI, desktop UI, web
UI), for the framework's maintainers. Each entry says where it was
verified and what would fix it. New findings are appended under **Open**
as they turn up; numbers are never reused, so a number always means the
same gap.

comms-chat-team builds against the local goframework.io workspace at
`~/go/src/goframework.io`, last checked at **dbcd6f4** (2026-11-07).

Entries #1–#4 were found while designing ([docs/design.md](docs/design.md)), before any
code: each is something the design needs and a framework could hold for
any application, checked against the workspace's readmes, app.md, etl.md
and todo.md and a search of its sources. They will be re-checked against
code once comms-chat-team uses the modules around them.

## Open

### 4. No authentication building blocks

No module does password hashing, TOTP, WebAuthn/passkeys, or OAuth 2.0 /
OpenID Connect (as a client or a relying party). `oauth` appears only in
vfs-source-remote-gdrive's own token handling.

comms-chat-team needs all of them: sign-in with password + TOTP, passkeys,
"Sign in with <OIDC provider>" (design, research report › identity), and
OAuth 2.0 with PKCE and refresh for every bridged platform (design D5: X,
LinkedIn, Meta, Mastodon, Bluesky).

Would fix it, as separate modules:
- passwords: argon2id hashing with parameters stored in the hash and
  rehash-on-login when they change;
- TOTP (RFC 6238) with provisioning URIs, and recovery codes;
- WebAuthn: registration and assertion for a relying party;
- OAuth 2.0 client (authorization code + PKCE, refresh, token storage
  through a small interface, RFC 8414 discovery) and OpenID Connect login
  on top of it (ID token validation, JWKS caching); vfs-source-remote-gdrive
  could move onto it.

### 8. uitest has no stand-in for Application.Post

desktop-ui-widgets' `uitest.Session` mounts a tree with no application, so
nothing runs work posted to the UI thread. A view written as an
application writes it, taking `Application.Post` to hand back what its
goroutines read, cannot be driven in a test without the test supplying a
queue of its own and running it between steps (comms-chat-team's
internal/gui/gui_test.go, `loop`). terminal-ui's uitest has this built in:
its `Driver.Wait` runs the work posted with `App.Do`. Found against
44aadd3.

Would fix it: a `Session.Post(func())` (or the Host offering one) with
`Session.Wait(condition)` running what was posted until the condition
holds, as terminal-ui's driver does, so a view takes the same `post`
function in the application and in its tests.

### 10. A text area keeps Up on its first line

terminal-ui-text's `TextArea` takes Up even with the cursor on its first
line, where it moves nothing, so a command on the area or above it never
sees the key. A chat's composer offers Up in an empty composer to edit
the last message sent (Slack, Zulip, Discord, Teams); comms-chat-team's
TUI binds Ctrl+Up instead (internal/tui/tui.go, `composer.editLast`).
Found against 44aadd3.

Would fix it: the text area declining Up on its first line and Down on
its last (its key going on to the commands, as a command's `Handle`
returning false does), or an option for it.

### 12. No MCP server

AI agents speak the Model Context Protocol: JSON-RPC 2.0 over Streamable
HTTP (or stdio), with `initialize`, `tools/list` and `tools/call`.
app-spec already frames JSON-RPC 2.0 calls, describes an interface's
methods and their types, and admits clients by token, yet nothing in
goframework.io offers an interface as MCP tools. comms-chat-team writes
the protocol by hand (internal/mcp: the handshake, the tool list with
hand-written JSON schemas, the bearer token, the errors), over
networking-http-server. Found against 6855516.

Would fix it: an `app-mcp` module serving an interface's methods (or
chosen ones, with descriptions) as MCP tools, their input schemas made
from the argument types, over Streamable HTTP and stdio, admitting by
the same `Admit` as clienthost; a plugin could then be offered to agents
as it is to clients.

### 17. A kept event's handler cannot refuse it; a client cannot tell it caught up

A Go client following kept events (app-plugin's client, `OnEvent` with
`Options.From` and `Reload`) moves its cursor past an event whatever its
handler did: `OnEvent`'s handler returns nothing, and the Follower sets
the cursor after `deliverKept`. comms-chat-team's client daemon writes
each event into its cache, its cursor with it, in one transaction; when
the write fails (a full disk, a locked file) the event must be had again,
not skipped. The daemon works around it (internal/clientd/daemon.go
`take`, `connect`): the first event it cannot write marks the connection
broken, every event after it on that connection is dropped, and the
connection is closed and made again (`client.Connect` with `From` the
cache's cursor), with a backoff: a second client made for what the first
could do itself. TestEventTakenAgain renames the cache's table under it.

And nothing tells a client it has caught up: `Connected` runs at the
handshake, beside `Reload`, so the daemon says it is online before
reading the org again, then syncing, then online (TestResyncAfterPruning
waits for the resync rather than for "online"). Before, its own stream
said so when it opened. Found against 144b817.

Would fix it: a handler for kept events that returns an error
(`client.OnKept[T](event, func(ctx, T) error)`, or `OnEvent`'s error
taken for kept ones), on which the Follower keeps its cursor and follows
again from it after its wait, as after a failed stream; and an
`Options.Following func(ctx, protocol.Cursor)` run once the stream after
a connection (or a reload) is caught up with the log's newest; the same
in app-client-typescript.

### 18. The stub generator writes no types for an API's events

app-plugin/stub writes the TypeScript types an API's methods carry, and
no others: an application's events (kept or not) are named strings with
payloads the generator never sees. comms-chat-team's client daemon keeps
its updates as kept events now (clientapi.Update, of
clientapi.UpdateKinds); with `Updates` gone from clientapi.Client, the
generated web/src/clientapi.ts lost `Update` and `Notification`, and the
page declares what it reads of them, and the kinds' names, itself
(web/src/main.ts `Update`, `updateKinds`), to be kept in step with the Go
by hand. Found against 144b817.

Would fix it: events declared beside an API (`protocol.Events[Client]`
naming each event and its payload's type, or a `//stub:event name Type`
line) that app-plugin/stub writes, Go and TypeScript: the payloads' types,
the names as constants, and a typed `events` map for
app-client-typescript's `connect`.

## Fixed

| # | Gap | Fixed in | Change |
| --- | --- | --- | --- |
| 16 | desktop-ui-widgets' Transcript gave a link clicked to no one | terminal-ui-widgets c5f8c42, desktop-ui-widgets d31027e | the GUI's transcript follows a link clicked (OpenLink for http, https and mailto, the pointing hand and the address as its tooltip over a link), its own link opening gone |
| 15 | Markdown could not read a paragraph's line endings as line breaks | codecs-text-markdown 6a6aa71, terminal-ui-widgets 213ebfd, desktop-ui-widgets 204a429 | `SetMarkdownBreaks(true)` in the TUI, `MarkdownBreaks = true` in the GUI, `markdown.HTML(text, GFM\|HardBreaks, ...)` in the client daemon's notifications; internal/chatmd gone |
| 13 | Markdown was laid out only inside widgets' own Markdown view | codecs-text-markdown 6a6aa71, terminal-ui-widgets 213ebfd, desktop-ui d48d852, desktop-ui-widgets 204a429 | the TUI's and GUI's transcripts take each message as an entry's Markdown, emphasis in true italics in the GUI; internal/mdlines and both conversions gone |
| 6 | No widget for a stream of wrapped entries, newest at the bottom | terminal-ui-widgets 9fe29be, desktop-ui-widgets fd1dbab, desktop-ui 8ac514b, terminal-ui 48ea02a | both UIs' message panes are the toolkits' Transcript: the TUI's messages.go and the GUI's transcript.go keep only what they draw beside an entry (the GUI's avatars, mention marks and thread rules through `EntryPaint`), their own wrapping, scrolling and selection gone; older pages load through `OnTop`, merged by `clientapi.KeepOlder` |
| 9 | A toast over a bordered layout lost its first character | not goframework's (terminal-ui-widgets 505dc8a, a test holding it) | the toast drew its text whole: the title was "bob in #general" because the core names a user without a name by the handle, and the client daemon's "@" + handle fallback never ran; it now takes a name equal to the handle for none ("@bob in #general"), TestTUI waits for it |
| 14 | No web feed codec; no ISO-8859 or Windows code pages | codecs-text-feed 8cb6165, codecs-text-charsets | bridge-feed reads a feed with `feed.Read` (its address for relative links, the answer's Content-Type charset over the document's): RSS 2.0 and 0.9x, RSS 1.0, Atom, Atom's XHTML, every single-byte code page; its own structs, HTML-to-text, dates and Latin-1 reader gone (feed.go 407 lines to 268), its tests as they were, a Windows-1252 feed added |
| 1 | An application's events were lost while a client was away | app-spec 0453bdb, app-plugin 2ab8ea6, app-client-typescript b130988 | both of comms-chat-team's logs are kept events now. The server's events table is its `KeptLog` (internal/core/kept.go: `Read` filtered by the reader's channels, the pruned `ErrNotKept`, the log's identity in the database, migration 10), served by clienthost (`Kept.Log`, `Clients.Appended` after each commit) and followed by the client daemon (`OnEvent` per kind, `From` its cache's cursor, `Reload` a snapshot). The client daemon's updates are its cache's `KeptLog` (internal/clientd `updatesLog`, its identity in the cache), served to the UIs' socket and the web page's (`Daemon.Clients`) and followed by the TUI, the GUI and `watch` (`clientapi.Following`, `Reload` reading `State`) and the page (`events`, `onReload`). chatapi's `Events`, clientapi's `Updates`, both `ErrResync`s, the two streams and their buses are gone (chatapi and clientapi 0.2.0). Checked over the binaries: a server restarted mid-run and the daemon follows on with no snapshot; a database and a cache made before, upgraded, follow on from their `lastEventId`. See #17 and #18 for what is worked around |
| 3 | No full-text search | data-search cd6ddc7 | internal/core/search.go reads a query with `search.Parse` (from:, in:, topic:, before:, after: its Fields) and finds through `Index.Match` on migration 2's FTS5 table, described by its name: its own query parser, quoting and snippet SQL gone (193 lines to 109); TestSearch's cases, FTS5's syntax typed as text among them, as they were |
| 2 | No database module for an application's own data | data-sql 9f604dc | internal/core opens its SQLite through `datasql.Open` (WAL, busy timeout, foreign keys, one writer), writes in `db.Update` (retried when another process holds the lock; the event streams woken in `AfterCommit`), reads in `db.View`, and migrates through `db.Migrate`, a database made before taking its `user_version` as its `Baseline`; its own write lock and migration loop gone; the client daemon's cache (internal/clientd) the same |
| 5 | A command's title could not be changed with its keys | terminal-ui 9d45b27, terminal-ui-widgets d38b575 | `app.Retitle("textarea.submit", "Send")` beside its `app.Bind(…, "enter")` in internal/tui/tui.go: the key hints and the palette say "Enter Send" (checked in TestTUI) |
| 7 | Clients' WebSocket could not share the application's HTTP server | app-spec 873304e, app-plugin d2096f3, app-client-typescript cf4f72a | the client daemon mounts the web clients' `Clients.Handler()` at /clients on the page's own server (internal/webui): one origin, one port; config.json and port 7481 gone, the page's CSP `connect-src 'self'` |
| 11 | config could not read app-spec's plugin settings | app-spec 6a89d45, config-spec b371177, config-all 71de8aa | the server's `Config.Connectors` is `[]app.Plugin` (command, or dial and token, idleTimeout as text), its own Connector type gone |
