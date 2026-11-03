# goframework.io gaps found building comms-chat-team

Gaps and rough edges in goframework.io hit while building this team chat
application (server daemon, client daemon, terminal UI, desktop UI, web
UI), for the framework's maintainers. Each entry says where it was
verified and what would fix it. New findings are appended under **Open**
as they turn up; numbers are never reused, so a number always means the
same gap.

comms-chat-team builds against the local goframework.io workspace at
`~/go/src/goframework.io`, last checked at **44aadd3** (2026-11-02).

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

### 2. No database module for an application's own data

No module opens, migrates or queries a database. etl.md plans `etl-sql`
(PostgreSQL, MySQL/MariaDB, SQLite) as a pipeline's source and sink, not as
an application's store.

comms-chat-team keeps its org (messages, channels, members, read state) in
SQLite now and PostgreSQL later (design D3), and would take
`modernc.org/sqlite` and write migrations, transactions-with-retry for
`SQLITE_BUSY`, and a dialect seam itself.

Would fix it: a data module (say `data-sql`) over `database/sql`: opening
SQLite (pure Go, no cgo) and PostgreSQL by URL with good defaults (WAL,
busy timeout, foreign keys on), versioned migrations embedded in the
binary, transactions with retry, and the dialect differences an
application meets (placeholders, upsert, `RETURNING`). etl-sql could sit
on it.

### 3. No full-text search

Nothing indexes or searches text. comms-chat-team searches messages with
operators (`from:`, `in:`, `has:`, `before:`) and per-user permission
filters (design, research report › search); the plan is SQLite FTS5, then
PostgreSQL's tsvector.

Would fix it: a search module with one contract and backends: SQLite FTS5
and PostgreSQL tsvector first (they live in the database the application
already has, so permission filters are SQL joins), a query parser for
`field:value` operators, quoting of user input (FTS5 syntax injection),
highlighting, and a note on CJK (trigram).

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

## Fixed

| # | Gap | Fixed in | Change |
| --- | --- | --- | --- |
