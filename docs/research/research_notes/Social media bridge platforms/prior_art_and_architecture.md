# Social media bridge platforms: prior art and architecture

Research date: 2026-11-03. Tool budget was limited (about 16 searches and fetches), so some areas are thin. Items under "Inferences" that say "(background knowledge)" come from the researcher's prior knowledge and were NOT re-checked against a source in this session. Treat them as leads to verify.

## Q1. Social media management and unified inbox products (Hootsuite, Buffer, Sprout, Agorapulse, Later, Sendible, Meta Business Suite) and OSS alternatives (Postiz, Mixpost, Socioboard)

### Takeaway
Commercial suites combine three things: a composer/scheduler with approvals and a calendar, a unified inbox for comments, mentions and DMs with assignment, labels and saved replies, and analytics. On the open-source side, Postiz (AGPL-3.0) is the most complete publish-everywhere scheduler but has no documented engagement inbox. Mixpost Lite is MIT but deliberately limited compared with its paid Pro edition. None of the OSS schedulers does what this feature needs: two-way threads.

### Cited Findings
- Sprout Social's Smart Inbox pulls DMs, mentions and comments from all connected platforms into one unified inbox. Buffer's Community inbox handles comments but does not track DMs and mentions. — [Buffer vs Sprout (Buffer, 2026)](https://buffer.com/resources/buffer-vs-sprout-social/); [Sprout features](https://sproutsocial.com/features)
- Sources conflict on which Sprout plan includes Smart Inbox. Sprout says "included in all plans"; Buffer's comparison says Standard and up. — [Sprout features](https://sproutsocial.com/features); contradicted by [Buffer](https://buffer.com/resources/buffer-vs-sprout-social/)
- Buffer's pricing is per connected channel; Sprout's is per user seat. A third-party review rates Buffer stronger on per-post customisation. — [Buffer vs Sprout (Buffer)](https://buffer.com/resources/buffer-vs-sprout-social/); [socialbee](https://socialbee.com/blog/buffer-vs-sprout-social/)
- Agorapulse's inbox has message assignment, saved replies and conversation labels, and higher tiers add post and inbox assignments. — [socialrails comparison](https://socialrails.com/blog/sprout-social-vs-agorapulse); [thewearify](https://thewearify.com/agorapulse-vs-sprout-social/)
- Sprout has "workflows" for multi-step approvals. Agorapulse's own blog, a competitor source, claims Sprout needs a predefined workflow for every request, so ad hoc approval is not possible, while Agorapulse allows flexible internal or external approval on any post. — [Agorapulse blog](https://www.agorapulse.com/blog/agorapulse-vs-sprout-social/); [statusbrew](https://statusbrew.com/insights/sprout-social-vs-agorapulse)
- Sources disagree on which Agorapulse tier includes multi-step approval (Custom/enterprise vs Advanced at $149/user/month). — [socialrails](https://socialrails.com/blog/sprout-social-vs-agorapulse); [thegtmdirectory](https://thegtmdirectory.com/compare/agorapulse-vs-sprout-social)
- **Postiz** (gitroomhq/postiz-app):
  - Licence: AGPL-3.0. The self-hosted and hosted editions currently have no feature difference.
  - Platforms: Instagram, YouTube, Dribbble, LinkedIn, Reddit, TikTok, Facebook, Pinterest, Threads, X, Slack, Discord, Mastodon, Bluesky.
  - Features: calendar views, cross-posting, repeated posts, post comments and delays, "sets", signatures, team collaboration and comments, RSS auto-post, customer groups, AI copilot, public API with webhooks.
  - Stack: Next.js, NestJS, Prisma/PostgreSQL, Temporal for job orchestration, Redis.
  - The README does not mention approvals, an engagement inbox, or per-network variants.
  — [GitHub README](https://github.com/gitroomhq/postiz-app); [SourcePulse](https://www.sourcepulse.org/projects/1649676)
- **Mixpost**:
  - Licence: Lite is MIT. The repo describes itself as "the lite version of Mixpost Pro", a commercial product, and keeps Lite features separate from Pro.
  - It is a Laravel package (PHP ^8.2, Laravel 10.47–12 per Packagist).
  - A competitor blog (Blotato) says Lite supports only Facebook Pages, X and Mastodon, and that Instagram, the API and the MCP server are Pro-only. Pricing per that blog: Pro $299 one-time, Enterprise $1,199 one-time.
  — [Packagist](https://packagist.org/packages/inovector/mixpost); [openapps.pro](https://openapps.pro/apps/mixpost); [Blotato (competitor)](https://www.blotato.com/blog/mixpost-vs-postiz)

### Inferences
- Pattern to copy, (background knowledge): the "one post, tailored variants" model used by Buffer, Hootsuite, Sprout, Postiz and Mixpost. A canonical post holds the shared body and media, plus per-network overrides (text, media selection, first comment, platform options such as YouTube title or Pinterest board), each checked live against that network's limits. Mixpost calls these "versions"; Postiz lets you edit content per provider. Map this to a "publish group" of bridged channels, with a per-channel variant row and a per-channel publish status (scheduled, publishing, published with external ID, failed with error).
- Approvals, (background knowledge): the common states are draft, then needs approval, then approved/scheduled, then published, with rejection comments. Approvers can be internal or external (a client link without a seat). The Sprout vs Agorapulse debate suggests supporting ad hoc approval (pick an approver per post) as well as rules-based workflows.
- The unified inbox in these suites is mostly per-item: each comment, mention or DM is a row with status, assignee and tags, grouped by post or by DM conversation. Support desks (Q2) are per-conversation. For a chat app, "post becomes a thread" naturally gives the per-conversation model for comments, and "DM becomes a thread per contact" matches Chatwoot.
- Licence implication for a Go server: Postiz is AGPL and TypeScript, so read it for platform-quirk knowledge but do not copy code unless the product is AGPL. Mixpost Lite (MIT, PHP) is safe to borrow ideas and snippets from, with attribution.

### Gaps
- No primary help-centre sources were fetched for Hootsuite, Later, Sendible or Meta Business Suite (inbox model, saved replies, analytics). Socioboard status and licence were not checked (background knowledge: GPL-3.0 and largely dormant; unverified).
- Postiz latest release and version were not visible on the page fetched.
- No primary source was found on Sprout's per-message vs per-conversation inbox views.

## Q2. Omnichannel support inboxes (Chatwoot, Zammad, Front, Zendesk, Intercom, Freshdesk)

### Takeaway
Chatwoot's model is the clearest one to copy, and it is MIT-licensed:
- Account owns Inboxes. Each inbox is one connected channel instance.
- A Contact is linked to an Inbox through a ContactInbox, which stores the channel-specific `source_id`.
- Conversations belong to (inbox, contact, contact_inbox). Messages carry type and private flags.
- Inbound webhooks resolve `source_id` to a ContactInbox. If none exists, a new contact and contact_inbox are created. Cross-channel identity is unified later by an explicit contact merge.

### Cited Findings
- Chatwoot is "Released under the MIT License". Its channels are website live chat, email, Facebook, Instagram, Twitter, WhatsApp, Telegram, Line, SMS and more. The stack is Rails, Vue/Vite and Action Cable. The repo has an `enterprise` folder whose licence was not stated on the page (background knowledge: it is under a separate proprietary licence; verify before reuse). — [GitHub](https://github.com/chatwoot/chatwoot)
- A ContactInbox connects a contact to an inbox with a `source_id`. The `source_id` is channel-specific: the identifier hash for the web widget, twitter_id for Twitter, the email address for email, the phone number for Twilio. A contact can have conversations in several inboxes through these records. — [Chatwoot wiki: Building on top of Chatwoot](https://www.github.com/chatwoot/chatwoot/wiki/Building-on-Top-of-Chatwoot:-Importing-Existing-Contacts-and-Creating-Conversations)
- When an external conversation comes in, it is mapped to the contact whose contact inbox has that source_id. If none exists, the system creates a new contact inbox and contact. — [Chatwoot wiki](https://www.github.com/chatwoot/chatwoot/wiki/Building-on-Top-of-Chatwoot:-Importing-Existing-Contacts-and-Creating-Conversations)
- API endpoints:
  - `POST /api/v1/accounts/{account_id}/contacts/{id}/contact_inboxes` requires `inbox_id`; `source_id` is optional.
  - Creating a conversation requires `source_id`.
  - API-channel inboxes can push sent, delivered and read message statuses.
  - Merge Contacts keeps the base contact and deletes the mergee.
  — [Create contact inbox](https://developers.chatwoot.com/api-reference/contacts/create-contact-inbox.md); [Create conversation](https://developers.chatwoot.com/api-reference/conversations/create-new-conversation.md); [Update message status](https://developers.chatwoot.com/api-reference/messages/update-message-status.md); [Merge contacts](https://developers.chatwoot.com/api-reference/contacts/merge-contacts.md); [docs index](https://developers.chatwoot.com/llms.txt)
- Chatwoot has account-level outbound webhook subscriptions (list, add, update and delete webhook endpoints). — [docs index](https://developers.chatwoot.com/llms.txt)
- Front: comments are strictly internal, and a reply is an outbound message that reaches the customer. Front has real-time collision detection: you see when a teammate is replying, and draft content is shared live. — [Front help: collision detection](https://help.front.com/en/articles/2403)

### Inferences
- Map this to the chat app as follows:
  - **BridgeAccount**: a connected credential, for example a Facebook Page or an X account. This is Chatwoot's Inbox/Channel.
  - **ExternalIdentity**: (bridge account, platform user ID). This is ContactInbox/source_id.
  - **Contact**: the merged person.
  - **Thread**: one per published post (comments), plus one per DM conversation.
  - **Message**: carries visibility = public_reply | internal_note.
- Make merging explicit and auditable, as Chatwoot does (base contact survives). Avoid auto-merge on weak signals such as display name, since platform IDs are scoped per app or per page.
- Chatwoot features to copy, (background knowledge): conversation status (open/pending/resolved/snoozed), assignee plus team, labels, canned responses, SLA policies (an enterprise feature in Chatwoot), and the "API channel". The API channel is a generic inbox where an external service posts inbound messages and receives outbound ones by webhook. It is effectively a connector SDK and worth mirroring as a "custom bridge" type.
- The Chatwoot inbound flow, (background knowledge): platform webhook controller, then a background job (Sidekiq), then a channel-specific "message builder" that finds or creates the contact_inbox, conversation and message. Outbound goes through a per-channel "send on channel" service on message create, which stores the platform message ID in `source_id` on the message. Accepting fast and processing asynchronously is the pattern to copy.

### Gaps
- No sources fetched for Zammad, Zendesk messaging (Sunshine Conversations), Intercom or Freshdesk identity merging or SLA models.
- Chatwoot's exact Rails schema (columns, indexes) and its webhook job pipeline were not verified from source code in this session.

## Q3. Chat bridges (matterbridge, mautrix, Heisenbridge, Slack shared channels)

### Takeaway
- matterbridge (Apache-2.0, Go) has the simple "gateway = set of (account, channel) inout pairs" relay model. Upstream is effectively stalled. A community fork, matterbridge-org, is now the active line.
- mautrix bridgev2 (Go, MPL-2.0 library) is the most sophisticated reference design: a NetworkConnector/NetworkAPI interface with optional capability interfaces, Portals, Ghosts, UserLogins, typed RemoteEvents, a remote ID to local event table, transaction-ID echo matching, and backfill queues.

### Cited Findings
- **matterbridge upstream**:
  - Protocols: Discord, Gitter, Harmony, IRC, Keybase, Matrix, Mattermost, MS Teams, Mumble, Nextcloud Talk, Rocket.Chat, Slack, ssh-chat, Telegram, Twitch, VK, WhatsApp, XMPP, Zulip. Steam is no longer supported.
  - The WhatsApp multidevice bridge depends on a GPL3 library, so it is not in distributed binaries.
  - Licence: Apache-2.0. Latest stable release: v1.26.0. At fetch time: 296 open issues and 45 open PRs.
  - Config model: `[[gateway]]` blocks containing `[[gateway.inout]]` (account, channel) entries.
  - Features: edits and deletes, threading "when possible", attachments, username/avatar spoofing, REST API.
  - A build with all bridges needs about 3 GB of RAM; the `nomsteams` tag cuts that to about 0.5 GB.
  — [GitHub 42wim/matterbridge](https://github.com/42wim/matterbridge)
- Upstream's last push was recorded as 2024-12-12. A Wikimedia task describes matterbridge-org as a "friendly fork" started because 42wim "seems to have gotten busy". — [ecosyste.ms](https://awesome.ecosyste.ms/projects/github.com%2F42wim%2Fmatterbridge); [Wikimedia Phabricator T415313](https://phabricator.wikimedia.org/T415313)
- **matterbridge-org fork**:
  - It exists because "there is not a lot of activity upstream and lots of bugfixes were not merged".
  - It removed about 100 MB of vendored code and requires Go 1.26. The `whatsappmulti` bridge is in official builds; legacy whatsapp is deprecated as broken.
  - At fetch time: 52 open issues and 18 open PRs. No release tags were visible.
  — [GitHub matterbridge-org](https://github.com/matterbridge-org/matterbridge); [Phabricator](https://phabricator.wikimedia.org/T415313)
- **mautrix bridgev2** (`maunium.net/go/mautrix/bridgev2`, v0.32.0, MPL-2.0):
  - Core types: NetworkConnector and NetworkAPI, with optional capability interfaces (EditHandlingNetworkAPI, ReactionHandlingNetworkAPI, BackfillingNetworkAPI, ReadReceiptHandlingNetworkAPI), plus Portal (with an event loop), Ghost (remote user), UserLogin (an authenticated remote account) and `networkid.MessageID`/`PortalKey`.
  - RemoteEvent types: RemoteMessage, RemoteEdit, RemoteReaction, RemoteMessageRemove, RemoteReadReceipt, RemoteTyping, queued with QueueRemoteEvent.
  - Echo handling: TransactionIDGeneratingNetwork, RemoteEchoHandler, RemoteMessageWithTransactionID, plus pending-message tracking with a timeout loop.
  - Backfill: a queue (RunBackfillQueue), forward, backward and thread backfill.
  - The architecture here is inferred from API names; pkg.go.dev gives no narrative.
  — [pkg.go.dev bridgev2](https://pkg.go.dev/maunium.net/go/mautrix/bridgev2)
- Double puppeting makes messages you send from native clients appear from your real Matrix account rather than a ghost. The automatic method uses an appservice `as_token`. Older methods were "completely removed in the megabridge rewrites". — [mautrix docs: double puppeting](https://docs.mau.fi/bridges/general/double-puppeting.html)

### Inferences
- matterbridge is a poor dependency for this product:
  - Its upstream is stalled.
  - It is a stateless relay with only a short in-memory message-ID cache for edits (background knowledge), so mappings are lost on restart.
  - It targets chat-to-chat, not social posts, comments and DMs.
  - It is Apache-2.0, so its per-protocol client code can legally be read and reused with notice.
- mautrix bridgev2 is the model to imitate for the connector interface:
  - A small required interface (connect, send message, get chat info).
  - Optional capability interfaces discovered by type assertion (edit, delete, react, backfill, read receipts).
  - A per-portal serialised event loop for ordering.
  - Persisted (network message ID, part) to local message mapping.
  - Echo suppression: local sends register a pending transaction ID, and the inbound echo carrying that ID (or a matching platform ID) is reconciled rather than duplicated.
- MPL-2.0 is file-level copyleft. Using mautrix-go as a library is fine in a proprietary or MIT codebase, but modified MPL files must stay MPL. Most concrete mautrix bridges (mautrix-whatsapp, -telegram, -signal, -meta, and others) are AGPL-3.0 (background knowledge; verify), so do not copy their code.
- Comparing the two models:
  - "Ghost user per remote account" corresponds to rendering external commenters as pseudo-users or contact cards in the thread.
  - "Double puppeting" corresponds to staff replying as the brand account. The chat app must record which staff member authored each public reply for audit, even though the platform shows only the brand.
- Heisenbridge (IRC to Matrix, MIT, Python; background knowledge) and Slack Connect shared channels were not researched. Slack Connect is a useful UX contrast: both sides see one shared channel with org badges on each user. That is the kind of clear "who can see this" marking to copy.

### Gaps
- No 2026 release date was confirmed for upstream matterbridge or for the fork.
- Exact mautrix bridgev2 database schema (message table columns) and the licences of individual mautrix bridges were not verified.
- Heisenbridge and Slack shared channels were not researched.

## Q4. Architecture patterns (connectors, ID mapping, edits/deletes, loops, idempotency, retries, webhook ingress behind NAT, credentials, formatting, compliance)

### Takeaway
The proven shape has these parts:
- A connector interface with capability flags.
- A durable external-ID mapping table keyed by (connector, account, external ID).
- An inbound pipeline that verifies the signature, persists raw events idempotently, and processes them asynchronously.
- An outbound per-account rate-limited job queue with retries.
- Echo suppression via pending transaction IDs.
- Platform compliance endpoints (Meta's deauthorize and data-deletion callbacks are required).

Webhook ingress for self-hosted servers behind NAT is the hardest operational problem, and no source on it was gathered in this session.

### Cited Findings
- Meta Instagram app setup: you add a Deauthorization callback URL and a Data deletion request URL under Business login settings. Messaging webhooks are configured separately with a Callback URL and a Verify token. Apps that access data they do not own or manage require App Review. — [Meta: Instagram use case](https://developers.facebook.com/documentation/development/create-an-app/instagram-use-case.md); [Meta: create an Instagram app](https://developers.facebook.com/docs/instagram-platform/create-an-instagram-app)
- Third-party guides (unverified against Meta's docs) say the data-deletion callback receives a signed request with an app-scoped user ID and must reply with JSON containing a status `url` and a `confirmation_code`. A public instructions page is an alternative to a callback. — [singhamandeep.com](https://singhamandeep.com/meta-data-deletion-callback-url-setup-fix/)
- Postiz uses Temporal for job orchestration of scheduled publishing. — [SourcePulse](https://www.sourcepulse.org/projects/1649676); [GitHub](https://github.com/gitroomhq/postiz-app)
- mautrix tracks pending outgoing messages with a timeout loop and matches remote echoes by transaction ID. — [pkg.go.dev bridgev2](https://pkg.go.dev/maunium.net/go/mautrix/bridgev2)
- Chatwoot API-channel inboxes accept external delivery and read status updates per message. — [Chatwoot update message status](https://developers.chatwoot.com/api-reference/messages/update-message-status.md)

### Inferences
These are all design recommendations, mostly from background knowledge. Verify platform specifics.

- **Connector interface (Go)**:
  - Required methods: `Info()` (capabilities, limits: max chars, media types and sizes, supports edit/delete/threads/DM), `Connect(ctx, creds)`, `Publish(ctx, Post) (ExternalRef, error)`, `Reply(ctx, parentRef, Msg)`, `HandleWebhook(r) ([]InboundEvent, error)`, and optionally `Poll(ctx, cursor)`.
  - Optional interfaces: `Editor`, `Deleter`, `Reactor`, `Backfiller`, discovered by type assertion as in mautrix.
  - Keep connectors stateless; all state belongs to the core.
- **ID mapping table**: `external_refs(connector, bridge_account_id, external_id, external_parent_id, kind[post|comment|dm|message], internal_message_id, internal_thread_id, part_index, created_at)`, with a UNIQUE constraint on (connector, bridge_account_id, external_id). This one constraint gives inbound idempotency, because webhook retries and poll overlaps become no-ops, and lets edits and deletes find their target.
- **Inbound pipeline**: verify the signature (Meta uses `X-Hub-Signature-256` HMAC; X uses CRC challenge plus signature), write the raw payload to an `inbound_events` table with a dedupe key, return 200 fast, then process in a worker. This mirrors Chatwoot's controller-to-job split.
- **Loop prevention**: there are three layers.
  1. Mark messages the bridge itself created, with origin = connector:account.
  2. Register a pending transaction or idempotency key before calling the platform API. When the webhook echo arrives (Meta sends `is_echo` for page-sent messages), match it to the pending row instead of creating a new message.
  3. Never relay a message back to its origin connector. In publish groups, fan out only from the internal canonical post, never from one external network to another, unless explicitly configured.
- **Edits and deletes**: propagate only when the capability exists. X allows edits only briefly and only for paid tiers, Instagram comments cannot be edited, Facebook posts can be. Otherwise show a "not propagated to X" badge. Inbound deletes should soft-delete (tombstone) the message and keep an audit copy only where the platform terms allow it; Meta and X terms generally require honouring deletions.
- **Outbound queue**: use one queue per (connector, bridge account) with a token bucket set to the platform limits. Honour `Retry-After` and `x-rate-limit-reset` headers. Use exponential backoff with jitter, a dead-letter state shown in the UI, and an idempotency key per publish attempt so a retry after a timeout does not double-post. Most social APIs lack idempotency keys, so check the timeline or "recent posts" before retrying an ambiguous failure. Temporal (as in Postiz) is overkill for a single Go binary; a Postgres-backed job table (`SELECT ... FOR UPDATE SKIP LOCKED`, as in River) is the typical Go choice.
- **Webhook ingress behind NAT**, ranked:
  1. A vendor-operated relay (as Mattermost, Rocket.Chat and Home Assistant Cloud do). One public endpoint owns the platform app registrations and webhook subscriptions and forwards signed events to customer servers over an outbound WebSocket or long-poll. This also solves the bigger problem: Meta, X, TikTok and LinkedIn app review is per app, so most self-hosters cannot get their own approved app. A vendor app plus relay is how this works in practice. The trade-off is that the vendor relay sees the data, so offer end-to-end encryption of the payload to the customer key where possible.
  2. Cloudflare Tunnel, Tailscale Funnel or ngrok for operators who bring their own apps.
  3. A polling fallback per connector (Mastodon and Bluesky need no webhooks: Mastodon has a streaming API, Bluesky has firehose/Jetstream or notifications polling; Telegram supports `getUpdates` long-polling). Store poll cursors per bridge account.
- **Credentials**: OAuth tokens encrypted at rest with envelope encryption (a per-install KEK from an env var or KMS, a per-row DEK). Proactive refresh (Meta long-lived tokens expire after about 60 days; LinkedIn tokens expire too). Surface "reconnect needed" health per bridge account, and keep scopes minimal per connector.
- **Formatting**: the internal format is Markdown/AST, rendered per connector:
  - plain text with Unicode for X, Threads, Instagram and LinkedIn (LinkedIn has its own "little text" escape rules), Mastodon HTML, and Bluesky rich-text facets (byte offsets) for links, mentions and hashtags;
  - counting by each platform's own rule (X weighted chars with URLs counted as 23; Bluesky graphemes, 300 max);
  - mentions resolved per network (a Contact may have different handles on each network);
  - link previews (the platform scrapes OG tags, except Bluesky, where the client must build the embed card);
  - media transcoding with ffmpeg to each platform's codec, size, aspect and duration limits, validated in the composer before scheduling.
- **Compliance**: implement Meta deauthorize and data-deletion callbacks (needed for App Review), X/Twitter compliance (deleted tweets must be removed), GDPR data subject requests that act on the merged Contact across all ExternalIdentities, and retention policies per bridge account.

### Gaps
- No primary sources were gathered on: X API v2 pricing and webhook (Account Activity) availability in 2026; Bluesky or Mastodon ingestion; LinkedIn, TikTok or YouTube comment APIs; Cloudflare Tunnel or vendor-relay designs from other self-hosted products (for example, Mattermost and Rocket.Chat push proxies); or token lifetimes. All the platform specifics above come from background knowledge and must be verified.
- No engineering blog on idempotent social publishing was found in this session.

## Q5. Internal-vs-public safety UX

### Takeaway
Every serious product separates "note" from "reply" in the composer with a mode toggle, a strong colour change, and a keyboard shortcut. The known failure is the composer silently switching modes. A chat app is riskier than a helpdesk, because staff are used to chatting freely in threads. Default to internal and make going public a deliberate, visibly different action.

### Cited Findings
- Chatwoot private notes: agents use Alt+P to toggle between customer reply and private note mode, with a visible mode indicator (private notes are highlighted in amber). Macros can include private notes (PR #5805). — [Chatwoot private notes](https://chatwoot.com/features/private-notes); [PR #5805](https://github.com/chatwoot/chatwoot/pull/5805)
- Intercom community: a feature request asks to disable "Reply" entirely for some roles, because the composer automatically switches to Reply when a customer sends a new message while a teammate is in Note mode. That auto-switch is an accidental-public-reply hazard. — [Intercom community idea](https://community.intercom.com/ideas/allow-restricting-reply-and-keeping-only-note-for-specific-teammates-13024)
- Zendesk has a third-party "Comment Helper" app that notifies agents when switching between internal and public replies, which shows the native UX was not considered sufficient. — [Zendesk marketplace: Comment Helper](https://www.zendesk.com/marketplace/apps/support/254967/)
- Front: comments are strictly internal and replies go outbound. Collision detection shows teammates' in-progress replies and shared drafts. — [Front help](https://help.front.com/en/articles/2403)

### Inferences
- Recommended UX for bridged threads:
  1. The default composer in a bridged thread is **internal**. Publishing a reply externally needs an explicit "Reply publicly via @BrandOnX" button or mode, with the target network icon, the account and a character counter.
  2. Use a strong visual difference (a different composer background and border, a "PUBLIC — visible to everyone on X" banner) and render public messages distinctly in the thread.
  3. Never auto-switch modes on new inbound activity (the Intercom pitfall).
  4. Add role permissions: who may reply publicly, per bridge account, so interns can only write notes.
  5. Make public replies optionally require approval, reusing the post-approval workflow.
  6. Give a short "undo send" window (5–10 s) before the platform call, since platform-side deletion is not always possible.
  7. Show collision detection (Front-style "X is replying publicly") to avoid double replies.
  8. Block @mentions of internal users and internal links (internal hostnames) from public replies via lint warnings.
- Separate internal discussion of a post into a sub-thread or side panel, rather than interleaving it with public comments, so the default context makes clear which messages are external.

### Gaps
- Primary help-centre pages for Front comments, Zendesk internal notes and Hootsuite/Sprout internal notes on inbox items were not fetched.
- No published data was found on how often accidental public replies happen.
