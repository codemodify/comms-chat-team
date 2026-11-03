# Team chat converged on one shape

Team chat in 2026 is one product with ten skins. Every major app, from Slack to Zulip to Block's new Buzz, now ships the same base: an org that holds public and private channels plus DMs, a message stream with markdown, edits, reactions and mentions, a side panel for threads, a cross-channel "what needs me" inbox, per-channel notification levels, and a bot surface built on tokens, webhooks and an event stream. They differ in four places that matter for a new design: **how conversations branch** (Slack-style side threads against Zulip's mandatory named topics), **how unread state is stored** (one read pointer per channel against one flag row per message), **what sits behind the paywall** (SSO, retention, push relays, call scale-out and AI are the levers), and **whether the server can read the messages** (only Matrix and Rocket.Chat offer end-to-end encryption for text). For a self-hostable Go daemon with terminal, desktop and web clients, the evidence points to a single binary with SQLite, a Zulip-style resumable event queue, idempotent client-generated message IDs, database full-text search and local-disk blobs. Those choices are enough for most teams: 37signals' Campfire runs on one machine with SQLite, and Mattermost says database search holds up to about 2–3 million posts. The terminal client should be a thin view over a server that owns history, read markers, drafts and completion, as the soju/senpai and gomuks designs show. This report covers the full feature inventory, the six recurring layouts with 52 screenshots, server and client architecture, and closes with an MVP/later tiering and the open questions for the design review.

**Scope.** Team chat only: the best version of Slack, Zulip, Teams and Discord. Messenger-type apps (buddy list plus conversation windows: MSN, AIM, Pidgin, XMPP clients) are out of scope and get a project of their own; their screenshots are kept in `messenger-screens/`. IRC stays, as the origin of channels and of the terminal layout.

**How to read this report.** Claims carry inline links to the sources the research team checked. Where the research notes held only the researchers' unverified background knowledge, the text says so or leaves the claim out. Screenshots live in `chat-clients-report/screens/`; their provenance is in [Sources and licences](#sources-and-licences).

---

## Twelve feature areas share one baseline, and four of them decide the design

### One org, flat channels, optional sections

