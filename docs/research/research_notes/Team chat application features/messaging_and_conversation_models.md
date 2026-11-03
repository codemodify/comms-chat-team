# Team chat application features: messaging and conversation models

Scope: Slack, Zulip, Microsoft Teams, Google Chat, Mattermost, Rocket.Chat, Discord, Element/Matrix, ONCE Campfire, IRC (heritage), and "Buzz" (Block). Research date: 2026-11-03.

How to read these notes: the "Cited Findings" bullets were checked against a fetched or search-returned source in this session. The "Inferences" bullets marked **[BK]** come from the researcher's background knowledge (training data, cutoff mid-2026) and were **not** re-verified here. The report writer should treat [BK] items as likely but unconfirmed, and should not cite them as sourced fact. The research budget (~15 tool calls) did not cover every product and every area. The Gaps sections list what is missing.

## What is "Buzz"?

### Takeaway
"Buzz" is almost certainly **Buzz by Block (Jack Dorsey's company)**. It launched on 2026-07-21 as an open-source (Apache 2.0) team chat workspace built on the **Nostr** protocol. AI agents are first-class members alongside humans. It is early (v0.4.x, desktop clients first) but directly relevant: it is self-hostable, open, and positioned against Slack.

### Cited Findings
- Block released Buzz as a free, open-source workspace for humans and AI agents that runs on Nostr. The code is Apache 2.0 at github.com/block/buzz, and teams can self-host or use Block's managed version — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents); [KuCoin news summary](https://www.kucoin.com/news/flash/block-launches-buzz-nostr-based-slack-github-alternative-for-humans-and-ai)
- Features: channels, threads, direct messages, voice, media sharing, code repositories and automated workflows in one interface. GitHub-style project management sits in the same window — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents); [Digital Today](https://www.digitaltoday.co.kr/en/view/83748/jack-dorsey-block-launches-buzz-group-chat-platform-for-teams-and-ai-agents-to-challenge-slack)
- Identity: every participant, human or agent, holds its own keypair, and messages are signed Nostr events relayed by servers. Each workspace still runs on a **single relay**, which the repo calls the "single source of truth", so it is not truly decentralized per workspace — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)
- Model- and agent-agnostic: teams can use agents built on Claude Code, Codex, Block's goose, and others — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)
- Maturity: v0.4.21 at launch coverage, with desktop builds for macOS, Windows and Linux. Mobile was unfinished per Decrypt, but one secondary source lists mobile as available, so this conflicts. Digital Today calls it "still in an early stage" — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents); [Digital Today](https://www.digitaltoday.co.kr/en/view/83748/jack-dorsey-block-launches-buzz-group-chat-platform-for-teams-and-ai-agents-to-challenge-slack); [eesel.ai explainer](https://www.eesel.ai/blog/buzz-app)
- Other unrelated "Buzz"-named products exist, such as Beework by Buzz Team AB (an internal-comms feed and chat app) and Skyscape's clinical "Buzz". These are unlikely to be what the user meant — [App Store: Beework](https://apps.apple.com/pe/app/beework/id1446448587?l=en-GB); [Skyscape Buzz](https://buzz.skyscape.com/?p=11472)

### Inferences
- Buzz is the closest analogue to the planned product: self-hostable, open source, multi-client, and agent-native. Its single-relay-per-workspace design is effectively a central server with portable, signed identities. That design is worth considering for a Go server (signed events, keypair identities for bots and agents).
- Treating agents as first-class members, not webhook bots, is the 2026 differentiator. The new app's conversation model should let bots join channels and threads as members.

### Gaps
- The details of Buzz's threading model, unread model, read receipts, search and markdown were not found. The GitHub README (github.com/block/buzz) was not fetched.

## Organisation structure

### Takeaway
Products split into: (a) **one tenant = one org** (Zulip org, Mattermost team(s) in one server, Rocket.Chat workspace, Campfire install, Google Workspace domain); (b) **a container per group of channels** (Slack workspace, Teams team, Discord server with categories, Matrix space); and (c) **federated or open networks** (Matrix, IRC networks, Buzz/Nostr relays). Only Slack (Enterprise Grid), Teams and Matrix nest containers in a real hierarchy.

### Cited Findings
- Matrix: a space is itself a room with type `m.space` (a "space-room"). It takes its name, topic and avatar from that room's ordinary state events, so spaces are rooms that reference child rooms — [Matrix Client-Server API](https://spec.matrix.org/latest/client-server-api/)
- Campfire: one installation per organization, multiple rooms with access controls (rooms are open to everyone or private to some), plus DMs — [GitHub basecamp/once-campfire](https://github.com/basecamp/once-campfire); [GIGAZINE](https://gigazine.net/gsc_news/en/20260315-campfire/)
- Buzz: workspace = one Nostr relay — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)
- Discord: about 1,000 active threads per server, with unlimited archived threads (secondary guides) — [Mava](https://www.mava.app/blog/everything-you-need-to-know-about-discord-channel-category-and-thread-limits); [metacrm](https://www.metacrm.inc/blog/full-guide-to-discord-s-channel-limit-overall-server-caps)

### Inferences
- **[BK]** Slack: Workspace → channels. Enterprise Grid (now often marketed as "Enterprise") is an org containing many workspaces. Channels can be shared across workspaces in the org, and Slack Connect shares channels with external orgs.
- **[BK]** Teams: tenant → teams (backed by M365 Groups) → channels (standard, private, shared). Chats (1:1 and group) live outside teams entirely.
- **[BK]** Discord: user-owned servers → categories (collapsible groups with permission inheritance) → text, voice, forum, announcement and stage channels. Roles drive permissions. DMs and group DMs (up to 10 people) are global and not tied to a server.
- **[BK]** Zulip: organization → channels (renamed from "streams" in 2024) → topics. Users can join multiple orgs from the client. There is no sub-workspace level.
- **[BK]** Mattermost: server → teams → channels. DMs and GMs are cross-team. Rocket.Chat: workspace → channels/groups, optional "Teams" grouping, and "Discussions" as child rooms.
- **[BK]** IRC: network → channels (#name). There is no persistent org concept. Services (NickServ/ChanServ) were bolted on.
- **[BK]** Google Chat: Workspace domain → spaces and DMs. There is no grouping above a space.
- Design implication: a two-level model (org → channels, with optional categories or sections) covers most needs. Slack, Discord and Mattermost all add per-user sidebar sections or categories for personal organisation.

### Gaps
- Slack Enterprise Grid, Teams shared channels and Discord category behaviour were not verified against official docs this session.

## Conversation units (channels, DMs, group DMs, announcement and archived)

### Takeaway
Every product has public and private channels plus 1:1 DMs. Group DMs exist almost everywhere. Read-only or announcement modes are formalized in Google Chat (announcement spaces), Discord (announcement channels) and Zulip (posting permissions). Archiving is a first-class state in Slack, Zulip, Teams and Mattermost.

### Cited Findings
- Google Chat announcement spaces: only managers post. An optional in-line reply permission ("Reply to messages": All members / Space managers only) is on for all members by default in new announcement spaces (July 2023) — [Google Workspace Updates](https://workspaceupdates.googleblog.com/2023/07/in-line-replies-in-announcement-spaces-google-chat.html)
- Google Chat: deleting a space deletes all its messages and tasks — [Google Chat Help](https://support.google.com/chat/answer/7653861)
- Campfire: rooms (open or private) and direct messages — [GitHub basecamp/once-campfire](https://github.com/basecamp/once-campfire)

### Inferences
- **[BK]** Slack: public and private channels, DMs, group DMs (multi-person DMs, up to 9 people), channel archiving (read-only, searchable, can be unarchived), and "posting permissions" to restrict who can post (an announcement-style channel). Slack Connect channels are shared with external orgs.
- **[BK]** Zulip: public, private and web-public channels (anyone on the internet can read), DMs and group DMs, archived channels, and a per-channel "who can post" setting (admins only, etc.) for announcement channels.
- **[BK]** Teams: standard, private and shared channels, plus chats (1:1, group, meeting chats). Announcement-style posts exist in the Posts layout, and teams can be archived.
- **[BK]** Discord: text channels; announcement channels that other servers can "follow" (cross-server publishing); forum channels; voice and stage channels; DMs and group DMs.
- **[BK]** Mattermost: public and private channels, DMs, group messages (up to 7 others), archived channels, and read-only channel moderation.
- **[BK]** Matrix: every conversation is a room. DMs are rooms flagged in `m.direct` account data. Power levels make a room read-only.
- **[BK]** IRC: channels with modes (+m moderated, +i invite-only, +s secret) and private messages (PRIVMSG to a nick). There are no group DMs.

### Gaps
- Exact group-DM size limits per product were not verified.

## Threading models (in depth)

### Takeaway
There are five distinct models. (1) **Side-panel threads off a flat channel**: Slack, Mattermost CRT, Teams "Threads" layout, Google Chat in-line threading, Discord threads, Matrix `m.thread`, Buzz. (2) **Mandatory named topics inside a channel**: Zulip, the only product where every channel message belongs to a topic. Topics can be renamed, moved and resolved. (3) **Posts-with-replies, forum style**: the Teams Posts layout, Discord forum channels, and the old Google Chat "organized by topic" spaces. (4) **Flat with quote/reply**: IRC, Campfire, Discord replies. (5) A hybrid: Slack's "also send to channel". The industry has converged on (1). Teams added Threads in 2025 and made it the Graph default in Oct 2026. Google Chat retired topic spaces in 2023 and extended in-line threads to DMs in Nov 2025. Zulip remains the strong async outlier.

### Cited Findings
**Slack**
- Reply in thread from the message hover menu. A checkbox below the reply "also sends to channel/DM", or an existing reply can later be sent with "Send reply to this channel". Threads can pop out into a separate window — [Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-)
- A Threads view (Home → Threads) puts threads with unread replies first — [Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-)
- Default notifications: in 1:1 DMs, all replies. In channels and group DMs, only if you started the thread, replied, or were mentioned. Per thread you can "Get notified about new replies" or turn them off, and per channel you can opt into all replies — [Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-)

**Zulip**
- Every channel message has a topic. Topics replace threads, so there is no separate thread sidebar. Topics appear in the left sidebar, Inbox and Recent conversations. Topic names can be changed later — [Zulip Help: Introduction to topics](https://zulip.com/help/introduction-to-topics)
- Moving messages: from a message's menu → "Move messages", choose the destination topic and which messages to move, and toggle automated notices. Permalinks redirect to the new location, and topic mutes follow a whole-topic move. Admins control who can move messages. Moving between channels is a separate permission — [Zulip Help: Move content to another topic](https://zulip.com/help/move-content-to-another-topic)
- Resolving: "Mark as resolved" prefixes the topic name with ✔, posts a Notification Bot notice (which users can auto-mark as read), and works with the `is:resolved` / `-is:resolved` search filters. Unresolving right away deletes the notice. Messages can still be sent to resolved topics. Resolving needs permission — [Zulip Help: Resolve a topic](https://zulip.com/help/resolve-a-topic)

**Microsoft Teams**
- Channels have two layouts. **Posts** (traditional, replies nested under each post) and **Threads** (a chat-style channel with replies in a side panel, for fast, interactive conversations). Threads rolled out June–August 2025 (MC1088172). A "Followed Threads" view aggregates threads across channels — [Microsoft Support: Choose your channel layout](https://support.microsoft.com/en-us/teams/teams-channels/choose-your-channel-layout-in-microsoft-teams); [MC1088172](https://mc.merill.net/message/MC1088172); [Practical365](https://practical365.com/teams-threaded-layout/)
- Owners, and members depending on permissions, can switch the layout. Threaded channels may not be accessible to some guests or external users, or on older clients — [Microsoft Support](https://support.microsoft.com/en-us/teams/teams-channels/choose-your-channel-layout-in-microsoft-teams)
- MC1530957 (2026-10-30): new channels created via Microsoft Graph default to Threads when no layout is specified. The API value is `"chat"`, while `"post"` keeps Posts — [mwpro summary of MC1530957](https://mwpro.co.uk/blog/2026/10/30/mc1530957-microsoft-teams-makes-threads-the-default-layout-for-new-channels-created-via-microsoft-graph/)

**Google Chat**
- In-line threading was announced in 2022. A reply opens a side thread. Replying notifies the original poster plus anyone @mentioned in or replying to the thread — [Workspace Updates 2022](https://workspaceupdates.googleblog.com/2022/10/in-line-threading-in-Chat-spaces.html)
- From 2023-03-13 all new spaces are in-line threaded. The old "spaces organized by conversation topic" (every message starts a topic, forum-like) cannot be converted and were to be migrated — [Workspace Updates 2023](https://workspaceupdates.googleblog.com/2023/02/new-google-chat-spaces-will-be-in-line-threaded.html); [U-Michigan ITS](https://its.umich.edu/communication/collaboration/google/update/change-threading-google-chat-spaces)
- In-line threading came to DMs and group DMs in Nov 2025. It is on by default, with no admin or user control — [Workspace Updates 2025](https://workspaceupdates.googleblog.com/2025/11/inline-threading-direct-messages-google-chat.html)

**Discord**
- Threads auto-archive after inactivity (1h, 24h, 3d or 1w options per guides). As a server nears its active-thread cap, the archive timer is lowered automatically — [Discord Developer Docs: Threads](https://discord.com/developers/docs/topics/threads); [Mava](https://www.mava.app/blog/everything-you-need-to-know-about-discord-channel-category-and-thread-limits)
- Forum channels: each post is a thread with a title (max 100 characters), and there are up to 20 tags per forum — [space-node guide](https://space-node.net/blog/discord-forum-channels-setup-guide-2026); [lettercounter](https://lettercounter.org/blog/discord-character-limit/)

**Mattermost**
- Collapsed Reply Threads (CRT): beta in v5.37, GA and default-on for new deployments in v7.0. Admin modes are Off / Default Off / Default On / Always On, with a per-user toggle in Settings → Display. It provides a Threads view with an unread filter for followed threads. Enabling CRT on existing instances can cause spurious unreads, and "Automatically Follow Threads" should be enabled for weeks first — [Mattermost blog v7.0 CRT GA](https://mattermost.com/blog/collapsed-reply-threads-ga/); [Mattermost docs](https://docs.mattermost.com/collaborate/organize-conversations.html); [Mattermost blog v5.37](https://mattermost.com/blog/mattermost-v5-37/)

**Matrix**
- Threads were standardized in spec v1.4 via the `rel_type: m.thread` relation to a thread-root event, with per-thread notification counts and threaded read receipts (MSC3771, MSC3773) — [Matrix v1.4 changelog](https://spec.matrix.org/v1.19/changelog/v1.4/); [Matrix blog v1.4](https://matrix.org/blog/2022/09/29/matrix-v-1-4-release/)
- An unthreaded receipt also covers earlier thread events (per the spec and a third-party SDK issue). Threaded unread state is a known source of client bugs — [Matrix CS API](https://spec.matrix.org/latest/client-server-api/); [koushi-matrix issue #1696](https://github.com/shinaoka/koushi-matrix/issues/1696)

**Buzz**: has threads (no details found) — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)

### Comparison table

| Product | Model | Thread unit | Rename/move | Resolve | Cross-thread inbox | Also-to-channel |
|---|---|---|---|---|---|---|
| Slack | Flat channel + side threads | Root message | No rename. Moving not supported [BK] | No | Threads view, Activity [BK] | Yes |
| Zulip | Channel + mandatory named topic | Topic (name) | Rename topic, move messages across topics and channels | Yes (✔ prefix) | Inbox, Recent conversations | N/A (every message is in a topic) |
| Teams | Posts layout (forum) or Threads layout (since 2025) | Post / root message | No [BK] | No | Followed Threads, Activity | No [BK] |
| Google Chat | In-line threads (topic spaces retired 2023) | Root message | No [BK] | No | Thread follow, "Home" view [BK] | No [BK] |
| Mattermost | Flat + CRT side threads | Root post | Move thread to another channel (newer feature) [BK, unverified] | No | Threads view | No [BK] |
| Discord | Flat + threads + forum channels | Thread (named) / forum post | Rename thread (named) [BK] | Forum tags, close/lock [BK] | Active threads list [BK] | "Send to channel" not native [BK] |
| Matrix/Element | Flat + `m.thread` | Thread root | No | No | Threads panel | No |
| Rocket.Chat | Flat + threads + "Discussions" (child rooms) [BK] | Root msg / discussion room | No [BK] | No | Threads tab [BK] | Yes ("also send to channel") [BK] |
| Campfire | Flat [BK] | none | n/a | n/a | n/a | n/a |
| IRC | Flat | none | n/a | n/a | n/a | n/a |
| Buzz | Threads (unspecified) | ? | ? | ? | ? | ? |

### Inferences
- Pros and cons for async vs sync work:
  - **Flat (IRC, Campfire)**: best for small, fast, synchronous rooms with low overhead. Interleaved conversations become unreadable after a few hours away, so it is poor for async and distributed teams.
  - **Side-panel threads (Slack style)**: keeps the main channel scannable while allowing branching, so it works for mixed sync and async. Weaknesses: threads are unnamed (hard to scan), replies are hidden (people miss them, hence "also send to channel" and Threads/Followed Threads inboxes), and users must decide per message whether to thread. Notifications follow participation, so non-participants rarely see thread content.
  - **Zulip topics**: best for async. Every conversation is named and can be read or skipped as a unit, and the catch-up workflow ("read topic X, mute topic Y") scales to high volume. Costs: friction from having to name a topic on every message (Zulip has since relaxed this with an optional "General chat"/empty topic per channel [BK]), a learning curve, and topic sprawl. The edit tools (rename, move, resolve) make it a curated knowledge base.
  - **Posts-with-replies (Teams Posts, Discord forums, old Google Chat topic spaces)**: good for announcements and Q&A. It feels heavy for chatty conversation, which is why Teams added a chat-like Threads layout and Google abandoned topic spaces.
- The market trend (Teams 2025 and 2026, Google 2023 and 2025) converges on "flat channel + side threads + a cross-channel followed-threads inbox". Zulip and Discord forums show the demand for named, resolvable threads.
- Recommendation for the new app: a data model where each channel message has an optional thread/topic key that can be **named, renamed, moved and resolved** (Zulip semantics). The UI can then present either Slack-style side threads or Zulip-style topic lists. A terminal client benefits strongly from named topics, which IRC-heritage users can navigate by name.

### Gaps
- Mattermost "move thread" and Slack's lack of message moving were not verified.
- Rocket.Chat docs were not fetched.
- Zulip "General chat" / empty-topic setting details and the "require topics" setting were not fetched.

## Message features

### Takeaway
Core features are nearly universal: markdown, code blocks, edit, delete, reactions, mentions, pins and replies. The differentiators are edit history visibility (Zulip, Matrix), scheduled send and reminders (Slack, Teams, Google Chat, Mattermost, Zulip), saved-for-later queues (Slack "Later", Zulip "Saved snippets" / starred), message priority and acknowledgement (Teams urgent, Mattermost priority), polls, and length limits.

### Cited Findings
- Slack message length: 40,000 characters hard limit. Long messages collapse behind "Show more" (third-party sources, not Slack docs) — [textdrop guide](https://textdrop.sh/guides/how-to-share-long-text-in-slack); [conferbot](https://www.conferbot.com/limits/slack)
- Zulip: quote a message or forward it to another topic — [Zulip Help: Introduction to topics](https://zulip.com/help/introduction-to-topics)
- Campfire: @mentions, attachments, search, Web Push, bot API — [GitHub basecamp/once-campfire](https://github.com/basecamp/once-campfire)
- Mattermost message priority with acknowledgements ("view who has acknowledged") exists as a design and spec page. Shipping status was not confirmed in this session — [Mattermost Confluence: Message Priority and Acknowledgement](https://mattermost.atlassian.net/wiki/spaces/HPN/overview)

### Comparison table ([BK] unless cited above; verify before publishing)

| Feature | Slack | Zulip | Teams | Google Chat | Mattermost | Rocket.Chat | Discord | Matrix/Element | Campfire | IRC |
|---|---|---|---|---|---|---|---|---|---|---|
| Markup | mrkdwn (Slack-specific subset) + WYSIWYG composer | Full Markdown + LaTeX math, spoilers, global times | Rich text (HTML) + partial Markdown | Limited (*bold*, _italic_, ~strike~, `code`) | Markdown (GFM-like) | Markdown | Markdown subset + spoilers, headers, subtext | Markdown → HTML `formatted_body` | Rich text (Trix/ActionText) | Plain text + mIRC control codes |
| Code blocks | yes (no syntax highlighting) | yes + syntax highlighting + code playgrounds | yes | yes | yes + highlighting | yes | yes + highlighting | yes | limited | no |
| Edit | yes, "(edited)" marker | yes, **edit history viewable**, admin time limit | yes | yes | yes | yes | yes | yes, edits are new events (`m.replace`), so history is visible to clients | yes | no (IRCv3 drafts only) |
| Delete | yes | yes (configurable) | yes | yes | yes | yes | yes | redaction | yes | no |
| Reactions / custom emoji | yes / yes | yes / yes | yes (expanded emoji set) / custom emoji (recent) | yes / custom emoji | yes / yes | yes / yes | yes + super reactions / yes (server emoji, Nitro cross-server) | yes / via image packs (MSC2545) | Boosts (short text reactions) | no |
| Mentions | @user, @channel, @here, @everyone, user groups | @user, @**all**/@channel, @topic, user groups, silent mentions | @user, @channel, @team, tags | @user, @all | @user, @channel, @all, @here, custom groups | @user, @all, @here, teams | @user, @role, @everyone, @here | @user (pills), @room | @user | nick highlight |
| Reply / quote | thread reply, quote-share | quote-and-reply | reply (quote) | quote reply | reply, quote | reply / quote | inline reply | `m.in_reply_to` reply | | |
| Forward | share message | forward to topic | forward | forward (recent) | share/forward | forward | forward (2024) | forward (client-side) | | |
| Pins / bookmarks | pins + channel bookmarks | — (starred) | pin | pin (recent) | pins + channel bookmarks | pins, stars | pins | pinned events | | |
| Saved for later | **Later** (saved items + reminders, replaced "Saved items" 2023) | starred messages, saved snippets | saved messages | — | saved messages | starred | — | — | | |
| Scheduled send | yes | yes | yes | yes | yes (newer) | — | — | no (MSCs) | no | no |
| Reminders | /remind, Later reminders | message reminders | — | — | /remind? | — | — | — | — | — |
| Polls | apps/Workflow | /poll built-in | Forms polls | apps | Matterpoll plugin | Polls app | native polls (2024) | `m.poll` (MSC3381) | no | no |
| Drafts sync | yes (Drafts & sent) | yes (server-synced drafts) | yes | partial | yes (server-synced drafts) | | per-device | per-device | | |
| Length limit | 40,000 (cited) | 10,000 | ~28 KB | 4,096 | 16,383 (configurable) | 5,000 (configurable) | 2,000 (4,000 Nitro) | ~65 KB event size | | ~512-byte line |

### Inferences
- For the Go server, the following should be server-side features, not client-only: edit history storage, configurable edit and delete time limits, server-synced drafts, scheduled send, and per-user saved-for-later with reminders. These are the features users notice missing in Matrix, Discord and IRC.
- One canonical markup dialect (CommonMark + GFM extensions) that renders well in terminal, desktop and web is preferable. Slack's mrkdwn and Google Chat's limited syntax are common user complaints.

### Gaps
- Most cells in the message-feature table are [BK]. Official help pages for scheduled send, Later, Teams limits, Discord character limits and Zulip limits were not fetched. The Discord 2,000/4,000 limit was searched for but not confirmed.

## Files

### Takeaway
All products support uploads with image previews and link unfurls. The main differences are size limits and whether there is a per-channel file browser.

### Cited Findings
- Slack per-file upload limit: 1 GB according to most third-party sources. Others claim 10 GB on paid plans and 20 GB on Enterprise, which conflicts. Up to 10 files per message. Not confirmed against Slack docs — [compresto](https://compresto.app/blog/slack-file-size-limit); [filesize.org](https://filesize.org/limits/slack/); contradicted by [sto.care](https://sto.care/file-too-big-for-slack/)
- Campfire supports file attachments — [GitHub basecamp/once-campfire](https://github.com/basecamp/once-campfire)
- Buzz supports media sharing — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)

### Inferences
- **[BK]** Teams files live in SharePoint (channels) and OneDrive (chats), with a Files tab per channel and a 250 GB limit. Google Chat files come from Drive integration, with a Files tab per space. Discord has a small free upload cap (10 MB since 2024) that is larger with Nitro or server boosts, and no per-channel file browser. Zulip, Mattermost and Rocket.Chat use admin-configurable upload limits when self-hosted. Mattermost has a channel Files view. Zulip lists uploaded files under "Uploaded files" and has `has:attachment` search. Matrix uses homeserver-configured media size (Synapse defaults to about 50 MB) and authenticated media since spec v1.11.
- **[BK]** Link unfurls: Slack and Discord unfurl server-side with app-provided unfurls. Zulip has server-side previews with admin toggles. Matrix uses homeserver URL previews, which have privacy implications in E2EE rooms.
- Self-hosted design: server-side thumbnailing and unfurling with admin-configurable size limits, plus a per-channel files view.

### Gaps
- No official file-limit documents were fetched for any product.

## Search

### Takeaway
Slack, Zulip and Discord expose rich query operators. Teams and Google Chat rely on UI filters. Matrix E2EE rooms can only be searched client-side.

### Cited Findings
- Zulip supports `is:resolved` and `-is:resolved` as search filters, an example of its operator-based narrowing — [Zulip Help: Resolve a topic](https://zulip.com/help/resolve-a-topic)

### Inferences
- **[BK]** Slack modifiers: `from:@user`, `in:#channel`, `in:@user`, `to:`, `has:link|pin|:emoji:|file`, `is:thread`, `is:saved`, `before:`, `after:`, `on:`, `during:`, `-exclude`, `"exact phrase"`, plus wildcards (`term*`). Filters exist in the UI as well.
- **[BK]** Zulip "search filters" double as navigation narrows: `channel:`, `topic:`, `sender:`, `dm:`, `is:dm|starred|mentioned|unread|resolved|followed`, `has:link|attachment|image|reaction`, `near:`, `id:`, and `channels:public`. Every view in Zulip is a URL-addressable narrow, a powerful idea for a terminal client.
- **[BK]** Discord: `from:`, `mentions:`, `has:` (link, embed, file, video, image, sound, poll), `before:`, `after:`, `during:`, `in:`, `pinned:true`.
- **[BK]** Mattermost: `from:`, `in:`, `on:`, `before:`, `after:`, `-term`, `"phrase"`, hashtags. Rocket.Chat has `from:`, `has:star`, `is:pinned`, `before:` and similar. Teams has KQL-like filters in the search UI. Google Chat has filters (from, said in, date, has file or link).
- **[BK]** Saved searches are rare. None of the major products has a strong saved-search feature, though Zulip narrows can be bookmarked as URLs.

### Gaps
- Official search-modifier docs were not fetched this session.

## Presence, status, typing, read receipts and the unread model

### Takeaway
Read receipts are a **chat-app (1:1 and group DM) feature**, not a channel feature. Teams and Google Chat show them only in chats and small group DMs. Matrix has them everywhere, with a private option. Slack, Zulip, Discord and Mattermost have none in core. The unread model is where products differ most. Zulip is per-message and per-topic. Slack, Mattermost and Discord show per-channel unread plus separate mention counts. Teams uses an Activity feed.

### Cited Findings
- Teams read receipts: 1:1 and group chats only, **not channels**. "Seen" shows once someone opens the message in the chat window, and a notification alone doesn't count. On by default, and "Seen by" detail requires everyone to have receipts on — [Microsoft Support](https://support.microsoft.com/en-us/teams/personal/chat/use-read-receipts-for-messages-in-microsoft-teams-personal); [U-Oregon KB](https://service.uoregon.edu/TDClient/2030/Portal/KB/ArticleDet?ID=141165)
- Google Chat read receipts: group DMs of 20 people or fewer (added June 2023), not shown in spaces, no admin control — [Workspace Updates 2023](https://workspaceupdates.googleblog.com/2023/06/see-read-receipts-for-messages-in-google-chat.html)
- Matrix read receipts: `m.read` (public) and `m.read.private` (spec v1.4, MSC2285). Servers must not send private receipts to other users or over federation. Threaded receipts arrived in v1.4 — [MSC2285](https://github.com/matrix-org/matrix-spec-proposals/blob/main/proposals/2285-hidden-read-receipts.md); [Matrix blog v1.4](https://matrix.org/blog/2022/09/29/matrix-v-1-4-release/); [Patrick Cloke: Matrix read receipts & notifications](https://patrick.cloke.us/posts/2023/01/05/matrix-read-receipts-and-notifications/)
- Mattermost: no read receipts in any edition (a deliberate product decision). They are only available through third-party plugins. A design preview for DM/GM read receipts was posted on the forum — [Mattermost forum](https://forum.mattermost.com/t/read-receipts-not-available/15290); [plugin repo](https://github.com/686f6c61/mattermost-plugin-read-receipts); [Mattermost design preview](https://forum.mattermost.com/t/design-preview-read-receipts-for-dms-gms/19254)
- Slack threads: the Threads view puts threads with unread replies first, and thread notifications depend on participation — [Slack Help](https://slack.com/help/articles/115000769927-Use-threads-to-organize-discussions-)
- Mattermost CRT Threads view has an unread filter, and enabling CRT can resurrect old unreads — [Mattermost blog](https://mattermost.com/blog/collapsed-reply-threads-ga/)
- Zulip: Inbox and Recent conversations views. Resolve notices can be auto-marked read — [Zulip Help](https://zulip.com/help/introduction-to-topics); [Zulip resolve](https://zulip.com/help/resolve-a-topic)

### Comparison table

| Product | Read receipts | Typing | Presence / custom status | Unread model |
|---|---|---|---|---|
| Slack | No [BK] | Yes [BK] | Active/away, custom status + emoji + expiry, DND/pause notifications [BK] | Bold channel + mention badge. "All unreads" view, Activity (mentions, reactions, threads), Threads view (cited), mark unread [BK] |
| Zulip | No (deliberate) [BK] | Yes [BK] | Active/idle/offline, status emoji + text, "invisible" mode [BK] | **Per-message unread**, counts per channel and **per topic**. Inbox, Recent conversations (cited). Mark topic or channel read, mark-as-unread from a message, auto-scroll to first unread [BK] |
| Teams | **Chats only** (cited) | Yes [BK] | Rich presence (calendar-driven), status message [BK] | Activity feed (mentions, replies, reactions), chat and channel bold, Followed Threads (cited) |
| Google Chat | **Group DMs of 20 or fewer, not spaces** (cited) | Yes [BK] | Active/away/DND + status [BK] | Home view (unified unread), mentions, thread follow [BK] |
| Mattermost | **No** (cited) | Yes [BK] | Online/away/DND/offline + custom status [BK] | Per-channel unread + mention count, Threads unread (cited), "Jump to new messages" [BK] |
| Rocket.Chat | Yes, admin-enabled (incl. detailed "read by") [BK, unverified] | Yes [BK] | Online/away/busy + status text [BK] | Per-room unread + mention count [BK] |
| Discord | **No** [BK] | Yes [BK] | Online/idle/DND/invisible + custom status + rich activity [BK] | White dot unread, red mention badge, Inbox (mentions/for you), mark unread [BK] |
| Matrix/Element | **Yes, all rooms**, public or private (cited) | Yes [BK] | Presence (often disabled on large servers) [BK] | Notification counts vs highlight counts per room and per thread (cited v1.4), fully read marker (`m.fully_read`) [BK] |
| Campfire | No [BK] | Yes [BK] | — | Room unread indicators [BK] |
| IRC | No | No (IRCv3 `+typing` client tag) [BK] | /away message [BK] | Client-side only. Highlight on nick. History via bouncers or IRCv3 `chathistory` [BK] |

### Inferences
- Unread vs mention counts: nearly all products keep two counters per conversation: unread (any new message, often shown only as bold or a dot) and mentions/highlights (a numeric badge). Matrix makes this explicit as `notification_count` vs `highlight_count`, which the new app's server should compute per channel **and** per thread/topic.
- Zulip's per-message unread state supports "mark everything in topic X read" and an accurate "jump to first unread". That needs server-side per-message flags (Zulip stores a per-user per-message flags table [BK]) rather than a single read-up-to cursor per channel (Slack, Matrix and Mattermost style). The cursor model is cheaper. Per-message flags are better for topic-based async reading. A hybrid stores a cursor plus exceptions.
- Read receipts in channels are widely avoided for privacy and noise reasons. Make them optional, DM/group-DM only, and allow a private mode (as Matrix does).

### Gaps
- Slack Activity / "All unreads" docs, Discord Inbox, Teams Activity docs and Rocket.Chat read-receipt docs were not fetched.

## Huddles, calls, voice, video and screen share (brief)

### Takeaway
Voice is now part of the chat surface in most products: Slack Huddles, Discord voice channels (always-on rooms), Teams calls and meetings, Google Chat → Meet (huddles in Chat [BK]), Mattermost Calls (plugin), Rocket.Chat (Jitsi/Pexip integrations [BK]), Element Call (MatrixRTC [BK]), Zulip via Jitsi/Zoom/BigBlueButton links [BK], and Buzz (voice, cited). Campfire and IRC have none.

### Cited Findings
- Buzz includes voice — [Decrypt](https://decrypt.co/374026/jack-dorseys-block-launches-buzz-a-nostr-based-slack-github-rival-for-ai-agents)

### Inferences
- Two interaction models: **ad-hoc call attached to a conversation** (Slack huddle, Teams "Meet now", Zulip call link), or **persistent voice room as a channel type** (Discord voice channels, Slack huddles in channels). For the design, a "voice" channel type plus a per-channel huddle covers both.

### Gaps
- This area is covered in depth by another researcher, so it was not verified here.
