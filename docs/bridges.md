# comms-chat-team bridges

How channels are bridged to social media accounts and to other chat
networks: comms-chat-team's own model, and connectors that adapt each
platform to it. This file designs it; connectors are implemented later,
one platform at a time. Decisions it rests on are in
[design.md](design.md) (D1, D2, D4, D5, D6, D12); the platforms' APIs,
limits, costs and access rules are in
[research/social-media-bridges.md](research/social-media-bridges.md).

## 1. The rule: our model in the core, the platforms in connectors

The server daemon's core knows nothing about Facebook, X or IRC. It stores
**its own model** (channels, topics, messages, contacts, publish groups)
and talks to every platform through one **connector contract**. A
connector translates both ways: platform events into our model, our
messages into the platform's calls, formats and limits.

- No platform type, field or ID format leaks past a connector, except as
  an opaque `ExternalRef` the core stores and hands back.
- Everything durable lives in the core: ID mappings, cursors, queues,
  credentials, retries. A connector holds no state that matters after a
  restart, so it can crash, be upgraded or be replaced without losing
  anything.
- Each connector is a goframework.io plugin (D12): a separate program the
  server starts and supervises, implementing the contract, a Go interface
  in a package both import (`bridgeapi`). A broken or slow platform cannot
  take the server down.
- Whether a platform's events arrive by stream, polling, the install's own
  webhook URL, a tunnel or a relay is **deployment**, not connector code
  (section 6).

```
                         server daemon
 ┌──────────────────────────────────────────────────────────────┐
 │ core: channels, topics, messages, contacts, publish groups   │
 │       external_refs, cursors, outbound queues, credentials   │
 │                                                              │
 │ bridge host ── bridgeapi (Go interface) ──┐                  │
 │ webhook intake (HTTP) ────────────────────┤                  │
 └───────────────────────────────────────────┼──────────────────┘
                                             │ app-plugin protocol (stdin/stdout)
          ┌────────────────┬─────────────────┼────────────────┐
     bridge-bluesky   bridge-telegram   bridge-meta   ...  (one program each)
          │                │                 │
       Bluesky         Telegram        Facebook/IG/Threads
```

## 2. Two bridge modes

| Mode | Bridges | External thing → our thing | Platforms |
| --- | --- | --- | --- |
| **account** | a channel ↔ one account of ours on a platform | each post we publish → a topic; comments/replies on it → messages in that topic; each DM conversation → a topic; each mention of us elsewhere → a topic | Facebook Page, Instagram, Threads, Messenger, WhatsApp, X, LinkedIn, YouTube, TikTok, Pinterest, Reddit, Bluesky, Mastodon, Telegram (business account), email |
| **room** | a channel ↔ one external room/channel | the room's messages ↔ the channel's messages; the room's threads/forum posts ↔ topics | Discord channel, IRC channel, Slack channel, Matrix room, Telegram group, Teams channel |

A connector declares which modes it supports. A bridged channel is
**topics required** (D2) in account mode; in room mode it follows the
external room (threads optional where the room is flat, as on IRC).

## 3. Our model

What the core stores, independent of any platform. Names are the design's,
not final code.

**Bridge account.** One connection to one external account or room:
connector name, mode, display name and handle, credentials (encrypted),
settings, health (token expiry, last error), retention period, and the
channel it is bound to. A channel has at most one bridge account.

**Contact.** A person outside the org who wrote to us through a bridge.
Contacts are not members or guests: they cannot sign in, they appear as
contact cards. A contact has one or more **external identities**
`(bridge account, platform user id) → contact`, each with the handle,
display name and avatar the platform gives. Identities are merged into one
contact only by a person (an admin or agent-with-approval), never by
matching names, because platform user IDs are often scoped per app or per
page.

**Message origin.** Every message carries `origin`: `internal`, or
`(bridge account, external ref)`. Inbound messages are written by a
contact; outbound public messages are written by a member and sent *as the
account*, and the core keeps which member wrote it, for audit.

**Visibility of a message in a bridged topic.** `internal` (a note seen by
members only) or `public` (sent to the platform). Section 7 covers how the
composer chooses.

**External refs.** The mapping between our messages and the platform's
objects, and the one table most correctness rests on:

```
external_refs(bridge_account, external_id, external_parent_id, kind,
              message_id, topic_id, part_index, origin, created_at)
UNIQUE (bridge_account, external_id)
```

The unique key makes a webhook retried, a poll overlapping a stream, or an
echo of our own send a no-op. `part_index` maps one of our messages that
had to be split into several platform posts (a long text on X).

**Inbound journal.** Raw inbound payloads are written first to
`inbound_events(bridge_account, dedupe_key, received_at, payload, state)`
and processed by a worker, so intake answers the platform at once (Meta
retries, and batches up to 1,000 updates) and nothing is lost if the
processing fails.

