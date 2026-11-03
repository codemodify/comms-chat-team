# Team Chat Clients and UX (terminal, desktop, web)

Research date: 2026-11-03. Scope: client-side UX and the survey of terminal clients, as input for a self-hostable team chat app with TUI, desktop GUI and web clients sharing one server. Some sources are READMEs or package listings without dates; where status could not be confirmed, this is stated.

## 1. Terminal chat clients survey: what exists, status, strengths/weaknesses, patterns (buffers, hotlists, relays, bouncers)

### Takeaway
The healthiest terminal chat projects either piggyback on a long-lived host (WeeChat plus scripts or relay, irssi) or use a **daemon plus thin-UI** split (gomuks' 2024–2026 backend/frontend rewrite, soju plus senpai, WeeChat relay). Proprietary-network TUIs (Slack, Discord) keep dying from API or ToS pressure. For a new app that controls its own server, the lesson is to ship a **first-class documented client protocol** with server-side history, read markers and push sync, so the TUI can stay thin and stateless like senpai.

### Cited Findings

**gomuks (Matrix, Go): rewritten into backend plus multiple frontends**
- New gomuks is split into a Go backend (mautrix-go) and several frontends. The backend can be embedded as an SDK or run as a remote server "more like a bouncer" — [gomuks README](https://github.com/gomuks/gomuks)
- The web frontend is the most mature ("ready for daily use"). It has an Electron desktop wrapper, an Android app based on GeckoView, and a WASM build with the backend embedded — [gomuks README](https://github.com/gomuks/gomuks)
- "gomuks terminal" is a port of legacy gomuks. It is experimental and has little beyond basic chatting, and an embedded-backend TUI is planned (issue #662). The legacy TUI lives on at tag v0.3.1 (#476). "Nexus" is an early Flutter frontend that uses the backend through C FFI. License is AGPL-3.0 — [gomuks README](https://github.com/gomuks/gomuks)
- FreeBSD packaging references version 26.06 (v0.2606.0, calendar versioning). It notes the new TUI "is not as feature rich as the previous version", so legacy is kept as net-im/gomuks-legacy until feature parity — [FreeBSD review](https://reviews-dev.freebsd.org/R11:7c268940c3e894df35bb5d29f101a77e96bcb312)

**iamb (Matrix, Rust): actively maintained, vim-style**
- "Matrix client for Vim addicts". Supports threads, spaces, E2EE, read receipts, custom keybindings and multiple profiles. Image previews work in terminals with sixel, Kitty or iTerm2 graphics, with a fallback to pixelated half-blocks. Apache-2.0 — [FreeBSD port review](https://reviews.freebsd.org/R11:a1ce50e9f3efc9431563333e2b75310c5ed161b7), [lib.rs](https://lib.rs/crates/iamb), [LinuxLinks](https://www.linuxlinks.com/iamb-matrix-client-vim-addicts/)
- The Rust MSRV rose from 1.70 (docs.rs) to 1.83 (crates.io), which suggests ongoing development — [docs.rs](https://docs.rs/iamb/), [lib.rs](https://lib.rs/crates/iamb)

**weechat-matrix (Python) / weechat-matrix-rs (Rust): effectively stalled**
- The README of the Python script says development moved to weechat-matrix-rs and that the script is "in maintenance mode and will likely not be receiving substantial new features" — [poljar/weechat-matrix](https://github.com/poljar/weechat-matrix)
- weechat-matrix-rs calls itself a work in progress that "doesn't do much yet" beyond connecting and sending messages. The AUR package says it is not production-ready — [weechat-matrix-rs](https://github.com/poljar/weechat-matrix-rs), [AUR](https://aur.archlinux.org/packages/weechat-matrix-rs-git)
- An open "is weechat-matrix dead?" issue dates from July 2025, and a fork says upstream has been inactive since mid-2023 — [issues](https://github.com/poljar/weechat-matrix/issues). Status: **treat as abandoned/stalled**.

**wee-slack (Slack via WeeChat, Python): alive, but depends on unofficial tokens**
- The GitHub page shows no archive banner, and issues and PRs are active (97 issues and 18 PRs open). Packaged versions are 2.10.2 (AUR) and 2.11.0 (Void) — [wee-slack](https://github.com/wee-slack/wee-slack), [AUR](https://aur.archlinux.org/packages/wee-slack), [pkgdex](https://pkgdex.org/download/wee-slack)
- Features include threads (`/reply`, `/thread`, `/label`), reactions with emoji tab-completion, read-marker sync with Slack, typing notifications, editing with `s/old/new/` regex, deletion, URL unfurl metadata and multiple teams. It warns that session tokens are unofficial and "may stop working at any time". OAuth has its own drawbacks, such as app approval and no synced thread read markers — [wee-slack README](https://github.com/wee-slack/wee-slack)

**slack-term (Go): dead**
- Its Docker image was last updated "almost 6 years ago". The repo has since moved to jpbruinsslot/slack-term. No archive notice was confirmed — [Docker Hub](https://hub.docker.com/r/erroneousboat/slack-term), [GitHub issue](https://github.com/erroneousboat/slack-term/issues/3). **Treat as abandoned.**

**cordless (Discord, Go): dead (author shut it down)**
- The author announced the project's closure (HN thread, Jan 2021). Commenters link it to Discord banning the author's account, and Discord ToS forbids third-party clients — [HN](https://news.ycombinator.com/item?id=25684953). **Abandoned.**

**discordo (Discord, Go): active but ToS-risky**
- Described as a "lightweight, secure, and feature-rich Discord terminal client". It stores the token in the OS keyring rather than plaintext and uses TOML config for keybindings and themes. The README warns it is "heavily work-in-progress, expect breaking changes" and that self-bots violate Discord ToS — [ayn2op/discordo](https://github.com/ayn2op/discordo)

**zulip-terminal (Zulip, Python/urwid): maintained official project**
- Offers "a fairly stable moderately-featureful everyday-user experience". It is keyboard-only and aims to match the web client's UX. Panels are left (streams/topics) and right, with optional autohide. "Footlinks" collect message URLs into a numbered list. Emoji and reactions render as text. Explore mode (`-e`) doesn't mark messages read. Apache-2.0 — [zulip-terminal](https://github.com/zulip/zulip-terminal)
- Stated non-goals and limitations: admin/owner operations, the full settings set, full mouse operation and an internationalized UI — [zulip-terminal](https://github.com/zulip/zulip-terminal)
- Keys include `z` (zoom between stream and topic), `t` (toggle topic view), `#` (narrow to mentions), `f` (starred), `+` (thumbs-up reaction), `:` (reaction search) and `>` (quote) — [zulip-terminal](https://github.com/zulip/zulip-terminal)

**catgirl (IRC, C): maintained minimalist**
- A curses TLS-only IRC client for FreeBSD, OpenBSD, macOS and Linux. It supports CertFP login, takes contributions by mailing list, and is paired with the companion bouncer "pounce" — [catgirl](https://git.causal.agency/catgirl/about/catgirl.1), [Debian manpage](https://dyn.manpages.debian.org/trixie/catgirl/catgirl.7)

**senpai (IRC, Go): modern TUI designed for bouncers**
- Development was handed from taiite to delthas (a continuation, not a fork). ISC license — [senpai](https://github.com/delthas/senpai)
- "Works best with bouncers": it stores no logs, fetches history from the server with CHATHISTORY, and fetches the network list with soju's `bouncer-networks` extension. It also uses soju's FILEHOST extension for uploads — [senpai](https://github.com/delthas/senpai), [soju clients.md](https://github.com/emersion/soju/blob/master/contrib/clients.md?plain=1)

**soju (IRC bouncer, Go) and the bouncer model**
- A multi-user bouncer with multiple networks, detached channels, chat-history playback and many IRCv3 extensions. Several clients can attach to one account with backlog sync. AGPLv3 — [soju](https://github.com/emersion/soju), [sr.ht](https://sr.ht/~emersion/soju/)
- v0.5.0 added `draft/read-marker` so read markers sync across a user's connected clients. It is a per-user marker, not shared between users — [soju v0.5.0](https://github.com/emersion/soju/releases/tag/v0.5.0), [IRCv3 PR 489](https://github.com/ircv3/ircv3-specifications/pull/489)
- The on-disk log format is lossy, so some IRCv3 messages may not replay exactly — [soju man page](https://manpages.ubuntu.com/manpages/noble/man1/soju.1.html)
- soju's client-support table covers chathistory and soju extensions in senpai, gamja (web), goguma (mobile) and Halloy — [soju clients.md](https://github.com/emersion/soju/blob/master/contrib/clients.md?plain=1)

**Halloy (IRC GUI, Rust/iced): modern, active**
- A GPL-3.0 IRC client for macOS, Windows and Linux built with the iced GUI library. Supports IRCv3.2 capabilities, SASL and multiple servers. It is on Flathub, and FreshPorts tracks a 2025.12 release — [Halloy](https://halloy.chat/), [FreshPorts](https://www.freshports.org/irc/halloy/), [Flathub](https://flathub.org/en/apps/org.squidowl.halloy)

**WeeChat relay: the canonical daemon plus remote-UI design**
- The relay plugin offers three protocols: IRC, the "weechat" binary protocol, and a newer "api" protocol. The api protocol is HTTP REST with JSON, and its resources include version, handshake, buffers (with lines and nicks), hotlist, input, completion, ping and sync — [WeeChat Relay API doc (v4.10.2)](https://weechat.org/files/doc/stable/weechat_relay_api.en.html)
- Over WebSocket (`/api` upgrade) clients authenticate once and can batch requests. With `sync`, the server pushes events such as buffer opened/closed, line added and nicklist changes. Sync is WebSocket-only (403 over plain HTTP) — [same](https://weechat.org/files/doc/stable/weechat_relay_api.en.html)
- Auth can be a plain password or a SHA-256/SHA-512/PBKDF2 hash with a timestamp against replay (`relay.network.time_window`), plus optional TOTP (`x-weechat-totp`). Responses are compressed with deflate, gzip or zstd, and WebSocket messages with permessage-deflate — [same](https://weechat.org/files/doc/stable/weechat_relay_api.en.html)
- Notably, the API exposes **hotlist** and **completion** as server resources, so remote UIs reuse server-side tab-completion and activity state instead of reimplementing them — [same](https://weechat.org/files/doc/stable/weechat_relay_api.en.html)

**IRCv3 as a lightweight protocol reference**
- `CHATHISTORY` subcommands are BEFORE, AFTER, LATEST, AROUND, BETWEEN and TARGETS. References are `msgid=` or `timestamp=`, and replies arrive in a `chathistory` batch. An empty batch means no content. `draft/chathistory-end` signals the last page, and `draft/event-playback` adds JOIN/PART etc. TARGETS lists conversations by latest activity (used to find missed DMs). The spec is still a **draft**, though the batch type is ratified — [IRCv3 chathistory](https://ircv3.net/specs/extensions/chathistory)

### Inferences
- The gomuks rewrite is the closest analogue to the planned product. One backend speaks the network protocol and maintains state, and the web, Electron, Android, WASM and TUI frontends are thin views. Its experience also shows a risk: the **TUI lagged the web UI badly after the rewrite**, so feature parity across three clients needs deliberate investment, or a shared view-model layer.
- The senpai plus soju pattern (stateless TUI; server owns history, read markers, network list and file hosting) is the ideal for the TUI. If the server API provides paginated history (AROUND/BEFORE/AFTER by message ID), cross-device read markers, a "conversations by latest activity" endpoint (TARGETS) and server-side completion, a TUI can be very small.
- WeeChat's api protocol (REST plus WebSocket push, hotlist and completion as resources, TOTP, zstd) is a good reference design for a thin-client API.
- Clients for closed networks (slack-term, cordless, Ripcord, weechat-matrix stalling) die from upstream hostility or maintainer burnout. Owning the protocol removes the first cause.
- Common TUI patterns: a buffer list down the left (WeeChat/irssi numbered buffers), a hotlist or activity bar ordered by priority (highlight > PM > message > join/part), a toggleable nicklist on the right, vim modal keys (iamb), numbered URL footlinks (zulip-terminal), and sixel/kitty/iTerm2 graphics with half-block fallback (iamb).

### Gaps
- **slack-tui** and **6cord**: no sources found in this pass. 6cord (a Discord TUI by diamondburned) is believed to be archived, but this is unverified. Mark both as "status unknown / likely abandoned".
- **irssi** and **WeeChat core** (current versions, maintenance): not fetched. Both are widely understood to be maintained, but no citation was gathered. The WeeChat relay doc version 4.10.2 implies active WeeChat development in 2026.
- The WeeChat version that introduced the `api` relay protocol was not confirmed (the doc doesn't say; believed to be 4.x). Remote UIs (Glowing Bear, weechat-android, Lith) are not named in the doc.
- aerc-style approaches (an email client with a tabbed, vim-keyed, embedded-terminal UI) were not researched.
- The IRCv3 `read-marker` and `typing` specs were not fetched directly. Read-marker semantics are cited only via soju and the IRCv3 PR.
- Mouse support across TUIs was not systematically surveyed.

## 2. Desktop/web layout conventions (sidebar, panes, Zulip views, Slack redesign, Teams, Discord, density)

### Takeaway
The big vendors have converged on a **narrow left nav rail (Home/DMs/Activity or equivalent), a sectioned conversation list, a central message pane and a right-side thread/detail pane**, plus a unified "inbox" of things needing attention. Zulip goes furthest with topic-first views: Inbox, Recent conversations and Combined feed.

### Cited Findings
- Slack's redesign (announced 9 Aug 2023) added a rail with Home, DMs, Activity, Later and More, plus search and a "Create" button — [Engadget](https://www.engadget.com/slacks-latest-redesign-has-a-dedicated-dm-tab-and-a-discord-style-activity-view-130032154.html), [Gizmodo](https://gizmodo.com/slack-ui-redesign-messages-later-channels-1850720963)
- The DMs tab aggregates DMs from all workspaces. Activity combines mentions, threads, reactions and app notifications, with sub-tabs, and both have an "Unreads" toggle — [Stanford UIT](https://uit.stanford.edu/service/slack/redesign2023/sidebar), [Engadget](https://www.engadget.com/slacks-latest-redesign-has-a-dedicated-dm-tab-and-a-discord-style-activity-view-130032154.html)
- Slack later described Activity as consolidating DMs, mentions, thread replies and app notifications into "a single unified inbox so there's no more jumping between tabs" — [Slack blog](https://slack.com/blog/transformation/change-management-playbook-ui-rollouts)
- The redesign drew user backlash, and guides on coping with it appeared — [Fast Company](https://www.fastcompany.com/90974178/got-the-slack-redesign-try-these-tips)
- Teams' new chat and channels experience optionally merges chats, teams and channels into one list. Default sections are Favorites, Chats, and Teams and channels. Users can create custom sections (up to 50, by drag and drop), message previews are off by default in the combined view, and users can switch back to separate Chat and Teams views. Rollout was 2024–2025, with some tenants auto-transitioned in July 2025 — [Microsoft Support](https://support.microsoft.com/en-us/topic/d1036ef9-8295-41e4-848a-cb92e3431912), [WSU ITS](https://its.wsu.edu/?p=8839), [Microsoft adoption guide PDF](https://adoption.microsoft.com/files/microsoft-teams/chat-and-channels/Teams-new-chat-and-channels-user-guide.pdf)
- Zulip offers three top-level views: **Inbox** (`Shift+I`, conversations with unread messages), **Recent conversations** (`T`) and **Combined feed** (`A`, all unmuted messages) — [Zulip keyboard shortcuts](https://zulip.com/help/keyboard-shortcuts)

### Inferences
- A good default is a left rail (Home / DMs / Activity-Inbox / Saved-Later / Search), a conversation list with user-defined sections (Teams caps these at 50) and per-section collapse, the message pane, and an optional right pane for thread or member details. The TUI analogue is buffer list, message pane and nicklist/thread pane.
- Slack's Activity and Zulip's Inbox both answer "what needs me?". This should be a first-class view backed by a server API, so all three clients render the same list.
- Making new layouts **opt-out**, as Teams does, reduces the backlash Slack hit.

### Gaps
- Discord's layout (server rail, channel list with categories, member list) and density settings: not fetched. Discord offers "Compact" vs "Cozy" message display, and Slack has a "Clean" vs "Compact" theme setting, but neither was verified in this pass.

## 3. Keyboard-driven UX

### Takeaway
The table stakes are a **Ctrl/Cmd+K quick switcher, jump to next unread conversation, edit last message with Up, Esc to mark read, Shift+Enter for a newline (configurable), and F6 to cycle landmarks**. Zulip's single-key, Gmail-style shortcuts (n/p/j/k/r/c/x/e) are the richest model and translate directly to a TUI.

### Cited Findings
- **Slack:** quick switcher Ctrl/Cmd+K. ⌘/Ctrl+J jumps to the latest unread (desktop). ⌘/Ctrl+Shift+A opens All unreads. Alt/Option+Shift+↑/↓ moves to the previous/next unread channel or DM. Up arrow in an empty composer edits your last message. Esc marks the current conversation read and Shift+Esc marks everything read. Shift+Enter inserts a newline. ⌘/Ctrl+Shift+T opens Threads. ⌘/Ctrl+G searches and ⌘/Ctrl+F searches the current conversation. ⌘/Ctrl+. hides the right sidebar. F6/Shift+F6 cycle UI sections — [Slack help](https://slack.com/help/articles/201374536-Slack-keyboard-shortcuts)
- **Zulip:** `N` next unread topic, `P` next unread DM, `J/K` or arrows move between messages, `S` goes to a topic, `Y` lists topics, `Z` shows a message in context, `*` starred. `R`/Enter replies, `C` starts a new topic, `X` starts a new DM. `E` edits (or views the source if the message isn't yours), `I` opens the actions menu, `Ctrl+S` stars. `/` or `Ctrl+K` searches. Esc closes compose and **saves a draft**. The send key is a user setting (Enter or Ctrl+Enter), and `?` shows all shortcuts — [Zulip shortcuts](https://zulip.com/help/keyboard-shortcuts)
- zulip-terminal mirrors these keys in the TUI and adds `@_` silent-mention autocomplete, cycled with Ctrl+F/Ctrl+B — [zulip-terminal](https://github.com/zulip/zulip-terminal)
- wee-slack supports emoji tab-completion and `s/old/new/` edits — [wee-slack](https://github.com/wee-slack/wee-slack)

### Inferences
- Define one **canonical keymap** shared by the TUI, desktop and web clients (Zulip-style single keys when focus is outside the composer, plus Ctrl+K and Alt+Shift+arrows). Make Enter vs Ctrl+Enter a user setting, as Zulip does.
- "Next unread topic/thread" (Zulip `N`) is more powerful than Slack's "next unread channel" when the app has threads or topics.
- Esc should keep the draft rather than discard it, which implies draft persistence (see section 4).
- Autocomplete for @mentions, :emoji: and /commands should be served by the server (as WeeChat relay exposes `completion`), so all clients get the same behaviour.

### Gaps
- Teams and Discord shortcut lists were not fetched (Teams uses Ctrl+E/Ctrl+G for search/go-to and Discord uses Ctrl+K and Alt+Shift+↑/↓, both unverified).

## 4. Offline and multi-device; desktop app technology

### Takeaway
Multi-device consistency depends on the **server owning read markers, history and drafts**. soju, senpai and gomuks demonstrate this. Electron is the default for desktop, but memory complaints are widespread, and native clients like Ripcord have proven popular but are now stalled.

### Cited Findings
- soju syncs read markers across all of a user's clients (`draft/read-marker`), and senpai keeps no local logs and fetches history on demand — [soju v0.5.0](https://github.com/emersion/soju/releases/tag/v0.5.0), [senpai](https://github.com/delthas/senpai)
- The gomuks backend can run locally (embedded, including WASM in the browser) or remotely as a bouncer-like server, so the same frontend works online through a remote backend or with a local cache — [gomuks](https://github.com/gomuks/gomuks)
- Zulip saves the compose box as a draft on Esc — [Zulip shortcuts](https://zulip.com/help/keyboard-shortcuts)
- wee-slack's OAuth mode lacks synced thread read markers, which shows how partial read-state sync degrades UX — [wee-slack](https://github.com/wee-slack/wee-slack)
- Ripcord is a Qt-native Slack/Discord client praised as "blazingly fast" next to Electron Slack (anecdotal HN). Development is described as stopped or very slow — [HN](https://hn.svelte.dev/item/20503158), [antyweb](https://antyweb.pl/ripcord-desktopowy-klient-discorda-i-slacka)
- A typical Electron app carries roughly 100 MB minimum overhead for Chromium (blog estimate, not a measurement) — [dev.to](https://dev.to/mohsen_karimi_3a93300f7c9/20-native-macos-apps-that-replaced-my-electron-bloat-for-good-4ia9)
- CPPCord, a newer C++23/Qt 6 Discord client, is in development and has no benchmarks yet — [cppcord](https://gh.r-mj.com/doshibadev/cppcord)
- Halloy shows a modern native Rust GUI stack (iced) used in production for chat — [Halloy](https://halloy.chat/)

### Inferences
- Server API needs: history pagination by message ID; per-user read markers pushed to all sessions; server-synced drafts; client-generated message IDs (idempotency keys) so outbox retries and local echo can reconcile without duplicates.
- Desktop technology options: (a) wrap the web client (Electron or Tauri), which gives parity for free but costs memory, as gomuks does; (b) a native Rust/Go GUI (iced, as Halloy uses), which is lighter but means a third UI codebase. A shared core library (gomuks-style backend embedded through FFI or WASM) reduces duplication either way.

### Gaps
- No primary sources gathered on outbox/pending-message UX, local echo or conflict resolution in Slack, Element or Zulip (e.g. Element's "unsent messages" banner, Zulip's local echo). Tauri vs Electron memory benchmarks were not gathered.

## 5. Accessibility

### Takeaway
Even the big vendors keep publishing screen-reader fixes, and open-source clients such as Element have been rated "marginally usable" for blind users. Good practice is to treat the message list as a navigable list landmark, cycle landmarks with F6, and offer per-message detail views. Terminal clients are sometimes *recommended* for blind users.

### Cited Findings
- Slack's accessibility changelog (2026 entries) lists ARIA labels added to inputs, tablist/tabpanel semantics in huddles, more consistent screen-reader announcements when navigating the message list, and a "Detailed Message View" that exposes all parts of a message (links, buttons, attachments) — [Slack accessibility changelog](https://slack.com/help/articles/50668520513939-Accessibility-changelog)
- In Slack the message list is a landmark and each message a listitem, with landmarks reachable by F6 (Cmd/Ctrl+F6 in the browser). This comes from an informal AppleVis thread — [AppleVis](https://applevis.com/comment/84422)
- A WordPress accessibility team test (Aug 2023) found Matrix/Element "marginally usable" for screen-reader and keyboard users. Images can't be given alt text, and there are few orientation aids — [make.wordpress.org](https://make.wordpress.org/accessibility/2023/08/07/matrix-test-results/)
- The Element web room-directory server dropdown wasn't keyboard-operable (issue #19259) — [element-web issue](https://scriptagc.wasmer.app/https_github_com/element-hq/element-web/issues/19259)
- Marco Zehe's guide reports Element "improved massively" since a poor 2019 Mozilla trial but still has open issues — [marcozehe.de](https://marcozehe.de/how-to-use-element-and-matrix-with-a-screen-reader/)
- A university accessibility declaration says only basic Element features work with a screen reader and it is not always keyboard-operable. It **recommends terminal and alternative clients** for blind users — [h-da Element docs](https://code.fbi.h-da.de/its/element-docs/-/blob/6e21979649b04f5c075babbdb75ea364da72965b/content/accessibility/_index.en.md)
- Element says it reordered screen reading and optimised alt text — [Element blog](https://element.io/blog/element-is-accessible-by-design/)
- The UK GDS blog has patterns for accessible webchat, including live-region use — [GDS accessibility blog](https://accessibility.blog.gov.uk/2016/12/09/patterns-for-accessible-webch)

### Inferences
- In the web and desktop clients: the message list as `role=list`/`feed` with listitems; a polite ARIA live region announcing new messages in the focused conversation (throttled, and not announcing every message in busy rooms); F6 landmark cycling; a per-message detail or actions menu (Zulip `I`, Slack Detailed Message View); alt-text fields on image upload; and support for `prefers-reduced-motion` and high-contrast / forced-colors.
- A clean, linear TUI is itself an accessibility asset for screen-reader users. Avoid TUI layouts that redraw constantly or rely only on colour (use symbols for unread/highlight too).

### Gaps
- No primary source found for Slack's or Discord's use of `aria-live`. Teams and Discord accessibility criticisms and audits were not collected. No data was gathered on reduced-motion or high-contrast support in specific clients.

## 6. i18n / l10n (RTL, translations, timezones, emoji/Unicode)

### Takeaway
Little was gathered. The one concrete datapoint is that zulip-terminal explicitly lists an internationalized UI as unsupported, a common gap in terminal clients.

### Cited Findings
- zulip-terminal lists "an internationalized UI" among things it does not support — [zulip-terminal](https://github.com/zulip/zulip-terminal)
- zulip-terminal renders emoji and reactions as text only (terminal limitation) — [zulip-terminal](https://github.com/zulip/zulip-terminal)

### Inferences
- Plan i18n from the start in all three clients: shared message catalogs (e.g. ICU MessageFormat/Fluent) usable from Go/Rust and JS; per-message bidi isolation (`dir=auto`, `<bdi>`) for mixed RTL/LTR content; times sent as UTC from the server and rendered in the viewer's timezone, with the sender's local time shown on hover; emoji shortcodes with a text fallback in the TUI; and attention to grapheme-cluster width (wide chars, ZWJ emoji) in TUI layout.

### Gaps
- No sources were collected on RTL support quality in Slack, Teams, Discord or Element, on translation coverage, or on terminal Unicode-width problems. This needs a follow-up pass.

## 7. Common user complaints about Slack/Teams that a new design can avoid

### Takeaway
The recurring complaints are notification noise and fear of missing something, threads that are easy to miss, unexpected redesigns, and memory-heavy Electron clients. The evidence is mostly anecdotal.

### Cited Findings
- App-store review analysis finds recurring bugs, notification issues and poor usability. One reviewer cites phantom notifications they can't locate, another calls threads "bulky" — [Kimola](https://kimola.com/reports/unlock-insights-with-our-slack-user-feedback-analysis-app-store-us-155009)
- Users miss thread replies unless @-mentioned, and "always worry I'll miss something important" (anecdotal) — [Product Hunt](https://www.producthunt.com/discussions/what-do-you-hate-most-about-slack)
- In a survey of 2,000 US workers, one-third reported 10+ interruptions a day (general, not Slack-specific) — [Rutgers SMLR](https://smlr.rutgers.edu/news-events/smlr-experts-news/your-slack-messages-are-probably-stressing-out-your-co-workers)
- Slack's own guidance promotes a middle ground between "always on" and fully muted, using highlights, filters and recaps — [Salesforce Trailhead](https://trailhead.salesforce.com/content/learn/modules/slack-settings-for-focused-work/explore-strategies-to-manage-notification-driven-communication)
- Slack reportedly unified four fragmented notification systems into one model (secondhand, unverified) — [pulse.bot](https://www.pulse.bot/cto-pulse/blogs/slack-rebuilt-notifications-for-millions-of-users-45f7ccfe-f536-4c13-b521-b54b21644473/)
- Electron Slack and Discord memory use is an anecdotal driver toward native clients like Ripcord — [HN](https://hn.svelte.dev/item/20503158)
- The 2023 Slack redesign caused enough frustration for press "coping" guides — [Fast Company](https://www.fastcompany.com/90974178/got-the-slack-redesign-try-these-tips)

### Inferences
- Design responses:
  - One coherent notification model (per conversation: all / mentions / none, plus "follow thread"), with notifications drawn from the same server-side "Inbox/Activity" list every client shows.
  - Zulip-style topics, or threads whose unread state shows in the inbox, so replies aren't missed.
  - Opt-in layout changes.
  - Lightweight clients (the TUI is the extreme), with the desktop app weighed against Electron overhead.
- The TUI's hotlist with priority levels (highlight > DM > message > low) is a compact, proven model for "what needs me", and could also drive the GUI's badge logic.

### Gaps
- No rigorous, Slack-specific or Teams-specific survey data. Teams-specific complaints (performance, the classic-to-new Teams transition) were not sourced. The vendor-blog statistics (SupportBench) have unclear sourcing and were excluded.
