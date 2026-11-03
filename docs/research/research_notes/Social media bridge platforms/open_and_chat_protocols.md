# Two-way bridging of a self-hosted Go team-chat server with open social protocols and chat networks (Bluesky, Mastodon/ActivityPub, IRC, Telegram, Discord, plus Matrix, Slack, Teams, Signal, email, RSS, Nostr)

Research date: 2026-11-03. Note on sources: docs.bsky.app currently returns 308 redirects to bsky.network, and some of those redirected pages came back empty or 404. Bluesky facts below therefore come from search snippets of the official docs.bsky.app pages and from third-party write-ups, labelled as such. discord.com/developers/docs now 301-redirects to docs.discord.com/developers.

## 1. Publish and read back: posts, replies, mentions, DMs, limits, threading

### Takeaway
Telegram, Discord and Mastodon map cleanly onto the "channel = account, external post or conversation = thread" model, with documented reply and thread primitives. Bluesky covers posts, replies and DMs (through a separate chat.bsky service that needs a specially scoped credential). ActivityPub DMs are just Notes addressed only to mentioned actors. IRC has no native threads, so threading must be faked (the reply tag, or prefixes).

### Cited Findings
**Bluesky / AT Protocol**
- Write budget: 5,000 points/hour and 35,000 points/day per account. Create = 3 points, update = 2, delete = 1, so at most about 1,666 record creates/hour and 11,666/day — [Bluesky rate limits (docs.bsky.app, via search)](https://docs.bsky.app/docs/advanced-guides/rate-limits); [Bluesky blog: rate limits PDS v3](https://docs.bsky.app/blog/rate-limits-pds-v3)
- createSession (login) is limited to 30 per 5 minutes and 300 per day per account. The docs say limits "are likely to evolve over time" — [Bluesky rate limits](https://docs.bsky.app/docs/advanced-guides/rate-limits)
- DMs go through the chat service via a service proxy (`did:web:api.bsky.chat`, e.g. `agent.withProxy('bsky_chat','did:web:api.bsky.chat')` in the TS SDK) — [developer log on tangled.org](https://tangled.org/daviddao.org/eii-frontend/blob/main/CHAT_API_ATTEMPTS_LOG.md) (third-party)
- An app password without "DM access" gets `400 InvalidToken: Bad token scope` on the DM endpoints while other calls succeed. A new app password with privileged/DM access must be created (it can't be retrofitted) — [dev.to: Bluesky app passwords have two scopes](https://dev.to/rulestack/bluesky-app-passwords-have-two-scopes-diagnosing-bad-token-scope-on-the-dm-endpoints-a39) (third-party)
- OAuth supports coarse "transition scopes" alongside granular permissions. `transition:chat.bsky` grants chat/DM access (requested together with `transition:generic`). Permission sets are still in progress — [atproto.com: Implementing OAuth Scopes](https://atproto.com/guides/scopes); [Ozone OAuth scope reference](https://ozone.christian.sh/oauth/sh.christian.ozone.oauth/-o-auth-scope/-companion/-bluesky-chat.html)

**Mastodon / ActivityPub**
- Visibility comes from addressing. `public` = as:Public in `to`. `unlisted` = as:Public in `cc`. `private` = followers collection. `direct` = actors in to/cc, all of them Mentioned. Mentions (`tag` of type Mention) are needed to generate a notification — [Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)
- Status activities Mastodon handles: Create, Delete, Like, Announce, Update (edits), Undo, Flag, QuoteRequest. Profile activities: Follow, Accept/Reject, Add/Remove, Update, Delete, Undo, Block, Flag, Move — [Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)
- Incoming HTML is sanitized to a supported subset (paragraphs, links, lists, code, emphasis, blockquotes, and so on). Headings become `<strong>`, and links with unsupported protocols become text. Media is fetched from `attachment[].url`, with `summary` used as alt text and `blurhash`/`focalPoint` supported — [Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)

**Telegram**
- Replies use `ReplyParameters` (`message_id`, an optional `chat_id` for cross-chat replies, and `quote` of 0–1024 chars). `message_thread_id` identifies forum topics in supergroups and in private chats with the bot, and `is_topic_message` flags topic messages — [Telegram Bot API](https://core.telegram.org/bots/api)
- Business: a `business_connection` update fires when a user connects, disconnects or edits the bot's connection to their business account. `business_message`, `edited_business_message` and `deleted_business_messages` deliver traffic, which carries a `business_connection_id`. Outgoing messages may show `sender_business_bot`, and `getMe` exposes `can_connect_to_business` — [Telegram Bot API](https://core.telegram.org/bots/api)
- File limits for the cloud Bot API: download via getFile up to 20 MB, upload up to 50 MB. A self-hosted Local Bot API Server lifts these (unlimited download, 2000 MB upload) — [Telegram Bots FAQ](https://core.telegram.org/bots/faq); [Telegram Bot API](https://core.telegram.org/bots/api)
- Current version is Bot API 10.3 (24 Aug 2026) — [Telegram Bot API](https://core.telegram.org/bots/api)

**Discord**
- Execute Webhook: `content` up to 2000 chars, up to 10 embeds, `username`/`avatar_url` overrides, `thread_id` to post into a thread (auto-unarchives), and `thread_name` (+`applied_tags`) to create a post in a forum/media channel, where one of the two is required. `allowed_mentions` controls pings. `wait=true` returns the created message — [Discord Webhook resource](https://docs.discord.com/developers/resources/webhook)
- Webhooks cannot read channel traffic. They can only fetch messages they themselves sent (Get Webhook Message) — [Discord Webhook resource](https://docs.discord.com/developers/resources/webhook)

**IRC**
- IRCv3 released specs useful for a bridge include message-tags, server-time, echo-message, labeled-response, batch, account-tag, msgid, standard-replies, SASL 3.1/3.2, and the client-only `typing` and `reply` tags. `draft/multiline` is work-in-progress, the `CHATHISTORY` command is work-in-progress (its batch type is defined), and `react` is marked draft — [ircv3.net/irc](https://ircv3.net/irc/)

### Inferences
- Bluesky threads map naturally to a chat thread: root and parent strong refs (uri+cid) in `app.bsky.feed.post.reply`. Each DM convo (convoId) maps to its own thread. With 1,666 creates/hour, the write budget is not a constraint for business use.
- For Mastodon, "DM as thread" means a `direct`-visibility status whose replies stay in the same conversation context. The server must preserve the mention list when replying, or the reply leaks to a wider audience or fails to notify.
- Telegram forum topics (`message_thread_id`) give a native 1:1 mapping from chat thread to topic in supergroups. For plain channels or groups, reply chains (ReplyParameters) are the threading primitive.
- Discord forum channels plus `thread_name` let each external post become a forum post. Discord threads can host the replies.
- IRC: use the `+reply` client tag where the network supports it. Otherwise fall back to quoting or prefixing ("re: <nick>"), since most clients don't render threads.

### Gaps
- I could not confirm the Bluesky post length limit (widely believed to be 300 graphemes, with 3000 bytes in the lexicon), the image limits (4 images, about 1 MB each, believed) or the video limits from a primary source, because the bsky docs pages came back empty after redirects. Verify against the `app.bsky.feed.post` lexicon.
- I could not verify the Mastodon default 500-character limit or the media limits. They are instance-configurable and exposed via `GET /api/v2/instance` → `configuration.statuses.max_characters` (not fetched).
- Telegram's 4096-char text / 1024-char caption limits were not found in the fetched portion of the Bot API page (it was truncated at 100k of 580k chars). The BusinessConnection `rights` / `can_reply` fields were also not captured.
- The Discord webhook file size limit is not on the webhook page.

## 2. Real-time delivery and behind-NAT operation

### Takeaway
Every core platform except Teams can be consumed with outbound-only connections: Bluesky (Jetstream/firehose WebSocket or notification polling), Mastodon (streaming WebSocket/SSE), Telegram (getUpdates long-poll), Discord (gateway WebSocket), IRC (a plain TCP client), and Slack (Socket Mode). Becoming a native ActivityPub actor, or a Matrix appservice, *does* require a publicly reachable HTTPS endpoint, which clashes with self-hosting behind NAT.

### Cited Findings
- Mastodon streaming: SSE under `/api/v1/streaming/{user,public,hashtag,...}` or one multiplexed WebSocket at `wss://<host>/api/v1/streaming` with subscribe/unsubscribe JSON. Streams include `user`, `user:notification`, `direct` and `list`. Events include update, delete, status.update, notification, conversation and filters_changed. The streaming host may differ from the REST host (`configuration.urls.streaming`). Auth is a Bearer header (query-param token is legacy). Since 4.2 public streams need a user token. Health check is `GET /api/v1/streaming/health` — [Mastodon streaming API](https://docs.joinmastodon.org/methods/streaming/)
- Telegram: getUpdates and setWebhook are mutually exclusive. Updates are held until fetched but not longer than 24 h. Webhooks require valid TLS (self-signed allowed if the certificate is uploaded) on ports 443/80/88/8443 — [Telegram Bot API](https://core.telegram.org/bots/api); [Telegram Bots FAQ](https://core.telegram.org/bots/faq)
- Telegram privacy mode: a bot with privacy mode on sees only commands addressed to it, messages sent via it, and replies to its messages (plus /start-type commands in some cases). Admins and bots with privacy off see everything except messages from other bots. Bots never see other bots' messages — [Telegram Bots FAQ](https://core.telegram.org/bots/faq)
- Discord gateway: MESSAGE_CONTENT, GUILD_MEMBERS and GUILD_PRESENCES are privileged intents. Without MESSAGE_CONTENT, content is empty except in DMs with the app, messages mentioning the app, the app's own messages, and context-menu targets — [Discord Gateway docs](https://docs.discord.com/developers/events/gateway)
- Discord limits: 1,000 IDENTIFY per 24 h across all shards (exceeding it terminates sessions and resets the token). 120 gateway sends per 60 s per connection. Sharding is required at 2,500 guilds — [Discord Gateway docs](https://docs.discord.com/developers/events/gateway)
- Bluesky Jetstream is a "full-network archive, replay, and streaming service for atproto", dual-licensed MIT/Apache-2.0. It can run with limited backfill (`--max-backfill-repos`, `--backfill-repos` CSV) and then tails live. A Postgres + S3 storage backend is in development, and the old code lives in `jetstream-legacy` — [bluesky-social/jetstream](https://github.com/bluesky-social/jetstream)
- Slack Socket Mode lets an app use the Events API and interactivity without a public Request URL. A WebSocket URL is obtained at runtime via `apps.connections.open` — [Slack Socket Mode docs](https://api.slack.com/apis/connections/socket)
- Teams delivers bot messages by calling a public HTTPS webhook and cannot deliver to localhost, so a tunnel or real domain is needed — [Hermes Agent Teams guide](https://hermes-agent.nousresearch.com/docs/user-guide/messaging/teams) (third-party; Microsoft docs not fetched)

### Inferences
- For a single bridged Bluesky account, polling `app.bsky.notification.listNotifications` (mentions/replies/quotes) and `chat.bsky.convo.getLog` (DMs) is far simpler than consuming the firehose. Jetstream with a `wantedDids` filter is the low-latency alternative, and it is outbound-only (NAT-friendly).
- Telegram bots in groups need privacy mode disabled (via BotFather) or admin status to mirror all messages into the chat channel. Business connections are the right model for "support DMs to the business's own Telegram account".
- Discord bridges reading arbitrary channel messages need MESSAGE_CONTENT. Self-hosted, each business registers its own Discord application in under 100 guilds, so the intent can be toggled on without verification.
- IRC: per-business persistent outbound connections (or through a bouncer such as soju/ZNC) work behind NAT. chathistory on networks that support it (e.g. Ergo) helps with reconnection gaps.
- Mastodon Web Push needs a push endpoint reachable from the instance, so streaming is the NAT-friendly choice.

### Gaps
- I could not fetch Jetstream's current docs on `wantedCollections`/`wantedDids` filtering, zstd compression, cursor replay or public instance hostnames, nor its signature-verifiability caveat (Jetstream output is believed to be unsigned JSON, unlike the CBOR firehose). The blog page redirected to an empty page.
- No primary source fetched for Mastodon Web Push (`/api/v1/push/subscription`).
- The `chat.bsky` DM API offers no push or streaming for third parties as far as I could find; polling `getLog` is the presumed approach (unverified).

## 3. Access, auth, rate limits and cost

### Takeaway
All core platforms are free to integrate. Each business self-registers credentials: a Bluesky app password (with DM access) or atproto OAuth; a per-instance Mastodon OAuth app; a Telegram BotFather token; its own Discord application/bot token; Slack app tokens. Rate limits are modest but fine for a business account.

### Cited Findings
- Bluesky: 5,000 points/h and 35,000/day for writes; createSession 30/5 min and 300/day — [Bluesky rate limits](https://docs.bsky.app/docs/advanced-guides/rate-limits)
- Bluesky OAuth: transition scopes plus granular permissions, with `transition:chat.bsky` for DMs — [atproto OAuth scopes](https://atproto.com/guides/scopes)
- Telegram: about 1 msg/s per chat, 20 msgs/min per group, about 30 msgs/s bulk. Paid broadcasts up to 1,000 msg/s at 0.1 Stars per message over 30/s (needs 100k Stars and 100k MAU) — [Telegram Bots FAQ](https://core.telegram.org/bots/faq)
- Discord: apps in 100+ guilds must be verified and get privileged intents approved. Under 10,000 unique users they can enable intents directly, with review above that — [Discord Gateway docs](https://docs.discord.com/developers/events/gateway)
- Mastodon public streams need a user token since 4.2 (app tokens are rejected) — [Mastodon streaming API](https://docs.joinmastodon.org/methods/streaming/)

### Inferences
- Because the app is self-hosted per business, each business's Discord app stays small (well under 100 guilds), which avoids verification and intent review. A centrally hosted shared bot would hit verification.
- Mastodon requires registering an OAuth app (`POST /api/v1/apps`) on each instance the user's account lives on. The bridge should do this dynamically on first connect.
- Bluesky: prefer OAuth with `transition:generic transition:chat.bsky` for new builds. App passwords are a simpler fallback but need the DM-access flag.

### Gaps
- Discord's ToS / Developer Policy text on bots and bridges (e.g. no self-bots/user-account automation) was not fetched. Self-bots are generally understood to be prohibited (unverified here).
- Mastodon REST rate limits (believed 300 requests/5 min per account, and media upload limits) were not verified.
- The Discord global REST limit (believed 50 req/s) is not on the fetched page.

## 4. Puppeting vs relay bot: how the external side sees authorship

### Takeaway
Discord is the only core platform where true per-user display impersonation is cheap and sanctioned, via webhooks with a per-message `username`/`avatar_url`. Telegram, Bluesky and Mastodon expose a single account per channel (the business's account), which actually matches the "post as the business" model. IRC can do either a relay bot or a per-user connection (puppeting). Matrix appservices are designed for puppeting.

### Cited Findings
- Discord webhooks accept a per-message `username` and `avatar_url` override. The "clyde"/"discord" name restriction is documented for Create Webhook names — [Discord Webhook resource](https://docs.discord.com/developers/resources/webhook)
- Telegram business bots send on behalf of the business account. Outgoing messages may carry `sender_business_bot` — [Telegram Bot API](https://core.telegram.org/bots/api)
- Mastodon treats actors typed `Application` or `Service` as bots — [Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)
- mautrix-go's `bridgev2` module exists specifically "for building puppeting bridges", alongside appservice Intent APIs — [mautrix/go](https://github.com/mautrix/go)
- IRCv3 `echo-message` and `account-tag` help a bridge recognise its own relayed output and attribute senders — [ircv3.net/irc](https://ircv3.net/irc/)

### Inferences
- For the social media channels, a single business identity (relay) is the correct UX: staff write in the chat, and the post goes out as the brand. Internally the server can record which staff member authored it, and can optionally add a signature such as "— Alice".
- For Discord community bridging, use webhooks (one per bridged channel) so each internal user appears with their name and avatar. Inbound traffic still needs a bot user with MESSAGE_CONTENT.
- IRC puppeting (one connection per internal user) gives real nicks but multiplies connections and runs into network per-IP limits. The usual compromise is a relay bot prefixing `<nick>`. Some networks (Ergo) offer `draft/relaymsg` for spoofed relay nicks (not confirmed on the fetched ircv3 page).

### Gaps
- The `draft/relaymsg` status was not listed on ircv3.net/irc. It is an Ergo-specific draft (unverified).
- No primary source fetched on Discord's policy for webhook impersonation in bridges.

## 5. Go libraries: availability, maturity, licences

### Takeaway
Go has first-party or strong libraries for most targets. Bluesky has `indigo` (official, unstable API). Telegram has `go-telegram/bot` (MIT, Bot API 10.3, zero-dependency). Matrix has `mautrix-go` (MPL-2.0, bridgev2). ActivityPub has go-fed/activity (BSD-3, maintenance has largely ceased, and the GoToSocial fork is archived). The others (discordgo, go-mastodon, ergochat/irc-go, slack-go, go-nostr) are well known but were not verified in this session.

### Cited Findings
- `bluesky-social/indigo`: the official Go atproto code. The README says packages are "under active development. Features and software interfaces have not stabilized and may break or be removed". One listing shows an `atproto/auth/oauth` OAuth client and an `atproto/atclient` HTTP client, about 1,286 stars, 75 contributors, and last commit Feb 2026 — [indigo on GitHub](https://github.com/bluesky-social/indigo); [bskyinfo listing](https://bskyinfo.com/sdks/bluesky-social-indigo/)
- Bluesky's cookbook has Go OAuth CLI and web app examples — [Bluesky cookbook (docsearch)](https://docsearch.algolia.com/mcp/docs/repo/bluesky-social/cookbook)
- Jetstream (Go server) is MIT/Apache-2.0 — [bluesky-social/jetstream](https://github.com/bluesky-social/jetstream)
- `go-telegram/bot`: "zero-dependencies telegram bot framework", MIT, supports Bot API 10.3 (24 Aug 2026), webhook (`StartWebhook`/`WebhookHandler`) and polling (`Start`, `WithAllowedUpdates`), about 1.9k stars — [go-telegram/bot](https://github.com/go-telegram/bot)
- `go-telegram-bot-api/telegram-bot-api`: latest tagged release v5.5.1, with release notes only up to Bot API 5.x, so it looks stale — [telegram-bot-api releases](https://redirect.github.com/go-telegram-bot-api/telegram-bot-api/releases)
- `mautrix/go`: MPL-2.0 (derived from Apache-2.0 gomatrix). Features appservice + Intent API, E2EE (key backup, cross-signing, verification), bridgev2, partial federation, and a media proxy. About 3,479 commits and 670 stars, used by gomuks and mautrix-whatsapp — [mautrix/go](https://github.com/mautrix/go)
- `go-fed/activity` (BSD-3). Its fork `superseriousbusiness/activity` is archived and read-only, having migrated to Codeberg. GoToSocial uses `go-fed/httpsig` for HTTP signatures — [ecosyste.ms: superseriousbusiness/activity](https://awesome.ecosyste.ms/projects/github.com%2Fsuperseriousbusiness%2Factivity); [GoToSocial federation docs](https://gitea.it/SuperSeriousBusiness/GoToSocial/src/commit/2796a2e82f16ade9872008878cf88299bd66b4e7/docs/federation/federating_with_gotosocial.md)

### Inferences
- Bluesky: use indigo's `api/bsky` and `api/chat` generated XRPC types plus `atproto/auth/oauth`, pinned to a commit given the instability warning.
- ActivityPub actor in Go: there is no actively maintained full-stack library. Expect to hand-roll ActivityStreams JSON plus WebFinger, using go-fed/httpsig (or a maintained fork) for signatures. GoToSocial's codebase (AGPL-3.0, believed) is a reference, though its licence prevents copying into a non-AGPL product.
- Telegram: `go-telegram/bot` is the most current choice for business-connection support, given it tracks 10.3.

### Gaps
- Not verified this session (believed from prior knowledge): `bwmarrin/discordgo` (BSD-3, widely used, slow release cadence); `mattn/go-mastodon` (MIT); `ergochat/irc-go` (MIT, includes ircevent/ircmsg with IRCv3 tags); `slack-go/slack` (BSD-2, supports Socket Mode); `nbd-wtf/go-nostr` (MIT? includes NIP-44/NIP-59 helpers); `tucnak/telebot` v4 (MIT). Licences and current versions should be checked before adoption.
- Whether `go-telegram/bot` exposes the business-connection methods: its README did not mention them, although tracking 10.3 implies the types exist.

## 6. Extra platforms (Matrix, Slack, Teams, Signal, email, RSS/Atom, Nostr) and the server as its own ActivityPub actor

### Takeaway
Slack (Socket Mode) and Nostr (outbound relay WebSockets) are NAT-friendly. Teams and Matrix appservices need inbound HTTPS. A native ActivityPub actor is feasible but needs a public HTTPS domain, WebFinger, signed requests and secure-mode handling. Nostr DMs should use NIP-17. Signal has no official bot API (signal-cli is the de facto path, unverified here).

### Cited Findings
- To be an ActivityPub actor, Mastodon requires a `preferredUsername` matching a WebFinger `acct:` URI and a `publicKey` for signatures. `Application`/`Service` actors are flagged as bots. Optional fields include `manuallyApprovesFollowers`, `discoverable`, `indexable` and `featured`. In secure mode, all cross-server requests (including GETs) must be signed, and Mastodon signs with a system actor — [Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)
- Slack Socket Mode avoids a public Request URL — [Slack Socket Mode](https://api.slack.com/apis/connections/socket)
- Teams requires a public HTTPS endpoint (tunnel or domain) — [Hermes Agent Teams guide](https://hermes-agent.nousresearch.com/docs/user-guide/messaging/teams) (third-party)
- Nostr NIP-17 private DMs replace NIP-04, which leaked sender and receiver metadata. NIP-17 uses NIP-44 encryption and NIP-59 seal/gift-wrap, the inner kind 14 is unsigned (deniable), and senders deliver to the recipient's kind 10050 inbox relays — [NIP-17 (rust-nostr docs)](https://rust-nostr.org/sdk/nips/17.html); [nips.4rs.nl NIP-17](https://nips.4rs.nl/nips/17)
- Matrix bridging via mautrix-go's appservice + bridgev2 — [mautrix/go](https://github.com/mautrix/go)

### Inferences
- Native ActivityPub actor ("the channel *is* @brand@chat.example.com"): this avoids depending on a Mastodon instance, but behind NAT it needs a reverse tunnel or relay (e.g. Cloudflare Tunnel) and a stable domain. Bridging to an existing Mastodon account via REST + streaming is the NAT-friendly default.
- Matrix: an appservice requires the homeserver to push transactions to the bridge (inbound HTTP). If the business also self-hosts the homeserver on the same LAN, this is fine. Otherwise use a plain client/bot login (sync long-poll, outbound only).
- Email as a channel: IMAP IDLE (outbound) plus SMTP submission is NAT-friendly. Threads map via Message-ID/In-Reply-To/References.
- RSS/Atom: polling only, effectively read-only (publish can be offered as a feed the server hosts, which needs public reachability).

### Gaps
- Matrix appservice spec details (registration YAML, `/_matrix/app/v1/transactions`, user namespace exclusivity) were not fetched from spec.matrix.org.
- Signal: no source fetched. signal-cli (Java, JSON-RPC daemon) and libsignal licensing (AGPL-3.0, believed) are unverified, as is Signal's stance on unofficial clients.
- Microsoft Teams primary docs (Azure Bot Service registration, Graph API, licensing/cost) were not fetched.
- go-nostr's NIP-17 support was not confirmed.
- Slack: rate limits, and the 2025 changes restricting `conversations.history` for non-Marketplace apps (believed), were not verified.