**Cursors.** Per bridge account, the position of each source it reads (a
stream's sequence, a poll's since-token, a pull API's timestamp), stored
by the core, handed to the connector when a session opens.

**Publish group.** A group (D2) whose bridged channels are published to
together. A **post** in it is:
- one *canonical post*: our markdown and media;
- a *variant* per channel: text override, media selection, first comment,
  platform options (YouTube title, Reddit subreddit, Pinterest board,
  TikTok privacy);
- a *status* per channel: draft, awaiting approval, scheduled, publishing,
  published (external ref, link), failed (error).

Publishing creates the post's topic in every channel of the group, so each
network's comments land in that network's own topic, and the post's
status shows in each.

**Outbound queue.** One per bridge account, a job table in the database
(lease column on SQLite, `FOR UPDATE SKIP LOCKED` on Postgres): sends,
replies, edits, deletes, scheduled posts. Each job has a transaction ID,
attempts, next-attempt time and a dead-letter state shown in the topic.

## 4. The connector contract (`bridgeapi`)

A connector is opened once per bridge account, as a plugin session
(app-plugin's `Sessions`): the core opens a session with the account's
settings, credentials and stored cursors; the session's calls go to that
account's connection.

```go
package bridgeapi

// What every connector program offers.
type Connector interface {
	// Describes the platform: modes, limits and what it can do.
	Capabilities(ctx context.Context) (Capabilities, error)
	// Starts an OAuth or credentials flow for a new account; the core
	// serves the callback URL and passes the result to Complete.
	BeginAuth(ctx context.Context, req AuthRequest) (AuthStep, error)
	CompleteAuth(ctx context.Context, req AuthCallback) (Credentials, AccountInfo, error)
}

// One bridge account's connection: a session opened with SessionParams
// (settings, credentials, cursors).
type Account interface {
	// Inbound, pulled by the core: a batch of events after the cursor,
	// waiting up to the deadline for one (long-poll). The core stores the
	// returned cursor only after the batch is in inbound_events, so a
	// crash anywhere replays rather than loses.
	Next(ctx context.Context, after Cursor) (Batch, error)

	// Outbound. txn is the core's transaction ID, for echo matching.
	Publish(ctx context.Context, post PostVariant, txn TxnID) ([]ExternalRef, error)
	Reply(ctx context.Context, parent ExternalRef, msg OutMessage, txn TxnID) ([]ExternalRef, error)

	// After an ambiguous failure (a timeout with no answer): did the send
	// with this txn and content happen? Platforms rarely take idempotency
	// keys, so the core asks before it retries.
	Find(ctx context.Context, probe SendProbe) (ExternalRef, bool, error)

	// Credentials refreshed by the connector, for the core to store.
	Refresh(ctx context.Context) (Credentials, error)
}

// Optional, offered by connectors that can (the core checks Capabilities):
type Editor interface{ Edit(ctx context.Context, ref ExternalRef, msg OutMessage) error }
type Deleter interface{ Delete(ctx context.Context, ref ExternalRef) error }
type Moderator interface{ Hide(ctx context.Context, ref ExternalRef, hidden bool) error }
type DirectMessenger interface {
	SendDM(ctx context.Context, conv ExternalRef, msg OutMessage, txn TxnID) ([]ExternalRef, error)
}
type ReplyWindows interface { // Meta's 24-hour / 7-day human agent, WhatsApp
	Window(ctx context.Context, conv ExternalRef) (Window, error)
}
type Templates interface { // WhatsApp
	List(ctx context.Context) ([]Template, error)
	SendTemplate(ctx context.Context, conv ExternalRef, t TemplateCall, txn TxnID) (ExternalRef, error)
}
type WebhookReader interface { // platforms that push
	Verify(ctx context.Context, req WebhookRequest) error         // signature, challenge
	Parse(ctx context.Context, req WebhookRequest) (Batch, error) // the same events Next gives
}
type Backfiller interface {
	Backfill(ctx context.Context, since time.Time) (Batch, error)
}
```

**Why inbound is pulled (`Next`) and not pushed as plugin events.**
goframework.io's plugin events are fire-and-forget, with a bounded queue
and nothing kept for a peer that is down (goframework-gaps.md #1, the retired
file's last version at dd24360).
A call the core makes, answered with a batch and a cursor, gives
back-pressure and makes the core the owner of what was received. A
connector with a live stream (Bluesky Jetstream, Mastodon streaming, the
Discord gateway, IRC, Telegram long-poll) keeps it open and answers `Next`
from its buffer.

**What crosses the contract** is our model, never the platform's:

- `InboundEvent`: kind (post, comment, reply, DM, mention, edit, delete,
  reaction, room message), the external ref and its parent, the author's
  external identity (id, handle, name, avatar URL), text as **our
  markdown**, attachments (URL or bytes, type, size, alt text), time, and
  whether it is an echo of our own send (with the txn when the platform
  gives it).
- `OutMessage` / `PostVariant`: our markdown AST, attachments from the
  blob store (as bytes or a time-limited public URL, section 8), mentions
  as contacts' external identities, and the variant's platform options.
- `Capabilities`: modes; text limits and the counting rule (characters,
  graphemes, bytes; how links count); media types, sizes, durations,
  counts; whether text-only posts are allowed; edit/delete/hide/DM/
  threads/reactions support; reply windows; how events arrive (stream,
  poll, webhook); cost per action where the platform charges (X, WhatsApp);
  rate and daily limits.

The core uses `Capabilities` for everything platform-shaped that is not a
call: the composer's preflight, splitting, queue budgets and cost warnings.

## 5. Loops and duplicates

Three layers, all in the core:

1. **Register before sending.** The job's txn is written before the call;
   when the platform echoes our send back (Meta's `is_echo`, IRCv3
   `echo-message`, X's event for the account's own post, the stream
   showing our own post), the echo matches the pending row through the txn
   or `external_refs`, not a new message.
2. **Origin.** A message is never sent to the bridge account it came from.
3. **Fan-out only from the canonical post.** A publish group publishes
   from the internal post; a comment on Instagram never reposts to
   Bluesky. Room mirrors relay only between explicitly paired ends.

## 6. How events arrive: intake transports

Per bridge account, configured, not coded in the connector:

| Transport | How | For |
| --- | --- | --- |
| stream | the connector holds an outbound connection | Bluesky, Mastodon, Discord, IRC, Telegram, Slack Socket Mode, X's Activity stream |
| poll | the connector polls with the core's cursor | YouTube, Bluesky notifications/DMs, every webhook platform as a fallback |
| webhook | the server's own public HTTPS (networking-acme) receives it, calls the connector's `Verify`/`Parse` | Meta, LinkedIn, X webhooks, Teams |
| tunnel | as webhook, reached through a tunnel or reverse proxy in front of an install behind NAT | the same |
| relay | a separate relay service receives webhooks and runs OAuth for many installs, which connect to it outbound; it forwards raw payloads to the server's intake | Tier 4 platforms (LinkedIn, TikTok, Pinterest, Reddit, Teams), one-click Meta |

Because `Parse` is the same whichever way the payload came, the relay is
only one more transport. **Not built now**: whether to run one is decided
before Tier 4 platforms (research report, decision 1).

## 7. Composing in a bridged topic

- **Per-channel default mode**: a support channel defaults to *internal
  note*, a marketing channel can default to *public*. The admin sets it.
- **Never switches by itself**: new inbound activity does not change the
  mode (Intercom's failure).
- **Public is visibly different**: the platform's icon, the account
  ("Reply publicly as @brand on Instagram"), a counter by the platform's
  rule, a distinct colour; public messages carry a banner in the topic.
- **Permission per bridge account** to post publicly; optional approval
  for public replies, through the same approval flow as posts.
- **Undo window** (5–10 s) held in the outbound queue, since platform
  deletes are not always possible.
- **Collision**: "Ana is replying publicly" shown to others in the topic.
- **Lint**: warn on @mentions of internal members and links to internal
  hosts in a public reply.
- **Agents (D4) draft, people approve.** An agent's public reply goes to
  approval; an admin may allow auto-send per channel where the platform's
  rules permit (X and Messenger restrict automated replies). Agents may
  always write internal notes.
- **Preflight** before queuing, from `Capabilities`: length by the
  platform's counting rule, media required or refused, sizes and
  durations, reply window closed, and cost (an X post with a link).
- **Refusals** a platform gives (X's reply rule: only to accounts that
  mentioned us) show in the topic with a link to answer on the platform.

## 8. Formatting and media

- Text is stored as **our markdown** (CommonMark + GFM,
  codecs-text-markdown). Each connector renders it for its platform:
  sanitised HTML for Mastodon, facets with byte offsets for Bluesky,
  Discord's and Slack's own markdown, plain text for X, Threads,
  Instagram and LinkedIn. Inbound, each connector converts the platform's
  format back into our markdown.
- Mentions resolve through contacts' external identities per platform.
- Media comes from the blob store (vfs). Instagram, Threads, Facebook
  photos and TikTok pull media from a public URL, which an install behind
  NAT has not got: the connector asks the core for "a public URL valid for
  N minutes", which the S3 blob store gives as a presigned URL; on local
  disk the account needs a public intake (webhook/tunnel) or the post is
  refused at preflight.

## 9. Credentials, deletion, retention

- Credentials sealed at rest (built 2026-11-15: AES-256-GCM under the
  server's `secretsKeyFile`, their own HKDF purpose, each bound to its
  bridge's ID; plain ones sealed at the server's start) and write-only
  from clients (a client sees the keys set, never the values; pointing
  kept credentials at other settings wants a re-authentication, as new
  credentials do). Refreshed by the connector's `Refresh` and stored by
  the core (not yet: next step 5 in handover.md); a health panel per
  bridge account (built: `chatapi.Bridge`'s state, last error, failures
  in a row, last read, sends waiting and failed).
- Platform deletes (a comment deleted on LinkedIn, a post on Threads, a
  Telegram business message) become **tombstones**; the deletion event
  carries no content (D6).
- Retention per bridge account; data deletion requests act on a contact
  across all its identities; Meta apps get the deauthorisation and
  data-deletion callbacks the platform requires.
- Bridged channels are never end-to-end encrypted (D6).

## 10. Order of work

*Status 2026-11-15 (the API round):* bridges are managed from clients
(chatapi's Connectors, Bridges, AddBridge, UpdateBridge, RemoveBridge,
PauseBridge, RetryBridge, TestBridge, Begin/FinishBridgeAuthorize) and
from the server's command line (`bridge edit|pause|resume|retry|remove`).
`bridgeapi` 0.2.0 adds `Connector.Form`, outside any session: the form a
connector describes itself with (fields, credentials among them,
advanced ones, OAuth, read-only); one too old to answer is listed
without a form. The host stops a bridge paused or removed and starts
again one an admin changed (its `updated`), at once on `Refresh` and at
each poll. Mastodon's OAuth runs from a client: `mastodon.Begin` (the app
registered for the client's loopback redirect) and `Complete` (the code
exchanged on the server).

*Status 2026-11-03:* the first part is built: the model (schema migration
6: bridge accounts, external refs, contacts, the outbound queue),
`bridgeapi` (Account in sessions; Next, Publish, Reply, Describe), the
bridges' host in the server daemon (a session per account through
goframework.io's plugin host, reading into the org with the cursor kept,
sending with backoff), echo matching, the platform's edits and deletes,
the composer's internal/public mode in the three UIs, and `bridge-fake`
(a platform that is a folder), tested compiled in, as its program, and
through the real binaries. Not yet: room mode, publish groups (post once,
publish everywhere), the composer's preflight from Capabilities, approval
of agents' public replies, the undo window, webhook intake, credentials'
encryption, retention and deletion callbacks.

*Status, later on 2026-11-03:* agents' public replies wait for a
person's approval (`Server.Approve`), and the first real connector is
built: `bridge-bluesky` (internal/bridges/bluesky), polling the account's
notifications (replies, mentions, quotes), its own posts and its
conversations' log (through the PDS's chat proxy), publishing posts,
replies in the topic's post's thread and direct messages, with link,
mention and tag facets by bytes. Tested against a fake PDS, alone and
through the server's bridge host; not yet against bsky.social itself.
Not yet: images, deletes read back (notifications do not tell them),
Jetstream instead of polling.

Then `bridge-mastodon` (internal/bridges/mastodon), any server speaking
Mastodon's API: the account's mentions (replies in its posts' threads,
mentions elsewhere, private threads) and its own posts, paged with
`min_id`; posts, replies (mentioning who they answer) and direct replies
sent once each through `Idempotency-Key`; HTML read as text. Tested
against a fake server. Not yet: edits and deletes read back, streaming.

Then `bridge-feed` (internal/bridges/feed), the room-less, read-only
end: an RSS 2.0, RSS 1.0 or Atom feed, an entry a topic, polled with
the ETag and Last-Modified the cursor keeps (and the entries read, as
feeds keep no order). Tested against a fake server, alone and through
the bridge host.

Now: the model (section 3), `bridgeapi` (section 4), the bridge host in
the server, intake (stream, poll, webhook), the outbound queue, the
composer modes and preflight, publish groups, and a **fake connector**
(`bridge-fake`) that plays every capability, so all of it is built and
tested before any real platform.

Later, one connector at a time, in the research report's tiers:
1. Bluesky (the reference: posts, reply trees, mentions, DMs), then
   Mastodon, Telegram, Discord (room), IRC (room), email, RSS.
2. X and YouTube on the business's own keys; Slack and Matrix (room);
   Nostr.
3. Meta (Facebook Pages, Instagram, Threads, Messenger) on the business's
   own Meta app, with webhook or tunnel intake and polling fallback;
   WhatsApp only if asked for.
4. LinkedIn, TikTok, Pinterest, Reddit, Teams: only with a relay (section
   6), decided then.
