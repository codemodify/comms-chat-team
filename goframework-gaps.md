# goframework.io gaps found building comms-chat-team

Gaps and rough edges in goframework.io hit while building this team chat
application (server daemon, client daemon, terminal UI, desktop UI, web
UI), for the framework's maintainers. Each entry says where it was
verified and what would fix it. New findings are appended under **Open**
as they turn up; numbers are never reused, so a number always means the
same gap.

comms-chat-team builds against the local goframework.io workspace at
`~/go/src/goframework.io`, last checked at **144b817** (2026-11-03).

Entries #1–#4 were found while designing ([docs/design.md](docs/design.md)), before any
code: each is something the design needs and a framework could hold for
any application, checked against the workspace's readmes, app.md, etl.md
and todo.md and a search of its sources. They will be re-checked against
code once comms-chat-team uses the modules around them.

## Open

### 1. An application's events are lost while a client is away

app.md › events: "Each plugin has a bounded queue; an event past it is
dropped and logged. Events are not kept for a plugin that is down." The
same holds for clients of `kit/clienthost`; app-client-typescript's
`reconnect: true` reconnects and leaves the catch-up to `onConnected:
() => refresh()`.

comms-chat-team needs the client daemon to miss nothing across a laptop's
sleep or a dropped network: every UI and every client daemon resumes where
it was. Each chat application would otherwise write the same thing on top
of the protocol: a durable, ordered event log per subscriber with ids,
`resume from <last id>`, a bound after which the client is told to reload
(Zulip's event queue, Matrix's `since` token).

Built around twice so far, the same way each time: the server daemon keeps
its events in SQLite and offers `Events(after)` as a stream (internal/core,
internal/server), and the client daemon keeps its own log of updates for
the UIs and offers `Updates(after)` the same way (internal/clientd). Each
is a table with ids, a pruning bound, "too old" and "newer than any"
answers (the latter for a database made again), and a stream woken through
goframework.io's `events` bus.

Would fix it: resumable event streams in app-spec's protocol, kept per
client by clienthost (in memory, or in a store the application gives, with
a size or age bound), with the client stubs (Go and TypeScript) sending
their last id on reconnect and hearing "too old, reload" when it has
expired.

Fixed upstream (app-spec 0453bdb, app-plugin 2ab8ea6, app-client-typescript b130988). The server and the client daemon are on it: the server's events table is its `KeptLog` (internal/core/kept.go: `Read` filtered by the reader's channels, the pruned ones `ErrNotKept`, the log's identity kept in the database), clienthost serves it (`Kept.Log`, `Clients.Appended` after each commit), and the client daemon follows it (`OnEvent` per kind, `From` its cache's cursor, `Reload` a snapshot); chatapi's `Events` and `ErrResync`, and the server's own stream and bus, are gone. The client daemon's updates to its UIs are next. See #17 for what the daemon works around.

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

### 6. No widget for a stream of wrapped entries, newest at the bottom

A chat's messages (and a thread's comments, an agent's transcript, a log
of multi-line records) are entries of several wrapped rows each, laid out
from the newest at the bottom up, following the newest until scrolled
back, asking for older entries at the top, with an entry selectable by
Up and Down for actions on it. terminal-ui-widgets' `LogView` follows a
growing log, but of single lines; `List` holds rows of one line each;
`ScrollView` of a column of labels lays every entry out. comms-chat-team's
TUI has its own (internal/tui/messages.go, `messagePane`, about 300 lines:
wrapping by the cell model, anchoring to the bottom, a "newer" marker,
selection and reveal, the top reached), against 44aadd3.

Would fix it: a widget of entries the application renders (spans, a
header, an indented body, notes under it), wrapped to the width and kept
wrapped across resizes, bottom-anchored with following, `OnTop` for older
pages (keeping the place when they are prepended), and a selection by
entry; the desktop toolkit would want the same.