Products split three ways on structure. Some make one install or tenant one organisation: Campfire runs one installation per organisation with open or private rooms and DMs ([basecamp/once-campfire](https://github.com/basecamp/once-campfire)), and Buzz maps one workspace to one Nostr relay ([Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)). Others put a container around groups of channels. In Matrix a "space" is itself a room of type `m.space` that references child rooms ([Matrix Client-Server API](https://spec.matrix.org/latest/client-server-api/)). The third group federates open networks (Matrix, IRC, Nostr). Only Slack's enterprise tier, Teams and Matrix nest containers in a real hierarchy. A **two-level model (org → channels, with per-user sidebar sections)** covers nearly every team, and personal sections are the part users actually touch: Teams lets users create up to 50 custom sidebar sections ([Microsoft Support](https://support.microsoft.com/en-us/topic/d1036ef9-8295-41e4-848a-cb92e3431912)).

Every product has public and private channels and 1:1 DMs, and almost all have group DMs. **Announcement mode** is formal in Google Chat, where only managers post and members may reply in-line by default ([Google Workspace Updates](https://workspaceupdates.googleblog.com/2023/07/in-line-replies-in-announcement-spaces-google-chat.html)). Archive and delete need care: deleting a Google Chat space deletes all its messages and tasks ([Google Chat Help](https://support.google.com/chat/answer/7653861)), which argues for archive (read-only, searchable, reversible) as the default action.

### Threading splits into five models, and the market picked side threads

Threading is the single most consequential product decision, because it shapes the data model, the unread model, notifications and every client's layout. There are five models in use.

| Model | Who | Thread unit | Rename / move / resolve | Cross-channel inbox |
|---|---|---|---|---|
| Side-panel threads off a flat channel | Slack, Mattermost CRT, Teams "Threads" layout, Google Chat, Discord threads, Matrix `m.thread`, Buzz | Root message | Generally no | Slack Threads view; Mattermost Threads; Teams Followed Threads |
| Mandatory named topics inside a channel | Zulip | Topic name | Rename, move across topics and channels, resolve (✔) | Inbox, Recent conversations |
| Posts with replies (forum) | Teams "Posts", Discord forum channels, old Google Chat topic spaces | Post | Forum tags, titles | Varies |
| Flat with quote/reply | IRC, Campfire, Discord inline replies | none | n/a | n/a |
| Hybrid "also send to channel" | Slack, Rocket.Chat, Pumble | Root message plus echo | No | As side threads |

The trend is one-directional. Slack's threads open from the hover menu, can be echoed to the channel with "also send to channel", and are collected in a Threads view that sorts unread threads first ([Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-)). **Google retired its topic-organised spaces in 2023**, made every new space in-line threaded ([Workspace Updates 2023](https://workspaceupdates.googleblog.com/2023/02/new-google-chat-spaces-will-be-in-line-threaded.html)), and extended in-line threads to DMs in November 2025 with no admin or user switch ([Workspace Updates 2025](https://workspaceupdates.googleblog.com/2025/11/inline-threading-direct-messages-google-chat.html)). **Teams added a chat-style Threads layout in mid-2025** alongside the forum-style Posts layout ([Microsoft Support](https://support.microsoft.com/en-us/teams/teams-channels/choose-your-channel-layout-in-microsoft-teams); [MC1088172](https://mc.merill.net/message/MC1088172)), and from 30 October 2026 channels created through Graph default to it ([mwpro on MC1530957](https://mwpro.co.uk/blog/2026/10/30/mc1530957-microsoft-teams-makes-threads-the-default-layout-for-new-channels-created-via-microsoft-graph/)). Mattermost's Collapsed Reply Threads went GA and default-on in v7.0, but turning them on for an existing instance can resurrect stale unreads, so Mattermost advises enabling auto-follow for weeks first ([Mattermost blog](https://mattermost.com/blog/collapsed-reply-threads-ga/)). Matrix standardised threads in spec v1.4 with per-thread notification counts and threaded receipts ([Matrix v1.4 changelog](https://spec.matrix.org/v1.19/changelog/v1.4/)), and threaded unread state remains a known source of client bugs ([koushi-matrix #1696](https://github.com/shinaoka/koushi-matrix/issues/1696)).

Zulip is the strong outlier. **Every channel message has a topic**, topics are listed in the sidebar, Inbox and Recent conversations, and topic names can change later ([Zulip: topics](https://zulip.com/help/introduction-to-topics)). Messages can be moved between topics, with permalinks redirecting and topic mutes following the move ([Zulip: move content](https://zulip.com/help/move-content-to-another-topic)). "Mark as resolved" prefixes the topic with ✔, posts a notice, and powers `is:resolved` search ([Zulip: resolve a topic](https://zulip.com/help/resolve-a-topic)). Discord forum posts are titled threads (100-character titles, up to 20 tags per forum), and ordinary Discord threads auto-archive after inactivity, with the timer shortened automatically as a server nears its active-thread cap ([Discord developer docs](https://discord.com/developers/docs/topics/threads); [space-node](https://space-node.net/blog/discord-forum-channels-setup-guide-2026)).

The trade-off is sync against async. Flat rooms are the cheapest and best for small, live conversations, but they become unreadable after a few hours away. Side threads keep the channel scannable but are unnamed and hidden, which is why "also send to channel" and followed-thread inboxes exist, and why users report missing replies unless @-mentioned ([Product Hunt discussion](https://www.producthunt.com/discussions/what-do-you-hate-most-about-slack)). Named topics are the best catch-up tool and turn a channel into a curated knowledge base, at the cost of naming friction and a learning curve. **The design lesson is to store a nameable, movable, resolvable thread key on every message and let each client choose its presentation.** The same row can render as a Slack-style side panel in the GUI and a Zulip-style named buffer in the TUI, where names are what keyboard users navigate by.

### Message features: the core is universal; the differentiators are server-side

Markdown, code blocks, edit, delete, reactions, mentions, replies and pins exist everywhere except IRC. The differentiators are features the server must own: **viewable edit history** (Zulip stores `edit_history` and shows it ([Zulip: sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)); Matrix edits are new events), scheduled send, reminders and a "saved for later" queue, server-synced drafts (Zulip has a full drafts API with sync events ([Zulip API](https://zulip.com/api/create-drafts))), polls, and message priority with acknowledgement, which Mattermost has specified ([Mattermost Confluence](https://mattermost.atlassian.net/wiki/spaces/HPN/overview)). Length limits vary widely; Slack's hard cap is 40,000 characters with long messages collapsed behind "Show more" (per third-party guides, [textdrop](https://textdrop.sh/guides/how-to-share-long-text-in-slack)). Zulip supports quoting and forwarding a message to another topic ([Zulip](https://zulip.com/help/introduction-to-topics)). Campfire gets by with @mentions, attachments, search, Web Push and a bot API ([once-campfire](https://github.com/basecamp/once-campfire)), which is a useful reminder of how small a credible core can be.

The markup choice matters across three clients. Zulip renders Markdown on the server and treats that rendering as authoritative; its frontend renderer is used only for local echo when the message contains no backend-only syntax ([Zulip: sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)). One dialect, CommonMark plus GFM extensions rendered once on the server into an AST or HTML that the TUI can also walk, avoids the per-client drift that vendor-specific syntaxes produce.

### Files: everyone previews; the differences are limits, storage and safety

All products accept uploads with image previews and link unfurls; they differ on size limits and whether a channel has a file browser. Slack's per-file limit is reported as 1 GB by most third-party sources and higher by others, so it is unverified ([compresto](https://compresto.app/blog/slack-file-size-limit); contradicted by [sto.care](https://sto.care/file-too-big-for-slack/)). Self-hosted defaults are more modest: Mattermost caps uploads at 100 MiB by default and warns that the reverse proxy's limit must match ([Mattermost config](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)), and Synapse defaults to 50 MB ([Synapse config](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). Storage and safety design is covered in the server section.

### Search: operators are expected; permission scoping is the hard part

Users expect structured operators. Zulip's filters double as navigation "narrows" (`is:resolved` is one example, [Zulip](https://zulip.com/help/resolve-a-topic)), and every Zulip view is a URL-addressable narrow, a strong idea for a keyboard client. The researchers' unverified background notes record similar `from:`, `in:`, `has:`, `before:`/`after:` operators in Slack, Discord and Mattermost; saved searches are rare everywhere. Mattermost scopes search to channels the user belongs to by default (`EnableSearchPublicChannelsWithoutMembership` is false) ([Mattermost config](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)). Matrix rooms with E2EE can only be searched on the client.

### Presence, typing, read receipts and unread: read receipts are a DM feature

**Read receipts belong to DMs, not channels.** Teams shows "Seen" only in 1:1 and group chats, never in channels, and only once the message is opened in the chat window ([Microsoft Support](https://support.microsoft.com/en-us/teams/personal/chat/use-read-receipts-for-messages-in-microsoft-teams-personal)). Google Chat shows them in group DMs of 20 or fewer and not in spaces ([Workspace Updates 2023](https://workspaceupdates.googleblog.com/2023/06/see-read-receipts-for-messages-in-google-chat.html)). Mattermost has none in any edition, by design, with only third-party plugins ([Mattermost forum](https://forum.mattermost.com/t/read-receipts-not-available/15290)). Matrix has them everywhere, with a private `m.read.private` variant that servers must not forward to other users ([MSC2285](https://github.com/matrix-org/matrix-spec-proposals/blob/main/proposals/2285-hidden-read-receipts.md)).

The unread model is where products differ most. Nearly every app keeps **two counters per conversation**: "unread" (bold or a dot) and "mentions" (a numeric badge). Matrix names them `notification_count` and `highlight_count` and, since v1.4, keeps them per thread ([Matrix blog v1.4](https://matrix.org/blog/2022/09/29/matrix-v-1-4-release/); [Patrick Cloke](https://patrick.cloke.us/posts/2023/01/05/matrix-read-receipts-and-notifications/)). Zulip tracks unread per message and shows counts per topic, which supports "mark topic read" and an accurate jump to first unread. Slack, Mattermost and Discord show per-channel unread plus thread inboxes ([Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-); [Mattermost](https://mattermost.com/blog/collapsed-reply-threads-ga/)). Presence, typing indicators and custom status with expiry appear in all modern products; the storage and cost of presence is covered in the server section.

### Notifications and push: mobile push is the hard part, and vendors charge for it

Notification policy has converged on **per-conversation All / Mentions / Nothing, plus keywords, DND schedules and "follow thread" with auto-follow on participation**, and on missed-activity emails. The researchers drew these from Slack, Zulip, Mattermost, Discord and Teams help pages they did not re-fetch, so treat the details as background ([Slack](https://slack.com/help/articles/201355156); [Zulip follow](https://zulip.com/help/follow-a-topic); [Mattermost](https://docs.mattermost.com/preferences/manage-your-notifications.html)). Matrix evaluates notifications server-side with ordered push rules (override, content, room, sender, underride) that clients edit through the API ([Matrix spec](https://spec.matrix.org/latest/client-server-api/#push-notifications)). That model lets one server decision drive desktop, email and mobile.

**Mobile push is the structural problem for any self-hosted product.** Apple and Google tie push credentials to the app binary, so one store app cannot accept pushes from thousands of untrusted servers; Zulip states this directly and runs a central forwarding service ([Zulip push docs 12.0](https://zulip.readthedocs.io/en/12.0/production/mobile-push-notifications.html)). Every competitor runs a relay, and the relay has become the free/paid line. Zulip's is free up to 10 users ([Zulip blog](https://blog.zulip.com/2023/12/15/new-plans-for-self-hosted-customers/)). Rocket.Chat's community plan gets 10,000 pushes a month and notifications may stop past the cap ([Rocket.Chat docs](https://docs.rocket.chat/docs/push)). Mattermost's hosted service only works with its store-built apps, and its free Entry tier plans a 10,000-a-month cap ([Mattermost docs](https://docs.mattermost.com/deploy/mobile-hpns.html); [Mattermost Entry](https://mattermost.com/blog/introducing-mattermost-entry/)). Matrix pushes through a gateway (Sygnal) run by each app's operator ([Element EMS docs](https://ems-docs.element.io/books/element-support/chapter/element-androidios-client-settings/export/markdown)). **Zulip 12 is the current best practice**: each notification is end-to-end encrypted with a per-device key, so Apple, Google and the relay see only an opaque token, a key ID, ciphertext and priority, with keys rotating about every 30 days ([Zulip push docs 12.0](https://zulip.readthedocs.io/en/12.0/production/mobile-push-notifications.html)). Two escape hatches avoid a relay. Campfire uses only browser Web Push with a VAPID key pair and a PWA ([Railway template](https://railway.com/deploy/campfire-chat)). UnifiedPush via self-hosted ntfy covers FOSS Android, but nothing equivalent exists on iOS ([Continuwuity guide](https://continuwuity.org/guides/push); [Sygnal #340](https://github.com/matrix-org/sygnal/issues/340)).

### Calls: WebRTC plus an SFU, and Go owns the best open SFUs

Voice now lives inside chat, in two interaction models: an ad-hoc call attached to a conversation (Slack huddles, Zulip call links) and a persistent voice room as a channel type (Discord). Every modern implementation is WebRTC with a selective forwarding unit. **Mattermost Calls** ships an integrated SFU for small installs and a standalone `rtcd` service for scale, recommends coturn for TURN, and puts recording and transcription in a separate `calls-offloader`; `rtcd` and recording require Enterprise ([Mattermost Calls guide](https://docs.mattermost.com/administration-guide/configure/calls-deployment-guide.html); [rtcd](https://github.com/mattermost/rtcd)). Its free Entry tier limits 1:1 calls to 40 minutes. **Element Call** runs on a LiveKit SFU, with the chat server minting identity-bound JWTs through `lk-jwt-service` and LiveKit's room auto-creation disabled so the SFU never acts without authorisation ([lk-jwt-service](https://github.com/element-hq/lk-jwt-service)). Zulip and Rocket.Chat ship no SFU and insert Jitsi, BigBlueButton or Zoom links ([Zulip help](https://zulip.com/help/start-a-call)). Campfire has no calls ([Railway template](https://railway.com/deploy/campfire-chat)). **Discord made frame-level E2EE (DAVE, MLS plus WebRTC encoded transforms) mandatory for all calls in March 2026**, and clients and bots without DAVE support can no longer join ([Discord blog](https://discord.com/blog/every-voice-and-video-call-on-discord-is-now-end-to-end-encrypted)). That raises the privacy bar, but it rules out server-side recording.

### Integrations, bots and AI: a standard surface, and agents are now members

The integration surface is standard across products: **bot users with scoped tokens; incoming webhooks (POST JSON to a secret URL); outgoing webhooks and slash commands (the server POSTs a signed request to an app); an event stream over HTTP or WebSocket; and an interactive-message schema** (Slack Block Kit, Teams Adaptive Cards, Google Chat Cards v2). Slack-compatible webhook payloads are the lingua franca, and Mattermost and Rocket.Chat accept them ([Mattermost webhooks](https://developers.mattermost.com/integrate/webhooks/)). Slack's Socket Mode delivers events over a WebSocket opened by the app, so no public URL is needed ([Slack docs](https://docs.slack.dev/apis/events-api/using-socket-mode)). That matters for bots running behind NAT or in a terminal. Mattermost plugins run their Go server half out of process via hashicorp/go-plugin RPC ([Mattermost plugins](https://developers.mattermost.com/integrate/plugins/)). Matrix bridges register user and alias namespaces as application services ([Matrix AS API](https://spec.matrix.org/latest/application-service-api/)), and Campfire bots receive a webhook and post back through a per-bot URL ([campfire-bot-kit](https://awesome.ecosyste.ms/api/v1/projects/github.com%2Fbasecamp%2Fcampfire-bot-kit)).

The 2025–2026 shift is AI. **Slack's MCP server and Real-Time Search API went GA on 17 February 2026** ([Slack blog](https://slack.com/blog/news/mcp-real-time-search-api-now-available)). At the same time Slack throttled `conversations.history` and `conversations.replies` for unlisted third-party apps to 1 request per minute and 15 objects per request, which pushes AI tools to its permission-aware APIs ([Slack changelog](https://api.slack.com/changelog/2026-02-real-time-search-api)). Google made Chat an opt-in Gemini data source in February 2026 ([Workspace Updates](https://workspaceupdates.googleblog.com/2026/02/google-chat-now-available-as-data-source-in-gemini-app.html)), and Mattermost's Entry tier meters 250 AI agent queries a month ([Mattermost](https://mattermost.com/blog/introducing-mattermost-entry/)). **Buzz goes furthest: agents are first-class workspace members with their own keypairs**, messages are signed Nostr events, and teams can bring agents built on Claude Code, Codex or goose ([Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)). Buzz is still early (v0.4.x, desktop first), and each workspace runs on a single relay that the repo calls the "single source of truth". In practice that is a central server with portable, signed identities, a design worth weighing for a Go daemon.

### Guests and federation: guests are cheap, federation is a multi-year project

There are three cross-org models. **Guest accounts** give outsiders an identity in your tenant; they are the simplest. **Shared channels between centrally hosted tenants** are easy only because one vendor hosts both sides: Teams shared channels rely on Entra B2B direct connect, which both organisations must enable inbound and outbound and which is off by default ([Microsoft Learn](https://learn.microsoft.com/en-us/training/modules/manage-access-for-external-users/04-manage-access-external-users)). **True federation** across independent servers (Matrix room DAGs with state resolution) is the most capable and the most costly. Rocket.Chat chose to implement Matrix rather than invent a protocol. Its native federation, added in 7.11, is an embedded homeserver that still needs an Enterprise add-on, supports Matrix v1.1 only, caps attachments at 50 MB, and does not federate discussions; its own docs variously call it alpha and beta ([Rocket.Chat federation docs](https://docs.rocket.chat/v1/docs/federation)). The lesson is to build "external" and "org boundary" flags into the user and channel model from day one, ship guests first, and treat federation, if ever, as Matrix interop rather than a bespoke protocol.

### Admin, identity and permissions: open-core vendors paywall SSO; Zulip and Campfire do not

**SAML, SCIM, retention, legal hold, compliance export, audit logs and DLP sit behind paid tiers at every vendor.** Free tiers include passwords, 2FA, basic roles and OAuth login. Slack puts legal holds, the Discovery API, DLP, information barriers and the Audit Logs API on Enterprise+, and its free plan deletes data after a year ([Slack pricing](https://slack.com/pricing)). Mattermost Professional covers SAML/OIDC SSO, LDAP sync, guests and MFA; Enterprise adds retention, legal hold and compliance export ([Mattermost pricing](https://mattermost.com/pricing/)). Zulip is the most generous: self-hosted Free has "all features" and the paid plans mainly buy push and support; its Business tier ($6.67/user/month) bundles SAML, LDAP, retention and compliance export ([Zulip plans](https://zulip.com/plans/)). Campfire is now fully MIT-licensed, free and air-gappable, with no SSO or export mentioned ([once.com/campfire](https://once.com/campfire)). Mattermost's v11 Entry tier caps message history at 10,000 messages and drew visible community pushback ([Mattermost forum](https://forum.mattermost.com/t/10000-self-host-cap/25374)). **That backlash is the opening for a new open product with an uncapped core.**

SSO coverage has settled on SAML, OIDC, LDAP and SCIM, with OIDC increasingly primary. Matrix moved auth to a separate OIDC-native service (MAS) ([Synapse config](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). Passkeys are uneven: Rocket.Chat lists FIDO2/WebAuthn MFA only as "planned for 2026" ([Rocket.Chat pricing](https://www.rocket.chat/pricing)).

For permissions, **Discord's model is the best specified to copy.** Permissions are a bitfield, and a member's base set is the union of `@everyone` and their roles. Channel overwrites then apply in a fixed order: everyone-deny, everyone-allow, role-deny, role-allow, member-deny, member-allow. Lacking `VIEW_CHANNEL` makes everything else irrelevant, and a timed-out member keeps only view and read-history ([Discord permissions](https://docs.discord.com/developers/topics/permissions)). Presented as named presets (Owner, Admin, Moderator, Member, Guest), the bitfield gives small teams simplicity and larger ones custom roles.

### Moderation: thin in open source

Moderation primitives are timeouts, kick/ban, slow mode with a bypass permission, pin as its own permission (Discord split out `PIN_MESSAGES` and `BYPASS_SLOWMODE` recently), 2FA requirements for moderators ([Discord permissions](https://docs.discord.com/developers/topics/permissions)), and user "report content", which Synapse rate-limits at 1/s with a burst of 5 ([Synapse config](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). Synapse's per-action token buckets (`rc_message` 0.2/s burst 10, `rc_login`, `rc_joins`, `rc_invites`, `rc_room_creation`, `rc_media_create`) are a ready template for abuse limits ([same](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). Slack reserves "flagged content" for Enterprise+ ([Slack pricing](https://slack.com/pricing)).

### Retention, export and compliance: retention is what mid-size self-hosters ask for

Synapse retention is per room and bounded by the admin: rooms set `m.room.retention`, the server sets `allowed_lifetime_min/max` and a default, daily purge jobs enforce it, and redacted content is kept seven days before purge ([Synapse config](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). Google Chat keeps auto-deleted messages for 30 days when no Vault rule applies ([Google Admin Help](https://support.Google.com/a/answer/13364888)). Mattermost Enterprise exports to Actiance and Global Relay ([Mattermost pricing](https://mattermost.com/pricing/)). One warning stands out. Mattermost's v11.3 "burn-on-read" messages shipped with two CVEs, one of which leaked content through a WebSocket deletion event ([v11.3 blog](https://mattermost.com/blog/mattermost-v11-3-is-now-available/); [CVE-2026-2578](https://vulert.com/vuln-db/CVE-2026-2578)). **Deletion and redaction events must never carry content.** The researchers note, from unverified background, that Slack's ZIP-of-JSON export is the de facto import format that Zulip, Mattermost and Rocket.Chat all read, which makes a Slack importer the cheapest migration path.

### Security and E2EE: only Matrix encrypts text by default, and everyone who does loses features

TLS plus encryption at rest is the norm; end-to-end encryption of text is rare. **Slack has no E2EE**; its EKM add-on keeps the master key in the customer's AWS KMS ([Slack Engineering](https://slack.engineering/engineering-dive-into-slack-enterprise-key-management)). **Teams encrypts only 1:1 calls and Premium meetings end to end**, and loses recording, captions and transcription when it does ([MS Learn](https://learn.microsoft.com/en-us/MicrosoftTeams/end-to-end-encrypted-meetings)). **Rocket.Chat** offers E2EE only for DMs, discussions and private channels, and encrypted messages drop out of search and audit and are unreadable to bots ([Rocket.Chat E2E](https://docs.rocket.chat/e2e-encryption)). Mattermost has no official message E2EE; a 2025 program with Qrypt has produced no release ([Qrypt announcement](https://business.mammothtimes.com/mammothtimes/article/gnwcq-2025-5-8-mattermost-and-qrypt-announce-joint-development-program-for-quantum-secure-end-to-end-encryption-collaboration-platform)). Zulip has none either, and conda-forge called it unsuitable for sensitive matters for that reason ([CFEP-23](https://github.com/conda-forge/cfep/blob/main/cfep-23.md)). **Matrix's pain is UX, not crypto.** MSC4153 now says encrypted to-device messages should not go to devices that are not cross-signed, which forces users to verify their own devices ([matrix.org](https://matrix.org/blog/2025/11/exclude-insecure-devices/)), and MLS in Matrix is still "ongoing work" in 2026 ([Matrix Conf 2026](https://cfp.2026.matrix.org/matrix-conference-2026/talk/8ZCYUQ/)). A single central Go server avoids Matrix's hardest problem, decentralised MLS. Opt-in E2EE for DMs and private channels, with documented loss of search, bots and export, is the realistic scope if E2EE is offered at all.

---

## Six layouts recur, and today's apps stack them as rail, list, stream, panel

**Before sharing.** About half of the images below are freely licensed (GPL, AGPL, Apache, MIT, CC BY-SA, CC0, public domain). The rest are fair-use Wikipedia images, vendor marketing images, university help-page images or Wayback copies of vendor pages. Even the "free" Commons screenshots of proprietary apps (Slack, Teams) show copyrighted UI. **Keep this report private** unless each image's rights are checked, and replace vendor images with your own wireframes before anything is published. [Sources and licences](#sources-and-licences) lists where every image came from.

### The short version: six layouts

Nearly every team chat client since 1989 uses one of six layouts or mixes them.

| # | Layout | First seen | Still used by |
|---|---|---|---|
| 1 | **The scrolling line.** One full-screen buffer of `time <nick> text`, a status bar and one input line; commands typed with `/` | ircII (1989) | irssi, senpai, iamb (with vim splits) |
| 2 | **Three panes, IRC style.** Channel tree or tabs on the left, text in the middle, nick list on the right, input underneath | mIRC (1995), XChat | HexChat, Quassel, WeeChat, gomuks TUI, discordo |
| 3 | **The room page.** A web page per room: a name column and a text column, a side column of who is here and files, a lobby of rooms | Campfire (2006) | HipChat, Flowdock, ONCE Campfire (as bubbles) |
| 4 | **The sidebar chat.** Workspace rail, coloured sidebar of channel and DM sections, channel header, avatar-grouped messages, composer, right panel for threads | Slack (2013–14) | Mattermost, Rocket.Chat, Discord, Element, Gitter, Pumble, Buzz |
| 5 | **The app rail / hub.** A narrow rail of *views* (Activity, Chat, DMs, Later) that swap the whole sidebar; filter chips over a unified list | Microsoft Teams (2017) | Slack 2023, new Teams, Google Chat, Element |
| 6 | **Topic- or thread-first.** Conversations are named threads; an Inbox of topics with unread counts, or titled threads read like a forum | Zulip (2012), Twist (2017) | Zulip, Twist, Teams Posts layout |

The shared core in 2026 is **rail → conversation list → header, stream and composer → optional right panel.** Clients differ mainly in how they show threads and how dense a message row is. The dated shifts behind the table: Campfire launched in February 2006 as "easy group chat for business" ([Signal v. Noise](https://signalvnoise.com/archives2/launch_campfire_easy_group_chat_for_business)). Slack's 2023 redesign added a tab rail of Home, DMs, Activity and Later, reaching organisations from December 2023 ([Slack help](https://slack.com/help/articles/16764236868755-An-overview-of-Slacks-new-design); [Stanford UIT](https://uit.stanford.edu/service/slack/redesign2023)). Teams' October 2024 "new chat and channels" merged chats, channels and meetings into one filtered list ([Microsoft adoption](https://adoption.microsoft.com/en-us/microsoft-teams/new-chat-and-channels-experience/)). All of these changes head the same way: an "everything unread, filtered" view on top of per-channel streams, with threads in a side panel.

### 1989–2005: IRC set the line and the channel

![ircII](chat-clients-report/screens/1993-ircii.png)
*ircII (1989; capture undated).* A greyscale terminal of `<nick> text` lines mixed with `***` server notices. A reverse-video status line shows time, nick, channel and modes, and the input line sits under it. One window, one channel, no lists. This is layout 1, and it is still the floor every TUI is built on.

![mIRC](chat-clients-report/screens/2000s-mirc.png)
*mIRC (1995; shown: a 2000s version).* A Windows MDI frame: a treebar of servers and channels, a channel window with the topic in its title bar, coloured server text, and a nick list on the right with `@` operators on top. The three-pane IRC frame (layout 2) starts here.

![XChat 2.8](chat-clients-report/screens/2008-xchat-2.8.png)
*XChat 2.8 (2007).* A GTK window with channel tabs, a topic bar, a right-aligned nick column, a user list with op/voice buttons, and a nick button beside the input.

![HexChat 2.16](chat-clients-report/screens/2021-hexchat-2.16.png)
*HexChat 2.16 (2021).* The XChat layout today: channel tree, `[HH:MM:SS]` timestamps, per-user nick colours, joins and parts in grey, user list on the right.

![Quassel 0.14](chat-clients-report/screens/2022-quassel-0.14.png)
*Quassel 0.14 (2022).* Dark theme: network and channel tree with unread highlights, a topic bar, three-column messages (time, nick, text), and a nick list grouped by ops and voiced users.

### 2006–2013: Campfire put the room on the web

![Campfire room transcript, 2006](chat-clients-report/screens/2006-campfire-room-highlight.gif)
*Campfire (2006), room transcript.* A two-column table: a bold, right-aligned name column and the text, timestamps as rows of their own, highlighted rows in pale yellow. It is IRC's nick column rendered in HTML.

![Campfire lobby, 2006](chat-clients-report/screens/2006-campfire-lobby.gif)
*Campfire (2006), Lobby.* Room cards with the name as a big link, "Active 2 minutes ago", the topic, and the people in the room with guests marked.

![Campfire room, 2007](chat-clients-report/screens/2007-campfire-room.png)
*Campfire (2007), full room.* Room tabs across the top (Lobby, All Talk, Files & Transcripts), the name|text transcript with inline image previews and uploads, a wide input with "Send message", and a right column for the topic, "Who's here", the guest-access link and recent files. That right column was the first "details panel".

![HipChat room](chat-clients-report/screens/2010-hipchat-room.png)
*HipChat (2010).* An annotated marketing image: lobby and room tabs with a lock for private rooms, a name column, monospaced pasted code, an inline image preview, and a people column where yellow means idle.

![Flowdock](chat-clients-report/screens/2013-flowdock-mac.png)
*Flowdock (2013, Mac app promo).* A team inbox column of integration events (GitHub, Zendesk) as colour-coded cards beside the chat column. An early version of today's "Activity" plus bot feed. The image is small and hard to read.

![Gitter](chat-clients-report/screens/2017-gitter.png)
*Gitter (2017).* A room rail, a wide stream with avatar-and-name grouping, and a column of people avatars.

### 2014–2022: the sidebar chat becomes the default

![Slack classic, Dracula theme](chat-clients-report/screens/2018-slack-classic-dracula.png)
*Slack, classic (about 2018–2020, Dracula theme).* The canonical layout 4. A dark workspace rail with ⌘1–⌘7 labels; a sidebar with "All Threads" and a CHANNELS section; a header with name, star, member count, pins, topic, call, details and search; centred date dividers; avatar-grouped messages with bold names and grey times; a bordered "Message #general" composer.

![Mattermost 2016](chat-clients-report/screens/2016-mattermost.png)
*Mattermost (2016).* A team name panel and a sidebar of CHANNELS / PRIVATE GROUPS / DIRECT MESSAGES over a plain stream.

![Mattermost reply thread](chat-clients-report/screens/2019-mattermost-reply-thread.png)
*Mattermost (2019).* The channel with a right-hand reply panel: the side-thread model in its first common form.

![Rocket.Chat](chat-clients-report/screens/2017-rocketchat.png)
*Rocket.Chat (2017).* A dark sidebar (Channels, Private Groups, Direct Messages), a channel header with topic, a red announcement banner, avatar-grouped messages and a composer.

![Discord](chat-clients-report/screens/2020-discord.png)
*Discord (about 2020), Friends/Home view.* The server rail on the far left, DMs, "Add Friend", and an "Active Now" column. This image does not show a server's channel list or member list; no free image of that view was found.

### 2017–2026: the app rail turns the sidebar into views

![Teams classic](chat-clients-report/screens/2017-microsoft-teams-classic.png)
*Microsoft Teams, classic (2017).* Low resolution. A purple app rail, a teams-and-channels tree, a channel's Posts tab beside a Planner tab, and a conversation panel. This is the origin of layout 5.

![New Teams web](chat-clients-report/screens/2023-microsoft-teams-new-web.png)
*New Teams, web (2023, personal edition).* The app rail (Activity, Community, Chat, Calendar), a Chat list with a "Recent" section, a chat with Chat / Files / Photos tabs, your own messages in right-aligned grey bubbles, and a composer with a formatting toolbar.

![Slack 2023 redesign, annotated](chat-clients-report/screens/2023-slack-redesign-annotated.png)
*Slack 2023 redesign (Stanford UIT annotation).* The tab rail (Home, DMs, Activity, More, avatar, create) beside the workspace sidebar (Threads, Drafts & sent, channel sections, DMs, Apps), with numbered callouts.

![Slack 2023 Home filter](chat-clients-report/screens/2023-slack-home-filter.png)
*Slack 2023, Home filter.* All activity / Unreads only / Mentions only / custom by section, and Everyone vs external people. Filter chips over one list are the 2023 answer to sidebar overload.

![Slack 2023 DMs tab](chat-clients-report/screens/2023-slack-dms-tab.png)
*Slack 2023, DMs tab.* "Find a DM" and an Unreads toggle; DMs from every workspace in one list ([Stanford UIT](https://uit.stanford.edu/service/slack/redesign2023/sidebar)).

![Slack 2023 launch: sidebar](chat-clients-report/screens/2023-slack-launch-sidebar.png)
*Slack 2023 launch GIF still: workspace switcher and sidebar.*

![Slack 2023 launch: tab rail](chat-clients-report/screens/2023-slack-launch-tab-rail.png)
*Slack 2023 launch GIF still: tab rail.* DMs, Activity, Later, More, search and "+", next to Activity cards with reaction chips.

![Slack 2023 create menu](chat-clients-report/screens/2023-slack-redesign-create-menu.png)
*Slack 2023, the "+" create menu.* Message, Canvas, Huddle, Channel.

![Google Chat Home](chat-clients-report/screens/2021-google-chat-home.png)
*Google Chat (2021), Home.* A left nav of Shortcuts (Home, Mentions, Starred), Direct messages, Spaces and Apps, with the Home welcome page.

![Google Chat space](chat-clients-report/screens/2021-google-chat-space.png)
*Google Chat (2021), a space.* Chat / Files / Tasks tabs, an empty state and the composer.

![Element 1.12](chat-clients-report/screens/2023-element-1.12.webp)
*Element Web/Desktop 1.12 (2023).* A space rail of round icons with badges, a Home list with filter chips (Unreads / People / Rooms), a room header with a member avatar stack, bridged-feed cards, collapsed membership events, Yesterday/Today dividers, and a "Send an unencrypted message…" composer that makes the encryption state visible.

### Topic-first: Zulip and Twist make the conversation the object

![Zulip light](chat-clients-report/screens/2025-zulip-light.png)
*Zulip (2025), light.* VIEWS icons, DIRECT MESSAGES, then CHANNELS with their topics nested and indented, each with an unread count. The header is a breadcrumb ("general › moving to Zulip"), and reaction chips carry names.

![Zulip dark](chat-clients-report/screens/2025-zulip-dark.png)
*Zulip (2025), dark.* The same screen in the dark theme: one layout, two themes.

![Zulip topic view](chat-clients-report/screens/2025-zulip-topic-view.png)
*Zulip (2025), topic view.* A recipient bar per topic, code blocks, LaTeX, a reaction chip, and a composer marked "Message / Drafts".

![Zulip Inbox](chat-clients-report/screens/2025-zulip-inbox.png)
*Zulip (2025), Inbox.* "Overview of your conversations with unread messages": pinned and other channels, each topic a row with its unread count. This is the strongest model for the "what needs me" view.

![Zulip demo, older](chat-clients-report/screens/2023-zulip-demo.png)
*Zulip (8.x or earlier).* Streams in the sidebar and stream › topic recipient bars before the 2024 rename of streams to channels.

![Twist thread](chat-clients-report/screens/2022-twist-thread.jpg)
*Twist (2022).* A sidebar of Search, Inbox, Saved, Messages and Channels. The thread reads like a document: a large title, "64 participants · #Product Launch", a first post with reactions, replies below, and a mobile "Inbox Zero" screen overlaid.

### The counter-example and the 2026 defaults

![ONCE Campfire room](chat-clients-report/screens/2024-once-campfire-room.png)
*ONCE Campfire (2024), "All Talk".* Rounded bubbles with avatar, name and time, your own on the right. Centred date pills, reaction chips with avatars, a minimal composer (search, attach, format, send), and the rooms as pills in a right column. The deliberate minimum: one column, almost no chrome.

![ONCE Campfire dark with thread](chat-clients-report/screens/2024-once-campfire-dark-thread.png)
*ONCE Campfire (2024), dark theme with threaded replies.*

![ONCE Campfire mobile](chat-clients-report/screens/2024-once-campfire-mobile.png)
*ONCE Campfire (2024), mobile.* Room, room members and profile on three phone screens, delivered as a PWA.

![Pumble desktop](chat-clients-report/screens/2026-pumble-desktop.webp)
*Pumble (2026).* The clearest "full Slack-like" layout in the set. The sidebar has Threads, Direct messages, Mentions & reactions, Saved, Drafts & scheduled, then Favorites / Channels / DMs. Messages carry a "4 replies · Last reply today · View thread" footer, a calendar app card has Yes/Maybe/No buttons, and the composer shows a full toolbar and "Eric is typing". The right Thread panel has its own composer with "Also send to #marketing". This is the baseline a new app will be compared against.

![Buzz channel and thread](chat-clients-report/screens/2026-buzz-channel-thread.png)
*Buzz by Block (July 2026), channel with thread.* A light sidebar with search, Inbox, Agents, grouped sections and unread dots. The channel header has member, huddle and settings buttons, a centred "NEW" divider marks unread, and messages carry reaction and reply chips.

![Buzz channel with agents](chat-clients-report/screens/2026-buzz-channel-agents.png)
*Buzz (2026), agents at work in #engineering.* The sidebar has Inbox, Projects and Agents above sections ("The Hive", "Product", "Launch Swarm"). Agent members (Bumble, Fizz, Honey) are @-mentioned with robot-icon chips, hand work to each other, and post PR cards inline, while a "28 new messages" pill sits at the top of the stream. This is the clearest picture of "agents as members".

### Mobile: the bubble column

![Element X composer](chat-clients-report/screens/2023-element-x-composer.png)
*Element X (mobile, 2023).* A bubble with a reply quote and a rich-text composer with a formatting bar (B, I, U, S, lists, send) above the keyboard.

### Terminal clients keep the IRC frame and add borders and splits

![irssi 1.2](chat-clients-report/screens/2019-irssi-1.2.png)
*irssi 1.2.3 (2019).* One window: topic line, `HH:MM <nick>` lines, a blue status bar with the activity list (`[Act: 2,3]`), and the input line.

![WeeChat 3.4](chat-clients-report/screens/2022-weechat-3.4.png)
*WeeChat 3.4 (2022).* A numbered buflist with highlights coloured, chat lines with time, right-aligned nick and a `│` separator, a nicklist, title and status bars, and the input. The best single model for the TUI.

![wee-slack in WeeChat](chat-clients-report/screens/2018-wee-slack-weechat.gif)
*wee-slack (2018), animated.* Slack driven from WeeChat.

![wee-slack vs Slack web](chat-clients-report/screens/2018-wee-slack-vs-slack-web.png)
*wee-slack vs Slack web (2018).* WeeChat on top and the Slack web client below, showing the same #test channel. Slack's typing indicator appears in WeeChat's status bar: the same information architecture in two densities.

![zulip-terminal](chat-clients-report/screens/2022-zulip-terminal.png)
*zulip-terminal (2022).* Views and streams on the left, stream › topic recipient headers in the centre, users with presence on the right, and a footer of key hints.

![gomuks 0.2.4 TUI](chat-clients-report/screens/2022-gomuks-0.2.4.png)
*gomuks 0.2.4 TUI (2022, Go).* A room list grouped by tags, the timeline, a member list and the input line.

![gomuks web](chat-clients-report/screens/2025-gomuks-web.png)
*gomuks web (2025).* After the rewrite, the same Go backend drives a web UI with a room list, timeline and member panel.

![iamb room](chat-clients-report/screens/2024-iamb-room.png)
*iamb (2024), room.* A box-bordered window titled with the room, a date line, coloured `@user:server` senders, wrapped text, `[HH:MM:SS]` at the right, read-receipt initials in the margin, and a vim `-- INSERT --` line.

![iamb split](chat-clients-report/screens/2024-iamb-split.png)
*iamb (2024), split.* Two rooms in horizontal splits, which is how a thread or topic can sit beside its channel in a terminal.

![iamb demo](chat-clients-report/screens/2024-iamb-demo.gif)
*iamb demo (2024), animated.*

![senpai](chat-clients-report/screens/2024-senpai.png)
*senpai (2024, Go).* A narrow channel list with unread markers, time, right-aligned coloured nick and text, a member list, and highlighted mentions.

![discordo](chat-clients-report/screens/2025-discordo.png)
*discordo (2025, Go).* A guild/channel tree, messages in a bordered pane with inline image previews, and the input at the bottom.

### The building blocks every era repeats

Across all 52 images the same parts recur, and they map directly onto all three planned clients. The **workspace rail** (Slack's ⌘-numbered squares, Element's round space icons, Discord's server rail) became a **tab rail of views** in Slack 2023 and Teams. **Sidebar sections** collapse with arrows and a "+" (Slack, Pumble, Buzz); Zulip nests topics under channels; Element, Slack and Teams put **filter chips** over a unified list. The **channel header** carries name, topic, member count, call, pins, details and search; Zulip uses a channel › topic breadcrumb. **Message rows** come in three densities: compact one-line (IRC, Campfire 2006, every TUI), cozy avatar-grouped (Slack, Zulip, Pumble, Buzz), and bubbles (Teams personal, ONCE Campfire, mobile). The **thread side panel** has its own composer and an "also send to channel" checkbox. **Unread markers** (a centred NEW divider, date dividers, per-conversation counts, bold or coloured buffers) appear in every era, as do **reaction chips** and **presence dots**. Every client that has themes offers dark and light versions of the same layout. One information architecture (rail → list → stream → panel) can drive the TUI as WeeChat-style buflist | stream | nicklist and the GUI and WUI as layouts 4 and 5.

---

## The server is a resumable event queue over a boring database

### Real-time delivery: copy Zulip's queue, add idempotent sends

The cleanest pattern to copy is **Zulip's event queue**. A client registers and gets a `queue_id` and an initial `last_event_id`, fetches initial state, and then long-polls for events, acknowledging with `last_event_id` on each request so the server can drop everything at or below it. The docs call this exactly-once delivery across network failures ([Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)). Initial state is race-free because the queue is created *before* the state is fetched, and queued events are then applied to that state. A test helper checks that stale state plus events equals fresh state. Message bodies are excluded from initial state and fetched lazily. Heartbeats go out about every 45 seconds to survive NATs that drop connections idle for 60 seconds. Queues expire after 10 idle minutes, and a returning client gets "queue not found" and reloads. Events are emitted only after the database transaction commits (`send_event_on_commit`). **The whole delivery layer is about 2,000 lines** ([same](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)).

Matrix's draft Simplified Sliding Sync (MSC4186) is the same idea at a larger scale. Server-maintained, activity-sorted room lists with filters and range windows come back with a `pos` token; unchanged fields are omitted; `M_UNKNOWN_POS` forces a restart ([MSC4186](https://github.com/matrix-org/matrix-spec-proposals/blob/erikj/sss/proposals/4186-simplified-sliding-sync.md)). Slack's architecture shows where scale takes you. Stateful in-memory Channel Servers are consistent-hashed (about 16 million channels per host at peak), and Gateway Servers hold per-user WebSocket subscriptions per region. A send goes client → API → admin server → channel server → every subscribed gateway, in about 500 ms worldwide. Typing indicators take the same path but are never stored ([Slack Engineering](https://slack.engineering/real-time-messaging/)). Discord's session processes fan out from guild processes. Large guilds of about 30,000 concurrent users fell behind until Discord grouped sends by node ("Manifold"), and a semaphore built on `ets.update_counter` protected registries from reconnect stampedes ([Discord blog](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)).

The send pipeline needs a client-generated ID. Zulip's client renders a local echo with a temporary ID of the highest seen ID plus 0.01, so it sorts correctly and can never collide with a real ID. It sends `queue_id` and `local_id`, and the server echoes `local_message_id` in the event so the sender can swap the echo for the real message ([Zulip: sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)). Matrix scopes transaction IDs to one device and one endpoint, and requires the server to return the *same response* on a retry ([Matrix spec](https://spec.matrix.org/latest/client-server-api/)). **For the Go daemon: a unique constraint on (device_id, client_id) in the messages table turns at-least-once transport into exactly-once effect, durably, without a cache window.** Add a per-channel monotonic sequence for gap detection, and serve the event queue over WebSocket with a long-poll fallback (Tinode does the same, [tinode/chat](https://github.com/tinode/chat)), so a TUI or a shell-script bot can use plain HTTP.

### Data model: monotonic IDs, cursor pagination, edits as rows

Every system uses time-sortable IDs. Discord uses snowflakes and partitions messages by (channel_id, time bucket) ([Discord storage](https://discord.com/blog/how-discord-stores-trillions-of-messages)); Zulip uses a global monotonic integer, which its local-echo trick depends on ([Zulip](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)). **Pagination is always by ID cursor, never by offset.** Slack's history is a warning about the shard key. Sharding MySQL by workspace caused hot spots and shard-wide outages, so Slack moved to Vitess sharded by channel ID over 2017–2020, reaching 2.3M QPS with a 2 ms median ([Slack Engineering](https://slack.engineering/scaling-datastores-at-slack-with-vitess/)). At single-server scale a `BIGINT` identity column in SQLite or Postgres is enough. Snowflakes or ULIDs only matter for multi-writer clusters, and should be sent as strings to JavaScript. The researchers' suggested schema is `messages` (with `thread_root_id` or a topic key, raw and rendered content, `client_local_id`), a separate `message_edits` table so edit history is queryable, `reactions` keyed on (message, user, emoji), `channel_members` holding `last_read_message_id` and `mention_count`, and content-addressed `attachments`.

### Read state: one pointer per channel, flags only where sparse

There are two models. **Zulip writes one `UserMessage` row per recipient per message**, a 32-bit flag field for read, starred, mentioned and so on, which makes the per-recipient write the main cost of sending. Before Zulip "soft-deactivated" users idle for weeks, send latency was about 1 s per 2,000 subscribers; after, a 5,000-subscriber channel with 500 active users delivers in a couple hundred milliseconds ([Zulip: sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)). **Discord keeps one Read State per user per channel** with atomically updated counters, cached in an LRU and committed to Cassandra 30 s after each update. Its Go version suffered latency spikes from the forced two-minute GC scanning a huge pointer-heavy heap, and was rewritten in Rust in 2019 ([Discord blog](https://discord.com/blog/why-discord-is-switching-from-go-to-rust)). That lesson applies only at Discord scale, and modern Go's `GOMEMLIMIT` and pointer-free structures mitigate it. The pointer model makes mark-read one `UPDATE` and unread counts a capped `COUNT(*) WHERE id > last_read`. Per-message flags are better for Zulip-style "mark this topic read". **A hybrid fits a topic-capable app: a read pointer per (user, channel, thread) plus sparse rows for mentions, stars and saved items.** A `read_state` event to the user's other sessions keeps every device in sync.

### Search: the database's own full-text index

Every small-footprint competitor uses the database's own full-text search. Zulip uses Postgres FTS, indexing in the background after delivery, with PGroonga as the experimental route to CJK ([Zulip FTS](https://zulip.readthedocs.io/en/latest/subsystems/full-text-search.html)). Synapse uses a tsvector on Postgres and an FTS table on SQLite with one shared query syntax ([synapse#11635](https://github.com/matrix-org/synapse/issues/11635)). **Campfire uses SQLite FTS5**, quotes every user term so stray syntax cannot break queries, and filters by room membership after probing the newest 1,000 matches ([searchable.rb](https://raw.githubusercontent.com/basecamp/once-campfire/main/app/models/message/searchable.rb)). That post-filter can miss results for users in a few rooms of a large server, so the membership filter belongs inside the SQL. **Mattermost retired its embedded pure-Go Bleve engine in v11.4 (February 2026)** for stability reasons, and recommends database search below about 2–3 million posts and Elasticsearch/OpenSearch above ([Mattermost deprecated features](https://docs.mattermost.com/product-overview/deprecated-features.html); [config](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)). That is the only primary data point on Bleve in production, and it is a caution. SQLite FTS5's trade-offs are documented ([sqlite.org](https://www.sqlite.org/fts5.html)). `unicode61` is the default tokenizer. `trigram` gives substring search but cannot match terms shorter than 3 characters, which is a problem for Chinese and Japanese. On 1,636 MiB of email, `detail=full` built a 743 MiB index against 134 MiB for `detail=none`, at the cost of phrase queries. **CJK is the weak spot everywhere.** The design that follows is a `SearchBackend` interface with FTS5 and Postgres implementations. Operators (`from:`, `in:`, `has:`, `before:`) are parsed in Go into indexed SQL predicates, and only the free-text remainder goes to FTS.

### Files: a blob interface, authenticated media, and an SSRF-proof unfurler

Mattermost, Zulip, Rocket.Chat and Synapse all offer local disk plus S3-compatible storage behind one setting, and all warn that local disk does not scale past one node. **Switching drivers needs a migration command, not a config flip**: Rocket.Chat files uploaded before a storage change become unavailable ([Rocket.Chat docs](https://docs.rocket.chat/file-upload)), and Zulip ships `transfer_uploads_to_s3` ([Zulip upload backends](https://zulip.readthedocs.io/en/latest/production/upload-backends.html)). Zulip keeps auth-required uploads and public avatars in separate buckets. Synapse is the best reference for the hard parts ([Synapse config](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)). It precomputes five thumbnail sizes, refuses to thumbnail images over 32 megapixels (decompression bombs), and supports configurable local and remote media lifetimes. Its URL previews are off by default and cannot be enabled without an explicit IP deny-list covering loopback, RFC 1918, CGNAT, link-local and the IPv6 equivalents. **Matrix moved all media behind authentication in v1.11**, and matrix.org froze unauthenticated media on 4 September 2024; the stated downside is that pasted media URLs stop working outside the room ([Matrix.org](https://matrix.org/blog/2024/06/26/sunsetting-unauthenticated-media/)). For Go: a `BlobStore` interface with content-addressed local and S3 drivers; membership-checked downloads (or short-lived presigned URLs); fixed thumbnail sizes with a pixel cap; and an unfurler whose dialer `Control` hook rejects deny-listed IPs at connect time, which also defeats DNS rebinding. Tinode already moves large objects out of band through local or S3 "media handlers" ([tinode/chat](https://github.com/tinode/chat)).

### Scaling: one box first, a pub/sub bus second, hashing last

Self-hostable products start on one box. **Campfire is a Rails app on SQLite on one machine** ([Railway template](https://railway.com/deploy/campfire--campfire)). Zulip publishes events from Django to Tornado over RabbitMQ, and Tornado persists its queues across restarts ([Zulip](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)). Mattermost clusters stateless app nodes that share a database and file store and gossip on port 8074, and every node's kernel limits must be raised for WebSocket counts ([Mattermost HA](https://docs.mattermost.com/configure/high-availability-configuration-settings.html)). Consistent-hash ownership of channels arrived only at Slack and Discord scale. **Presence is expensive everywhere.** Slack sends presence only for users visible on screen ([Slack](https://slack.engineering/real-time-messaging/)), and Discord's presence services can crash and rebuild within minutes without dropping sessions ([Discord](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)). Slack's Flannel edge cache shows why boot must be lazy for large teams: a slimmed boot payload plus on-demand user and channel queries cut boot size 7x for a 1,500-user team and 44x for a 32,000-user team ([Slack Flannel](https://slack.engineering/flannel-an-application-level-edge-cache-to-make-slack-scale/)). The phasing for this app is one Go binary with an in-process hub first. Second, stateless nodes plus a bus (NATS is Go-native and embeddable; Postgres LISTEN/NOTIFY, sending IDs rather than bodies). Third, channel ownership by hash, only if ever needed. Presence stays in memory and is rebuilt from live connections.

### API and versioning: Zulip's feature level

**Zulip's integer `API_FEATURE_LEVEL` is the cleanest versioning model for a multi-client server.** It is bumped on every API change, clients branch on it, and `client_capabilities` flags at registration let old clients keep old event formats. Event schemas are defined once and drive both tests and OpenAPI docs ([Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)). With three first-party clients, one schema source with generated types for Go and TypeScript is the cheapest way to keep them in step. REST plus JSON for commands and a single event stream for push is enough. Tinode shows protobuf/gRPC side by side with JSON for those who want it ([tinode/chat](https://github.com/tinode/chat)).

### Go projects to learn from, and their licences

| Project | What to learn | Status and licence |
|---|---|---|
| **Mattermost** (Go server, React web) | Plugins as separate processes via go-plugin RPC; cluster broadcast; Calls `rtcd` on Pion; settings surface | Production-proven; open core, study rather than copy ([plugins](https://developers.mattermost.com/integrate/plugins/); [rtcd](https://github.com/mattermost/rtcd)) |
| **gomuks** (Go, Matrix) | Backend/frontend split: one Go backend embedded as SDK, WASM or remote "bouncer"; web, Electron, Android and TUI frontends | Active; AGPL-3.0; TUI lags the web UI after the rewrite ([gomuks](https://github.com/gomuks/gomuks)) |
| **soju + senpai** (Go, IRC) | Stateless TUI over a server that owns history (CHATHISTORY), read markers, network list and file hosting | Active; soju AGPLv3, senpai ISC ([soju](https://github.com/emersion/soju); [senpai](https://github.com/delthas/senpai)) |
| **Tinode** (Go) | JSON/WebSocket + long-poll + gRPC transports; multiple DB adapters; out-of-band media | "Beta-quality"; server GPL-3.0, clients Apache-2.0 ([tinode/chat](https://github.com/tinode/chat)) |
| **LiveKit / Pion** (Go) | SFU for calls; JWT-gated rooms as in Element Call | LiveKit Apache-2.0 per research notes ([lk-jwt-service](https://github.com/element-hq/lk-jwt-service)) |
| **Dendrite** (Go, Matrix) | Homeserver design | Maintenance mode, security fixes only; moved to element-hq in 2024 ([README mirror](https://github.amrom.workers.dev/skaschimer/dendrite/blob/main/README.md)) |
| **discordo** (Go TUI) | tview-style bordered layout, keyring token storage, TOML keymaps | Active, ToS-risky for Discord ([discordo](https://github.com/ayn2op/discordo)) |

GPL and AGPL code (Tinode server, gomuks, soju, Dendrite) should be studied for design, not copied, if the new server wants a permissive licence. Campfire's Rails code is MIT ([DHH](https://world.hey.com/dhh/once-again-3e99f755)) and readable as a reference for a minimal single-box product.

---

## Clients should be thin views over a server that owns state

### The terminal client landscape: daemon-backed survivors and dead proprietary clients

| Client | Network / language | Status | Lesson |
|---|---|---|---|
| WeeChat + relay `api` | IRC and scripts / C | Active (relay doc v4.10.2) | REST plus WebSocket push with **hotlist and completion as server resources**, TOTP, zstd ([WeeChat relay API](https://weechat.org/files/doc/stable/weechat_relay_api.en.html)) |
| senpai + soju | IRC / Go | Active | Stores no logs; read markers synced across clients via `draft/read-marker` ([soju v0.5.0](https://github.com/emersion/soju/releases/tag/v0.5.0)) |
| gomuks terminal | Matrix / Go | Experimental after rewrite; legacy kept until parity | Parity across frontends needs deliberate investment ([FreeBSD review](https://reviews-dev.freebsd.org/R11:7c268940c3e894df35bb5d29f101a77e96bcb312)) |
| iamb | Matrix / Rust | Active | Vim modal keys, splits, threads, sixel/Kitty/iTerm2 images with half-block fallback ([lib.rs](https://lib.rs/crates/iamb)) |
| zulip-terminal | Zulip / Python | Maintained, official | Mirrors web shortcuts; numbered "footlinks"; explore mode that doesn't mark read; no admin, no i18n ([zulip-terminal](https://github.com/zulip/zulip-terminal)) |
| wee-slack | Slack / Python | Alive | Unofficial tokens "may stop working at any time"; OAuth mode lacks synced thread read markers ([wee-slack](https://github.com/wee-slack/wee-slack)) |
| catgirl (+ pounce) | IRC / C | Maintained | TLS-only minimalism with a companion bouncer ([catgirl](https://git.causal.agency/catgirl/about/catgirl.1)) |
| discordo | Discord / Go | Active, "heavily work-in-progress" | Third-party clients violate Discord ToS ([discordo](https://github.com/ayn2op/discordo)) |
| weechat-matrix(-rs) | Matrix | Stalled since about mid-2023 | Maintainer burnout ([issues](https://github.com/poljar/weechat-matrix/issues)) |
| slack-term, cordless | Slack, Discord / Go | Dead | Cordless closed after Discord banned its author's account ([HN](https://news.ycombinator.com/item?id=25684953)) |

The pattern is stark. **Terminal clients for closed networks die from upstream hostility; terminal clients over a cooperative server last.** Owning the protocol removes the first cause of death. The WeeChat relay `api` is the most directly reusable reference. Its resources (buffers with lines and nicks, hotlist, input, completion, sync) mean a remote UI reuses server-side tab completion and activity ranking instead of reimplementing them. IRCv3 `CHATHISTORY` (BEFORE, AFTER, LATEST, AROUND, BETWEEN, and TARGETS for "conversations by latest activity") is a compact spec of exactly the history queries a thin client needs ([IRCv3](https://ircv3.net/specs/extensions/chathistory)). gomuks shows the risk on the other side: after its rewrite **the TUI lagged the web UI badly**, so three-client parity needs a shared view-model layer or a deliberate budget.

### Layout and keyboard conventions: rail, list, stream, panel; Ctrl+K and "next unread"

The vendors converged on a narrow rail (Home / DMs / Activity / Later), a sectioned list, the stream, and a right panel for threads or details. Slack's Activity tab consolidates mentions, thread replies, reactions and app notifications into what Slack calls "a single unified inbox" ([Slack blog](https://slack.com/blog/transformation/change-management-playbook-ui-rollouts)). Zulip offers three top-level views: Inbox (`Shift+I`), Recent conversations (`T`) and Combined feed (`A`) ([Zulip shortcuts](https://zulip.com/help/keyboard-shortcuts)). Teams made its merged list optional and let users switch back ([Microsoft Support](https://support.microsoft.com/en-us/topic/d1036ef9-8295-41e4-848a-cb92e3431912)). Slack's mandatory 2023 redesign drew enough frustration for the press to publish coping guides ([Fast Company](https://www.fastcompany.com/90974178/got-the-slack-redesign-try-these-tips)). **Make layout changes opt-out, and back the "what needs me" view with a server API so all three clients show the same list.**

The keyboard table stakes come from Slack: Ctrl/Cmd+K quick switcher, jump to latest unread, Alt+Shift+↑/↓ for previous/next unread conversation, Up in an empty composer to edit your last message, Esc to mark read, Shift+Esc to mark everything read, Shift+Enter for a newline, F6 to cycle landmarks ([Slack shortcuts](https://slack.com/help/articles/201374536-Slack-keyboard-shortcuts)). Zulip's single-key, Gmail-style map is richer and translates directly to a TUI. `N` jumps to the next unread topic, `P` to the next unread DM, `J/K` move between messages, `R` replies, `C` starts a new topic, `E` edits, `I` opens the actions menu, `?` lists all keys, the send key (Enter or Ctrl+Enter) is a user setting, and **Esc saves the compose box as a draft** rather than discarding it ([Zulip shortcuts](https://zulip.com/help/keyboard-shortcuts)). zulip-terminal mirrors these keys ([zulip-terminal](https://github.com/zulip/zulip-terminal)), and wee-slack adds `s/old/new/` edits ([wee-slack](https://github.com/wee-slack/wee-slack)). One canonical keymap shared across TUI, GUI and WUI, plus server-side completion for @mentions, :emoji: and /commands, gives users the same muscle memory everywhere. In the TUI, the hotlist priority (highlight > DM > message > join/part) is a compact "what needs me", and the same ranking can drive GUI badges.

### Offline and send pipeline: a per-channel outbox that can wedge

The mature client pattern is matrix-rust-sdk's send queue, which Element X uses ([send_queue docs](https://matrix-org.github.io/matrix-rust-sdk/matrix_sdk/send_queue/index.html)). Each room has an **ordered, persisted queue** reloaded at startup, and a local echo is shown immediately. Errors retry a few times; an unrecoverable error marks the request **"wedged"** and blocks later sends in that room until the user retries or aborts, which preserves ordering. Edits or aborts of still-local messages rewrite the local copy; once sent, it is "too late" and a separate edit or redaction goes out. Media uploads chain as dependent requests that inject the real URI. For this app that means a per-channel FIFO in SQLite (TUI, desktop) or IndexedDB (web) with states pending → sending → sent | failed | wedged. Resume works in two tiers: first by (`queue_id`, `last_event_id`); if the queue has expired, re-register and fetch each cached channel after its max ID, with a `limited` flag when the gap is too large. Edits and deletes travel as events so caches converge. Drafts sync server-side, keyed by (user, channel, thread) ([Zulip drafts API](https://zulip.com/api/create-drafts)).

The desktop technology choice is a trade. Wrapping the web client (Electron or a webview) gives parity for free; gomuks does this. But Electron carries roughly 100 MB of Chromium overhead by one blog estimate ([dev.to](https://dev.to/mohsen_karimi_3a93300f7c9/20-native-macos-apps-that-replaced-my-electron-bloat-for-good-4ia9)), and memory use is a recurring reason users seek native clients such as the stalled Qt-native Ripcord ([HN](https://hn.svelte.dev/item/20503158)). Halloy shows a native Rust GUI (iced) in production chat ([Halloy](https://halloy.chat/)). A native GUI is lighter but means a third UI codebase.

### Accessibility: the terminal can be the accessible client

Even large vendors are still fixing screen-reader basics. Slack's 2026 changelog adds ARIA labels, tablist semantics and a "Detailed Message View" that exposes every part of a message ([Slack accessibility changelog](https://slack.com/help/articles/50668520513939-Accessibility-changelog)), and Slack makes the message list a landmark of list items reachable with F6 ([AppleVis](https://applevis.com/comment/84422)). A 2023 WordPress accessibility test rated Element "marginally usable" for screen-reader and keyboard users, with no image alt text and few orientation aids ([make.wordpress.org](https://make.wordpress.org/accessibility/2023/08/07/matrix-test-results/)). **A university accessibility statement recommends terminal clients to blind users** because Element's web UI falls short ([h-da Element docs](https://code.fbi.h-da.de/its/element-docs/-/blob/6e21979649b04f5c075babbdb75ea364da72965b/content/accessibility/_index.en.md)). UK GDS publishes accessible-webchat patterns using live regions ([GDS](https://accessibility.blog.gov.uk/2016/12/09/patterns-for-accessible-webch)). For the GUI and WUI that means: the message list as a list or feed of list items; a throttled polite live region for new messages in the focused conversation; F6 landmark cycling; a per-message actions or detail view; an alt-text field on image upload; and support for reduced motion and forced colours. In the TUI, avoid constant redraws and never signal unread or highlight by colour alone.

### Internationalisation: plan it now, because TUIs usually skip it

The research found little primary material here. zulip-terminal explicitly lists an internationalised UI as unsupported and renders emoji as text ([zulip-terminal](https://github.com/zulip/zulip-terminal)), which is typical of terminal clients. Mattermost's loss of Bleve broke Japanese search for many installs until they reconfigured Postgres ([Zenn](https://zenn.dev/smikitky/articles/mm11-postgres-fulltext)), which shows that i18n reaches into the server too. The researchers' recommendations, which are inferences rather than sourced findings, are: shared message catalogs usable from Go and the web; per-message bidi isolation for mixed RTL/LTR text; UTC on the wire with the viewer's timezone (and the sender's local time on hover); emoji shortcodes with text fallback in the TUI; and grapheme-cluster width handling for wide characters and ZWJ emoji in terminal layout.

### What users complain about, and the design answer

The recurring complaints about Slack and Teams fall into four groups, and the evidence is mostly anecdotal. The first is **notification noise and fear of missing something**: app-store reviews cite phantom notifications and "bulky" threads ([Kimola](https://kimola.com/reports/unlock-insights-with-our-slack-user-feedback-analysis-app-store-us-155009)), and a Rutgers-reported survey of 2,000 US workers found a third reporting 10 or more interruptions a day ([Rutgers SMLR](https://smlr.rutgers.edu/news-events/smlr-experts-news/your-slack-messages-are-probably-stressing-out-your-co-workers)). The second is **missed thread replies** ([Product Hunt](https://www.producthunt.com/discussions/what-do-you-hate-most-about-slack)). The third is **forced redesigns** ([Fast Company](https://www.fastcompany.com/90974178/got-the-slack-redesign-try-these-tips)), and the fourth is **memory-heavy Electron clients** ([HN](https://hn.svelte.dev/item/20503158)). The design answers follow from earlier sections. Use one notification model (per conversation: all / mentions / none, plus follow-thread) computed on the server and shown in one Inbox. Make threads or topics whose unread state surfaces in that Inbox. Keep layout changes opt-in. Keep clients light, with the TUI as the extreme case.

---

## Ship a single-binary core first, and gate nothing that competitors gate

The tiering below follows from the evidence. Tier 1 is what users notice missing on day one and what the architecture must get right early because it is costly to retrofit: IDs, the event queue, read state, the thread key, permissions bits and external flags. Tier 2 is what 25–500-seat teams ask for next. Tier 3 is what the open-core vendors monetise and what takes years. The working assumption is one Go binary that contains the daemon and serves the WUI, with the TUI as the same binary's client mode, and the GUI as a decision for the review.

| Area | MVP (single binary, SQLite) | Next (team-ready) | Later (enterprise / scale) |
|---|---|---|---|
| Organisation | One org per install; public/private channels; DMs and group DMs; archive; per-user sidebar sections; announcement (who-can-post) setting | Multiple orgs per server; user groups | Shared channels between paired servers |
| Threading | Per-message thread key that can be named, renamed, moved and resolved; Inbox of unread threads/topics; follow with auto-follow | Topic/thread move across channels with redirects | Forum-style channel type |
| Messages | CommonMark + GFM rendered server-side; edit with history; delete; reactions; mentions incl. @channel; reply/quote; pins; server-synced drafts; configurable length | Scheduled send; reminders and "Later"; polls; custom emoji; message priority | Burn-after-read (threat-modelled) |
| Files | Upload endpoint; local content-addressed store; fixed thumbnails with pixel cap; membership-checked download | S3 driver with migration command; link unfurls with SSRF-safe dialer; per-channel files view | Virus-scan hook; content extraction for search |
| Search | SQLite FTS5 with in-SQL membership filter; `from: in: has: before: after: is:` operators | Postgres tsvector backend; trigram table for CJK/substring | External engine adapter |
| Read state | Read pointer per (user, channel, thread), mention counts, sparse star/saved rows; multi-device sync event; typing; in-memory presence | DM-only read receipts with a private mode | |
| Notifications | Server-side per-conversation levels, keywords, DND; Web Push (VAPID) for web/desktop; TUI highlight flag | Missed-message email with "seen on any device" check; UnifiedPush/ntfy for Android | Push relay with E2E-encrypted payloads for store apps |
| Calls | "Start call" link to an external provider | LiveKit or Pion SFU sidecar with JWT minting and coturn | Recording and transcription off-box; E2EE calls |
| Integrations | Bot accounts with scoped tokens; Slack-compatible incoming webhooks; outgoing webhooks and slash commands signed with HMAC and timestamp; bot event stream over WebSocket | Interactive-message schema with defined text fallback; MCP server and search API scoped by user permissions; agents as members | Out-of-process plugins (go-plugin or WASM); Matrix appservice bridge |
| Identity and permissions | Email+password, TOTP, invite links with expiry, domain-restricted sign-up; OIDC login; Discord-style bitfield behind Owner/Admin/Moderator/Member/Guest presets; session list with remote logout | WebAuthn/passkeys; guests (single/multi-channel); SAML; SCIM deactivation revoking sessions | LDAP; information barriers |
| Moderation and limits | Per-action token buckets (Synapse-style); kick/ban/timeout; slow mode; report content | Moderation queue; audit log | AutoMod-style filters |
| Governance | Documented JSON export; admin stats page | Slack-export import; retention policies (global + per-channel, admin-bounded); audit log streaming | Legal hold as retention exemption; compliance export (CSV/EML); data residency |
| Security | TLS; deletion events never carry content; authenticated media; content-free push option | Encryption at rest with external KMS (envelope) | Opt-in MLS E2EE for DMs and private channels with documented feature loss |
| Server and API | Zulip-style event queue (WebSocket + long-poll) with `last_event_id` resume; `(device_id, client_id)` idempotency; per-channel sequence; integer feature level; one event schema generating Go and TS types | Postgres option; lazy boot for large orgs | Multi-node via NATS bus; consistent-hash channel ownership only if needed |
| Clients | TUI (buflist | stream | members, hotlist, splits for threads); WUI served by the daemon; shared keymap; outbox with wedge state; server-side completion | Desktop GUI; compact/cozy/bubble densities; accessibility pass with screen-reader testing; i18n catalogs | Mobile (PWA first, then native once push is solved) |

Three items deserve emphasis because the competitive evidence makes them cheap differentiators. **OIDC, TOTP, WebAuthn, retention and export in the free core** contrasts directly with Mattermost's Entry caps and open-core SSO gating. **Agents as first-class members with an MCP surface** is where Buzz, Slack and Google are heading. **A first-class, documented client protocol** (event queue, history by cursor, read markers, drafts, completion) is what lets a small team ship three clients without the gomuks parity trap.

### Open design questions for the review

| # | Question | Options | Evidence leans toward |
|---|---|---|---|
| 1 | Threading model | Slack-style side threads; Zulip-style mandatory topics; a stored thread key rendered either way | Store a nameable/movable/resolvable key; default UI per client (side panel in GUI/WUI, named buffers in TUI). Decide whether a topic is *required*. |
| 2 | Unread storage | Read pointer per channel; per-message flags; pointer per (channel, thread) plus sparse flags | Hybrid pointer plus sparse flags |
| 3 | Default database | SQLite only; SQLite default with Postgres option; Postgres only | SQLite default (Campfire precedent), Postgres for larger installs; decide whether both are supported from v1 |
| 4 | Transport | WebSocket only; WebSocket + long-poll; also gRPC | WebSocket + long-poll; does goframework.io already provide a preferred transport? |
| 5 | Desktop GUI technology | Webview wrapper of the WUI; Electron; native Go toolkit | Depends on what goframework.io offers for GUI; parity versus memory trade-off |
| 6 | What the TUI owns locally | Stateless (senpai) or local SQLite cache and outbox | Local outbox at minimum; decide on offline reading |
| 7 | Identity model | Conventional accounts; Buzz-style keypair-signed events for humans and agents | Conventional accounts first; decide whether bots/agents get keypairs |
| 8 | E2EE | None; opt-in for DMs/private channels (MLS); everywhere | None in MVP, opt-in later, with documented loss of search, bots and export |
| 9 | Federation | Never; paired-server shared channels; Matrix interop | Guests first; Matrix interop if ever |
| 10 | Mobile and push | PWA with Web Push only; run a relay; UnifiedPush | PWA first; decide whether a relay is a business line |
| 11 | Calls | Links to Jitsi or similar; embedded or sidecar SFU (LiveKit/Pion) | Links in MVP; SFU sidecar next |
| 12 | Read receipts | None; DM-only; everywhere | DM-only with a private mode, or none (Mattermost and Zulip ship none) |
| 13 | Markup dialect | CommonMark+GFM; Slack mrkdwn compatibility | CommonMark+GFM, server-rendered |
| 14 | Edit/delete policy | Unlimited; admin time limits; edit history visible to all or admins | Admin-configurable limits, history visible |
| 15 | Plugin model | None; webhooks only; out-of-process RPC; WASM | Webhooks and bot API first; out-of-process later |
| 16 | Licence | Permissive (MIT/Apache); AGPL | Affects whether GPL/AGPL references can be reused (they cannot, if permissive) |
| 17 | Message density in GUI/WUI | Cozy only; compact + cozy; plus bubbles | Compact and cozy; TUI always compact |
| 18 | Import path | Slack export; Mattermost/Zulip; none | Slack export first (de facto format, unverified) |

---

## Conclusion

The research changes the framing of the build. A team chat app is no longer defined by its feature list, which is a commodity that Campfire shows can be very small. It is defined by three invisible contracts: how the server resumes a client after a gap, how it stores who has read what at thread granularity, and how it names the thing a reply belongs to. Get those right in the first schema and the TUI, GUI and WUI are interchangeable views. Get them wrong and the result is Mattermost's CRT unread resurrection, Matrix's threaded-receipt bugs or gomuks's lagging TUI. The single-binary, SQLite-first approach is not a compromise; it is how the most loved recent entrant (Campfire) and the most coherent self-hoster (Zulip's queue in 2,000 lines) were built.

The market gap is also clearer than expected. The open-core vendors now monetise exactly the features small and mid-size teams need (SSO, retention, push, calls at scale, AI), and Mattermost's message cap provoked visible backlash. Meanwhile Slack is throttling third-party history access just as AI agents need it, and Buzz is betting that agents belong in the member list. A Go daemon that ships an uncapped identity-and-governance core, a documented thin-client protocol and agent membership with permission-scoped MCP access would stand apart. Mobile push is the one area where self-hosting has no clean answer, and it deserves an explicit decision rather than a default.

---

## Sources and licences

"No licence stated" means the page gives no licence; the image is the copyright of its publisher or the software's maker and is here for private reference. Image years are the capture or version year where known; for `1993-ircii.png` and `2000s-mirc.png` the year is the era, not the capture date. Gaps: no screenshot was found for Lotus/IBM Sametime, Yammer, Chanty, the current Discord server view (channel list and member list), Teams' 2024–25 unified list or threaded-channel layout, Google Chat in-line threads, Zulip Recent conversations, or Element X on desktop.

| File | Client | Source | Licence / author |
|---|---|---|---|
| 1993-ircii.png | ircII | https://commons.wikimedia.org/wiki/File:Ircii.png | BSD, Rhapsody Scarlet |
| 2000s-mirc.png | mIRC | https://en.wikipedia.org/wiki/File:MIRC_Screenshot.png | Non-free (fair use) |
| 2006-campfire-lobby.gif | Campfire | https://web.archive.org/web/20060301214147/http://www.campfirenow.com/ (images/shot-lobby.gif) | No licence stated (37signals) |
| 2006-campfire-room-highlight.gif | Campfire | same, images/shot-highlight.gif | No licence stated (37signals) |
| 2007-campfire-room.png | Campfire | https://web.archive.org/web/20070104013856/http://www.campfirenow.com/ | No licence stated (37signals) |
| 2008-xchat-2.8.png | XChat 2.8 | https://commons.wikimedia.org/wiki/File:XChat_2.8.0_PL.png | GPL, MesserWoland |
| 2010-hipchat-room.png | HipChat | https://web.archive.org/web/20101230212748/http://www.hipchat.com/ | No licence stated (HipChat/Atlassian) |
| 2013-flowdock-mac.png | Flowdock | https://web.archive.org/web/20130112204148/https://www.flowdock.com/ | No licence stated |
| 2016-mattermost.png | Mattermost | https://commons.wikimedia.org/wiki/File:Mattermost_UI.png | Apache 2.0 |
| 2017-gitter.png | Gitter | https://commons.wikimedia.org/wiki/File:Gitter2017.png | MIT |
| 2017-microsoft-teams-classic.png | Teams (classic) | https://en.wikipedia.org/wiki/File:Microsoft_Teams_Desktop_Application_Screenshot.png | Non-free (fair use), Microsoft |
| 2017-rocketchat.png | Rocket.Chat | https://commons.wikimedia.org/wiki/File:Rocket.Chat_UI.png | CC BY-SA 4.0 |
| 2018-slack-classic-dracula.png | Slack (classic) | https://commons.wikimedia.org/wiki/File:Dracula_Theme_being_used_on_Slack.png | CC BY-SA 4.0 (UI © Slack) |
| 2018-wee-slack-weechat.gif, 2018-wee-slack-vs-slack-web.png | wee-slack | https://github.com/wee-slack/wee-slack/raw/master/docs/slack.gif | Project README (MIT project) |
| 2019-irssi-1.2.png | irssi 1.2.3 | https://commons.wikimedia.org/wiki/File:Irssi_1.2.3_screenshot.png | GPL |
| 2019-mattermost-reply-thread.png | Mattermost | https://commons.wikimedia.org/wiki/File:Mattermost_reply.png | CC BY-SA 4.0 |
| 2020-discord.png | Discord | https://en.wikipedia.org/wiki/File:Discord_screenshot.png | Non-free (fair use), Discord Inc. |
| 2021-google-chat-home.png | Google Chat | https://en.wikipedia.org/wiki/File:Google_Chat_Home.png | Non-free (fair use), Google |
| 2021-google-chat-space.png | Google Chat | https://en.wikipedia.org/wiki/File:Google_Chat_space.png | Non-free (fair use), Google |
| 2021-hexchat-2.16.png | HexChat 2.16 | https://commons.wikimedia.org/wiki/File:Hexchat_2.16.0_screenshot.png | GPLv2 |
| 2022-gomuks-0.2.4.png | gomuks TUI | https://commons.wikimedia.org/wiki/File:Gomuks_0.2.4_screenshot.png | AGPL |
| 2022-quassel-0.14.png | Quassel 0.14 | https://commons.wikimedia.org/wiki/File:Quassel_IRC_0.14.0_screenshot.png | GPL |
| 2022-twist-thread.jpg | Twist | https://twist.com/assets/home/launch_video/teal/video-poster-220608-w-2321.jpg | No licence stated (Doist) |
| 2022-weechat-3.4.png | WeeChat 3.4 | https://commons.wikimedia.org/wiki/File:WeeChat_3.4_screenshot.png | GPLv3 |
| 2022-zulip-terminal.png | zulip-terminal | https://user-images.githubusercontent.com/9568999/169362381-3c2b19e2-2176-4ad0-bd41-604946432512.png | Project README (Apache 2.0 project) |
| 2023-element-1.12.webp | Element 1.12.7 | https://commons.wikimedia.org/wiki/File:Element_1.12.7_screenshot.webp | AGPL |
| 2023-element-x-composer.png | Element X | https://element.io/blog/content/images/2023/09/ex-format-1.png | No licence stated (Element) |
| 2023-microsoft-teams-new-web.png | New Teams (web, personal) | https://commons.wikimedia.org/wiki/File:Microsoft_Teams_Web_View_2_React.png | CC0 per uploader (UI © Microsoft) |
| 2023-slack-redesign-annotated.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/06/New%20Slack%20sidebar.png | No licence stated (Stanford UIT) |
| 2023-slack-home-filter.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/09/Home%20filter.png | No licence stated (Stanford UIT) |
| 2023-slack-dms-tab.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/09/DM%20view.png | No licence stated (Stanford UIT) |
| 2023-slack-launch-sidebar.png, 2023-slack-launch-tab-rail.png | Slack 2023 | https://d34u8crftukxnk.cloudfront.net/slackpress/prod/sites/6/Launch-hero.gif (frames 300, 550) | No licence stated (Slack) |
| 2023-slack-redesign-create-menu.png | Slack 2023 | https://d34u8crftukxnk.cloudfront.net/slackpress/prod/sites/6/IA4-Hero-920x920%402x.png | No licence stated (Slack) |
| 2023-zulip-demo.png | Zulip | https://commons.wikimedia.org/wiki/File:Zulip_screenshot_of_demo_content.png | Apache 2.0, Zulip contributors |
| 2024-iamb-demo.gif, 2024-iamb-room.png, 2024-iamb-split.png | iamb | https://iamb.chat/static/images/iamb-demo.gif | Project demo (Apache-2.0 project) |
| 2024-once-campfire-room.png, 2024-once-campfire-dark-thread.png, 2024-once-campfire-mobile.png | ONCE Campfire | https://once.com/assets/images/campfire-01.png, -03.png, -02.png | No licence stated (37signals) |
| 2024-senpai.png | senpai | https://git.sr.ht/~delthas/senpai/blob/master/senpai.png | Repo image, licence not checked |
| 2025-discordo.png | discordo | https://raw.githubusercontent.com/ayn2op/discordo/HEAD/.github/preview.png | Repo image, licence not checked |
| 2025-gomuks-web.png | gomuks (web) | https://raw.githubusercontent.com/gomuks/gomuks/HEAD/preview.png | Repo image (AGPL project) |
| 2025-zulip-inbox.png | Zulip Inbox | https://github.com/zulip/zulip/blob/main/static/images/landing-page/engineers/inbox.png | Repo asset (Apache 2.0 repo) |
| 2025-zulip-light.png, 2025-zulip-dark.png, 2025-zulip-topic-view.png | Zulip | https://github.com/zulip/zulip/tree/main/static/images/landing-page/hello/original | Repo asset (Apache 2.0 repo) |
| 2026-buzz-channel-thread.png, 2026-buzz-channel-agents.png | Buzz (Block) | https://github.com/block/buzz/tree/HEAD/docs/assets/screenshots | Repo docs (project reported Apache-2.0) |
| 2026-pumble-desktop.webp | Pumble | https://pumble.com/assets/images/schema/pumble-desktop-app-screenshot.webp | No licence stated (CAKE.com) |