desktop-ui has none either: its `ListView` and `CardList` give rows of a
line (a card's snippet is cut to one), so the desktop UI paints its own
(internal/gui/transcript.go, `transcript`, inside a `ScrollView`: wrapping
with `Font.Wrap`, an author's run of messages under one header, a thread's
root over its replies, selection by Up and Down), as comms-chat-lan's
chatui did before it (chatui/transcript.go). Two applications, the same
widget.

Fixed upstream (terminal-ui-widgets 9fe29be, desktop-ui-widgets fd1dbab, desktop-ui 8ac514b, terminal-ui 48ea02a). The TUI's message pane is terminal-ui-widgets' Transcript now (internal/tui/messages.go: an item an entry, its Markdown the entry's, its own wrapping gone). The GUI's transcript waits for #16 (a link clicked in it) and #13's desktop part (Markdown in its entries).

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

### 9. A toast over a bordered layout loses its first character

terminal-ui-widgets' `Notify`, in comms-chat-team's TUI (120 × 30: a
bordered list, a column with a bordered text area at its foot, a bordered
list at the right), draws the toast one column narrower than it measured
and without its text's first character: "@bob in #general: @ana can you
check the build?" shows as

```
╭─────────────────────────────────────╮
│ bob in #general: @ana can you check │
│ the build?                          │
╰─────────────────────────────────────╯
```

39 cells wide, the line being the 36 characters the toast's `Measure`
wrapped (its box 40), less the first; `ui.Wrap` at 35, which its `Paint`
would use at 39, gives "@bob in #general: @ana can you" / "check the
build?", so neither the measure nor the paint is what is on the screen.
Ctrl+L (everything painted again) shows the same, so it is not the
renderer's diff. The same toast over a lone label, at 120 and at 80
columns, is drawn whole and right. Seen in internal/tui/tui_test.go
(`TestTUI`, the mention's toast), against 44aadd3; not narrowed further.

Would fix it: the corner placement and the toast's arranging agreeing on
its width (the toast laid out in the width it measured, or measuring in
what the corner leaves it), and a test of a toast over bordered panes.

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

### 13. Markdown is laid out only inside widgets' own Markdown view

A chat's message pane draws many short Markdown documents, each under
its author and time, wrapped to the pane, inside the pane's own scrolling
and selection. terminal-ui-widgets lays Markdown out well (bullets,
quotes, code, links as hyperlinks), but only inside its `Markdown`
widget, a scrolling view of one document: its renderer (`mdRenderer`,
`mdLine`) is not exported. desktop-ui has no Markdown at all: its
richtext reads HTML into an editor, again a widget of its own, and the
desktop's looks bundle no italic face (richtext slants the upright one).
comms-chat-team lays Markdown out itself (internal/mdlines: the
codecs-text-markdown tree into lines of styled runs, wrapped by a width
the UI measures), drawn by the TUI as spans and by the GUI with its
fonts. Found against 6a3acec.

Would fix it: codecs-text-markdown (or a small module beside it) laying a
document out in styled lines at a width, measured by a function the
caller gives, which terminal-ui-widgets' view and any custom-painted
list could share; and a desktop-ui painter of those lines (with an
oblique face) for views that are not editors.

### 14. No web feed codec; no ISO-8859 or Windows code pages

Following a blog or a release page means reading RSS 2.0, RSS 1.0 (RDF)
and Atom: three shapes of one thing, with their dates in RFC 822 or RFC
3339 (and the variants feeds write), their text as escaped HTML, CDATA
or XHTML, and their IDs (guid, rdf:about, id) to tell entries apart.
Nothing in goframework.io reads them; comms-chat-team's bridge-feed
reads them with encoding/xml (internal/bridges/feed). Many feeds are
still in ISO-8859-1 or Windows-1252, and codecs-text-charsets has CP437
and CS0 only: bridge-feed decodes Latin-1 itself and refuses the rest.
Found against 3d9d868.

Would fix it: a codecs-text-feed reading the three into one model (and
writing them, for an app that publishes one), and codecs-text-charsets'
ISO-8859 and Windows-125x pages with a CharsetReader for encoding/xml.

### 15. Markdown cannot read a paragraph's line endings as line breaks

A chat's messages are typed a line at a time: "Deploy at 5⏎then the
smoke tests" means two lines, as Slack, Discord and GitHub's comments
show it (markdown-it's `breaks`, GitHub's "hard line breaks" in
comments). CommonMark joins the lines of a paragraph, and
codecs-text-markdown (its HTML, and its layout under terminal-ui-widgets'
Transcript) has no option to keep them. comms-chat-team marks each line
ending typed outside a code fence with two spaces before it
(internal/chatmd, `Breaks`) before every UI reads a message. Found
against c578da4.

Would fix it: an extension (say `HardBreaks`) reading a SoftBreak as a
HardBreak, which `Parse`, `HTML` and the layout take, and a Transcript
entry's Markdown with it.

### 16. desktop-ui-widgets' Transcript gives a link clicked to no one

desktop-ui-widgets' Transcript draws a span with a `Link` as a link
(underlined, the accent) but a click on it only selects its entry: there
is no `OnLink` (as desktop-ui-richtext's `OnLink`), nor a way to ask
which span is at a point. A chat's links are to follow. comms-chat-team's
GUI keeps its own transcript (internal/gui/transcript.go, which opens a
link clicked through platform.OpenURI) until it can. Found against
c578da4.

Would fix it: `Transcript.OnLink func(url string)`, run on a click on a
span with a Link (the entry not selected then), and a pointer cursor over
one; the same on terminal-ui-widgets' Transcript for terminals that
report the mouse but take no hyperlinks.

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

## Fixed

| # | Gap | Fixed in | Change |
| --- | --- | --- | --- |
| 3 | No full-text search | data-search cd6ddc7 | internal/core/search.go reads a query with `search.Parse` (from:, in:, topic:, before:, after: its Fields) and finds through `Index.Match` on migration 2's FTS5 table, described by its name: its own query parser, quoting and snippet SQL gone (193 lines to 109); TestSearch's cases, FTS5's syntax typed as text among them, as they were |
| 2 | No database module for an application's own data | data-sql 9f604dc | internal/core opens its SQLite through `datasql.Open` (WAL, busy timeout, foreign keys, one writer), writes in `db.Update` (retried when another process holds the lock; the event streams woken in `AfterCommit`), reads in `db.View`, and migrates through `db.Migrate`, a database made before taking its `user_version` as its `Baseline`; its own write lock and migration loop gone; the client daemon's cache (internal/clientd) the same |
| 5 | A command's title could not be changed with its keys | terminal-ui 9d45b27, terminal-ui-widgets d38b575 | `app.Retitle("textarea.submit", "Send")` beside its `app.Bind(…, "enter")` in internal/tui/tui.go: the key hints and the palette say "Enter Send" (checked in TestTUI) |
| 7 | Clients' WebSocket could not share the application's HTTP server | app-spec 873304e, app-plugin d2096f3, app-client-typescript cf4f72a | the client daemon mounts the web clients' `Clients.Handler()` at /clients on the page's own server (internal/webui): one origin, one port; config.json and port 7481 gone, the page's CSP `connect-src 'self'` |
| 11 | config could not read app-spec's plugin settings | app-spec 6a89d45, config-spec b371177, config-all 71de8aa | the server's `Config.Connectors` is `[]app.Plugin` (command, or dial and token, idleTimeout as text), its own Connector type gone |
