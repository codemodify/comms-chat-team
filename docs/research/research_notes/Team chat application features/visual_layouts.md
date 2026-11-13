# Team chat client layouts, 1989–2026: a visual survey

**Screenshots removed.** The research screenshots of other products that this survey referred to (docs/research/chat-clients-report/screens/ and the images in docs/research/messenger-screens/) were removed from the repository and its history on 2026-11-13. The text, the captions and the sources lists are kept; the image paths named below no longer exist.

Input for the visual design of a team chat app with a terminal UI, a
desktop GUI and a web UI. Modelled on the comms-mail email-clients report.
61 images (57 distinct screens plus 4 stills taken from GIFs) of about 35
clients are saved in `docs/research/chat-clients-report/screens/`.

**How this was put together.** Each image was found on Wikipedia or
Wikimedia Commons (via the MediaWiki API, which also gave its licence), in
a project's GitHub README or repo, on a vendor's site or blog, on a
university IT help page, or in the Wayback Machine. Each file was checked
with `file` and then looked at to confirm it shows the client's chat
screen. GIFs were also cut into PNG stills where the first frame was not
useful. Nothing downloaded was executed.

**Before sharing.** About half the images are free (GPL, AGPL, Apache, MIT,
CC BY-SA, CC0, public domain). The others are fair-use Wikipedia images,
vendor marketing images, university help-page images or Wayback copies of
vendor pages. Even the "free" Commons screenshots of proprietary apps
(Slack, Teams) show copyrighted UI. **Keep the report private** unless each
image's rights are checked.

---

## Q1. What layouts recur? (the short version: seven layouts)

### Takeaway
Nearly every chat client since 1989 uses one of seven layouts or mixes them.
The shared core today is "workspace/app rail → sidebar of conversations →
channel header + message stream + composer → optional right panel". Clients
differ mainly in how they handle threads and how dense the messages are.

### Cited Findings

| # | Layout | First seen | Still used by | Example image |
|---|---|---|---|---|
| 1 | **The scrolling line.** One full-screen buffer of `time <nick> text` lines, a status bar, and one input line at the bottom; commands typed with `/` | ircII (1989) | irssi, senpai, iamb (with vim-style splits) | `1993-ircii.png`, `2019-irssi-1.2.png`, `2024-senpai.png` |
| 2 | **Three panes, IRC style.** Server/channel tree (or tabs) on the left, text in the middle, nick list on the right, input under the text | mIRC (MDI windows, 1995), XChat | HexChat, Quassel, WeeChat with buflist + nicklist, gomuks TUI, discordo | `2000s-mirc.png`, `2008-xchat-2.8.png`, `2021-hexchat-2.16.png`, `2022-weechat-3.4.png`, `2022-quassel-0.14.png` |
| 3 | **Buddy list + conversation windows.** A tall narrow contact list grouped (Buddies/Family/Co-Workers) with status icons; each chat opens its own window | ICQ (1996), AIM, MSN Messenger 1.0 (1999) | Pidgin, Psi, Miranda, Skype for Business; lives on as presence dots and the DM list | `2001-aim-4.7.png`, `1999-msn-messenger-1.0.png`, `2014-pidgin-2.10-buddylist.png` |
| 4 | **The room page.** A web page per room: messages in a two-column table (name column, text column), a side column of who is here, files and the room's topic; a lobby page of rooms | Campfire (2006) | HipChat (2010), Flowdock (2013), ONCE Campfire (2024, as bubbles) | `2006-campfire-room-highlight.gif`, `2007-campfire-room.png`, `2010-hipchat-room.png` |
| 5 | **The sidebar chat.** Workspace rail (one icon per team/server), a coloured sidebar of channel and DM sections, a channel header with topic and member count, avatar-grouped messages, a composer at the bottom, and a right panel for threads/details | Slack (2013–14); its rail of workspaces dates from ~2015 | Mattermost, Rocket.Chat, Discord (server rail + member list), Element, Gitter, Pumble, Buzz | `2018-slack-classic-dracula.png`, `2016-mattermost.png`, `2017-rocketchat.png`, `2026-pumble-desktop.webp`, `2026-buzz-channel-thread.png` |
| 6 | **The app rail / hub.** A narrow left rail of *views* (Activity, Chat, Teams, Calendar / Home, DMs, Activity, Later) that swap the whole sidebar; filter chips (Unreads, Mentions) over a unified conversation list; an activity inbox | Microsoft Teams (2017) | Slack 2023 redesign, new Teams (2023; unified chat+channels 2024–25), Google Chat, Element (space rail + Home with filters) | `2017-microsoft-teams-classic.png`, `2023-slack-redesign-annotated.png`, `2023-element-1.12.webp` |
| 7 | **Topic- or thread-first.** Conversations are named threads, not one stream: streams→topics in the sidebar, an Inbox/Recent view of topics with unread counts; or titled threads read like a forum post | Zulip (2012), Teams channel "Posts", Twist (2017) | Zulip (Inbox, Recent conversations), Twist, Teams posts layout, Google Chat's former topic spaces | `2025-zulip-inbox.png`, `2025-zulip-topic-view.png`, `2022-twist-thread.jpg` |

Also seen: **the mobile bubble column** (Conversations, Element X, ONCE
Campfire mobile). It uses left/right speech bubbles, the composer pinned to
the bottom, and formatting tools that slide up from the keyboard
(`2024-conversations-2.17.jpg`, `2023-element-x-composer.png`,
`2024-once-campfire-mobile.png`).

Dated facts behind the table:
- Campfire launched 15–16 Feb 2006 as "easy group chat for business" — [Signal v. Noise launch post](https://signalvnoise.com/archives2/launch_campfire_easy_group_chat_for_business); [TechCrunch](https://techcrunch.com/2006/02/16/37-signals-launches-campfire/)
- Slack's 2023 redesign added the tab rail with Home (channels and DMs), DMs, Activity (mentions, reactions, threads, app notifications) and Later/More. It was announced Aug 2023 and reached orgs Dec 2023–Jan 2024 — [Slack help: overview of new design](https://slack.com/help/articles/16764236868755-An-overview-of-Slacks-new-design); [Stanford UIT](https://uit.stanford.edu/service/slack/redesign2023); [AlternativeTo](https://alternativeto.net/news/2023/8/slack-undergoes-a-major-redesign-in-years-introducing-a-new-dedicated-dm-tab-and-an-activity-hub/)
- Teams' "new chat and channels experience" puts chats, channels, meetings and bots in one list. It has filters (Unread, Chat, Channels, Meetings, Muted) and custom sections. It was announced Oct 2024 — [Neowin](https://www.neowin.net/amp/microsoft-unveils-revamped-chat-and-channels-experience-for-teams/); [Microsoft adoption page](https://adoption.microsoft.com/en-us/microsoft-teams/new-chat-and-channels-experience/)
- Teams channels gained a "threads" layout like group chat, with replies in a side pane, alongside the older post/reply layout. It rolled out Jun–Aug 2025 — [itelio, MC1088172](https://www.itelio.com/en/microsoft-message-center/MC1088172)
- Google Chat dropped "threaded by topic" spaces for in-line threading: messages go to the main stream, and a reply starts a thread. Conversion ran 2023 to early 2024 — [Workspace Updates, Feb 2023](https://workspaceupdates.googleblog.com/2023/02/new-google-chat-spaces-will-be-in-line-threaded.html); [Workspace Updates, Sep 2023](https://workspaceupdates.googleblog.com/2023/09/in-line-threading-transition-update-september-2023.html)

### Inferences
- A product that ships TUI, desktop and web can use **layout 2 in the
  terminal** (buffer list | stream | member list, as in WeeChat, gomuks and
  discordo) and **layout 5/6 in the GUI**. They are the same structure:
  rail → list → stream → side panel. One information architecture can drive
  all three UIs.
- The 2023–25 changes all head the same way: Slack's tabs, Teams' unified
  list, Google's in-line threads and Zulip's Inbox. Each adds an "everything
  unread, filtered" view on top of per-channel streams, and moves threads
  into a side panel instead of separate topic streams.

### Gaps
- No single source dates the first workspace rail in Slack. "~2015" is from
  memory, not cited.

---

## Q2. Heritage clients: what did they look like?

### Takeaway
IRC set the dense one-line message format and the channel/nick-list
frame. Buddy lists set presence and grouped contacts. Campfire (2006) and
HipChat (2010) moved "rooms" to the web with a name column, a side column
of people and files, and inline image previews. All of these elements
survive in today's clients.

### Cited Findings

**ircII (1989; screenshot undated)** — `docs/research/chat-clients-report/screens/1993-ircii.png`
Greyscale terminal. `<nick> text` lines fill the screen, mixed with
`***` server notices. A reverse-video status line shows time, nick and
modes, the channel and its modes, and "type /help for help". The input line
is under the status line. There is no nick list and no channel list: one
window, one channel. *The filename's year is the client's era, not the
capture date.* Licence: BSD (Commons, Rhapsody Scarlet) — [Commons](https://commons.wikimedia.org/wiki/File:Ircii.png)

**mIRC (1995; shown: a 2000s version)** — `.../screens/2000s-mirc.png`
A Windows MDI frame with a toolbar of icons. Inside it are a treebar of
servers and channels, a channel window with the topic in its title bar,
coloured server text, and a nick list on the right with `@` operators at the
top. Fair use (en.wikipedia) — [Wikipedia file](https://en.wikipedia.org/wiki/File:MIRC_Screenshot.png)

**XChat 2.8 (2007)** — `.../screens/2008-xchat-2.8.png`
GTK window. Channel tabs (or a tree) at the bottom, a topic bar across the
top, the text area with right-aligned nick column, user list with
op/voice buttons on the right, and the input with nick button under it.
GPL (Commons, MesserWoland) — [Commons](https://commons.wikimedia.org/wiki/File:XChat_2.8.0_PL.png)

**HexChat 2.16 (2021)** — `.../screens/2021-hexchat-2.16.png`
The XChat layout today: channel tree on the left, timestamps in the
`[HH:MM:SS]` column, nicks coloured per user, joins and parts in grey, and
the user list on the right. GPLv2 — [Commons](https://commons.wikimedia.org/wiki/File:Hexchat_2.16.0_screenshot.png)

**Quassel 0.14 (2022)** — `.../screens/2022-quassel-0.14.png`
Dark theme. Network/channel tree with unread highlights, topic bar,
three-column messages (time, nick, text), nick list with ops/voiced groups.
GPL — [Commons](https://commons.wikimedia.org/wiki/File:Quassel_IRC_0.14.0_screenshot.png)

**ICQ/AIM/MSN-era buddy lists**
- MSN Messenger 1.0 (1999) — `.../screens/1999-msn-messenger-1.0.png`: a
  narrow window with "Contacts Currently Online / Not Online" groups and
  Add/Send/Status buttons. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:MSN_Messenger_1.0.png)
- AIM 4.7 (2001) — `.../screens/2001-aim-4.7.png`: a buddy list with
  Buddies/Family/Co-Workers groups and counts (0/7), and an ad banner at the
  top. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:AIM_4.7_screenshot.png)
- Windows Live Messenger (2009) — `.../screens/2009-windows-live-messenger.png`.
  Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Windows_Live_Messenger_Screenshot.png)
- Miranda IM (2007) — `.../screens/2007-miranda-im-contacts.png`: a
  multi-protocol contact list (AIM, ICQ, IRC, Jabber, MSN, Skype, Yahoo)
  with protocol and status icons. GPL — [Commons](https://commons.wikimedia.org/wiki/File:Miranda_IM_contact_list.png)
- Skype for Business (2016) — `.../screens/2016-skype-for-business.png`:
  the enterprise buddy list with presence colours and a status note.
  Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Skype_for_Business_screenshot.png)

**Jabber/XMPP**
- Psi 0.11 (2007) — `.../screens/2007-psi-0.11.png`: a roster with
  coloured status icons. GPL — [Commons](https://commons.wikimedia.org/wiki/File:Psi-0.11.png)
- Pidgin 2.10.9 (2014) — `.../screens/2014-pidgin-2.10-buddylist.png`:
  groups for Amigos/Serviços/Bate-papos (chats), with joined MUC rooms
  listed as buddies. Public domain — [Commons](https://commons.wikimedia.org/wiki/File:Pidgin_2.10.9.png)
- Gajim (2023) — `.../screens/2023-gajim.png`: a modern XMPP client with a
  workspace rail, a chat list with previews and unread counts, and a chat
  view with name/time headers, a reaction chip and a composer. CC BY-SA 4.0 — [Commons](https://commons.wikimedia.org/wiki/File:Gajim_Screenshot.png)
- Conversations 2.17 (Android, 2024) — `.../screens/2024-conversations-2.17.jpg`:
  a bubble chat with reactions. CC BY-SA 4.0 — [Commons](https://commons.wikimedia.org/wiki/File:Screenshot_Conversations_2_17.jpg)

**Campfire (37signals, 2006)**
- `.../screens/2006-campfire-room-highlight.gif`: a crop of the room
  transcript from the 2006 home page. It is a two-column table with a bold
  right-aligned name column and the message text, timestamps ("4:00 PM")
  as rows of their own, and highlighted rows in pale yellow. Wayback copy
  of campfirenow.com, no licence stated (37signals) — [Wayback 2006-03-01](https://web.archive.org/web/20060301214147/http://www.campfirenow.com/)
- `.../screens/2006-campfire-lobby.gif`: the Lobby with room cards (name
  as a big link, "Active 2 minutes ago", topic, people in the room with
  guests marked). Same source.
- `.../screens/2007-campfire-room.png`: the full room. Room tabs across
  the top (Lobby, All Talk, Files & Transcripts), the transcript in the
  name|text table with inline image previews and file uploads, a wide input
  box with "Send message", and a right column for the room topic, "Who's
  here", the guest-access link and the latest files. Wayback 2007-01-04 — [Wayback](https://web.archive.org/web/20070104013856/http://www.campfirenow.com/)

**HipChat (2010)** — `.../screens/2010-hipchat-room.png`
An annotated marketing image of a room. Lobby/room tabs with a lock icon
for private rooms, a name column with the text and timestamps on the
right, pasted code kept monospaced, and an inline image preview. The right
column lists the people in the room, and a yellow icon means idle. Wayback
copy of hipchat.com/img/screenshots/chat_room.png, no licence stated
(Atlassian/HipChat) — [Wayback 2010-12-30](https://web.archive.org/web/20101230212748/http://www.hipchat.com/)

**Flowdock (2013)** — `.../screens/2013-flowdock-mac.png`
Mac app promo. A team inbox column on the left (integration events from
GitHub, Zendesk and others, threads as colour-coded cards), the chat column
on the right, and a flow tab bar on top. A small image, with details hard
to read. Wayback copy of flowdock.com assets, no licence stated — [Wayback 2013-01-12](https://web.archive.org/web/20130112204148/https://www.flowdock.com/)

**Gitter (2017)** — `.../screens/2017-gitter.png`: a room rail, a wide
message list with avatar+name grouping and a right column of people avatars.
MIT — [Commons](https://commons.wikimedia.org/wiki/File:Gitter2017.png)

### Inferences
- Campfire's 2006 transcript is the same design as IRC's nick column: a
  name column, text, time-only rows and highlights, made into HTML. Its
  right column ("Who's here", files) was the first "details panel".
- The buddy list's grouped presence list became today's DM section, with
  its status dots.

### Gaps
- **No screenshot found** for ICQ (Wikipedia shows only the logo; the
  Wayback ICQ product pages yielded only buttons), Lotus/IBM Sametime
  (Commons search returned nothing relevant), Yammer (Wayback 2013 yielded
  only trackers), or a Jabber client's chat window from the 2000s (only
  rosters).
- The years for mIRC and ircII are not known exactly. The Wikipedia/Commons
  pages give no version.

---

## Q3. Current clients (as of late 2026): what do they look like?

### Takeaway
They have nearly all converged on the sidebar chat (layout 5) wrapped in an
app rail (layout 6). The clients differ in the stream (Zulip topics,
Twist threads, Teams posts vs threads, Google in-line threads), in how they
group messages, and in how they use the right-hand panel (thread, details,
members).

### Cited Findings

**Slack, classic (shown: ~2018–2020 macOS, Dracula theme)** — `.../screens/2018-slack-classic-dracula.png`
A dark workspace rail with team icons labelled ⌘1–⌘7 and a "+" button.
The sidebar has the workspace name with a presence dot, "All Threads" and a
CHANNELS (20) section of `#` channels, the active one highlighted. The
header has `#general` in bold with star, member count, pins, topic, call,
settings, details-pane toggle, search, @ and star buttons. Date dividers
are centred lines. Messages are grouped by avatar, bold name and grey
time; system "joined" lines are in italics. The composer is a bordered
"Message #general" box with "+" and emoji. CC BY-SA 4.0 (Commons, 2020); UI
© Slack — [Commons](https://commons.wikimedia.org/wiki/File:Dracula_Theme_being_used_on_Slack.png)

**Slack, 2023 redesign**
- `.../screens/2023-slack-redesign-annotated.png`: Stanford UIT's
  annotated screenshot of the new layout. A left tab rail
  (Home/DMs/Activity/More, avatar, create button) sits beside the workspace
  sidebar (Threads, Drafts & sent, channel sections, DMs, Apps). The
  channel view has a header, messages and a composer, and numbered callouts
  explain each part. No licence stated (Stanford University IT) — [Stanford UIT sidebar page](https://uit.stanford.edu/service/slack/redesign2023/sidebar)
- `.../screens/2023-slack-home-filter.png` (Home sidebar filter: All
  activity / Unreads only / Mentions only / Custom by section; Everyone /
  external people) and `.../screens/2023-slack-dms-tab.png` (DMs tab with
  "Find a DM" and an Unreads toggle). Same source.
- `.../screens/2023-slack-launch-sidebar.png` and
  `.../screens/2023-slack-launch-tab-rail.png`: stills from Slack's launch
  GIF. One shows the workspace switcher (Am/As/Ae) and sidebar; the other
  shows the tab rail (DMs, Activity, Later, More, search, "+") next to
  Activity cards with reaction chips. `.../screens/2023-slack-redesign-create-menu.png`
  shows the "+" create menu (Message, Canvas, Huddle, Channel). Slack blog
  images, no licence stated — [Slack blog: A redesigned Slack built for focus](https://slack.com/blog/productivity/a-redesigned-slack-built-for-focus)

**Microsoft Teams**
- Classic (2017) — `.../screens/2017-microsoft-teams-classic.png`: a
  small, low-resolution image. The left app rail has a purple accent, then
  a teams/channels tree and a channel's Posts tab with a Planner tab, and a
  conversation panel on the right. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Microsoft_Teams_Desktop_Application_Screenshot.png)
- New Teams (web, 2023) — `.../screens/2023-microsoft-teams-new-web.png`:
  the app rail (Activity, Community, Chat, Calendar), a Chat list with a
  "Recent" section, and a chat with Chat/Files/Photos tabs. Its own
  messages sit in right-aligned grey bubbles, and the composer has a
  formatting toolbar. This is the free/personal Teams, not a team channel.
  CC0 on Commons; UI © Microsoft — [Commons](https://commons.wikimedia.org/wiki/File:Microsoft_Teams_Web_View_2_React.png)

**Google Chat (2021–)**
- `.../screens/2021-google-chat-home.png`: Chat with the left nav
  (Shortcuts: Home, Mentions, Starred; Direct messages; Spaces; Apps) and
  the "Home" welcome page. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Google_Chat_Home.png)
- `.../screens/2021-google-chat-space.png`: a space with Chat/Files/Tasks
  tabs, an empty state and the composer. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Google_Chat_space.png)

**Zulip**
- `.../screens/2025-zulip-light.png` and `.../screens/2025-zulip-dark.png`:
  the left sidebar has VIEWS icons, DIRECT MESSAGES, then CHANNELS each with
  their topics nested and indented (e.g. general → "moving to Zulip") and
  unread counts. The header is a breadcrumb "general › moving to Zulip".
  Messages are grouped by sender with an avatar, and reaction chips carry
  names. Images from Zulip's landing-page assets in the zulip/zulip repo
  (Apache 2.0) — [GitHub path static/images/landing-page/hello/original/](https://github.com/zulip/zulip/tree/main/static/images/landing-page/hello/original)
- `.../screens/2025-zulip-topic-view.png`: the topic view with a recipient
  bar ("general › moving to Zulip"), code blocks, LaTeX, a reaction chip,
  and a composer marked "Message / Drafts". Same source.
- `.../screens/2025-zulip-inbox.png`: Inbox, "Overview of your
  conversations with unread messages". It has a "Standard view" selector, a
  filter, and PINNED CHANNELS / OTHER CHANNELS groups, each topic a row
  with an unread count. Same repo — [static/images/landing-page/engineers/inbox.png](https://github.com/zulip/zulip/blob/main/static/images/landing-page/engineers/inbox.png)
- `.../screens/2023-zulip-demo.png`: an older (≤ 8.x) Zulip
  with streams in the sidebar and stream/topic recipient bars. Apache 2.0 — [Commons](https://commons.wikimedia.org/wiki/File:Zulip_screenshot_of_demo_content.png)

**Mattermost**
- 2016 — `.../screens/2016-mattermost.png`: a team name panel, a sidebar
  of CHANNELS / PRIVATE GROUPS / DIRECT MESSAGES, and system messages in a
  plain stream. Apache 2.0 — [Commons](https://commons.wikimedia.org/wiki/File:Mattermost_UI.png)
- 2019 — `.../screens/2019-mattermost-reply-thread.png`: a blue sidebar,
  the channel, and a right-hand reply (thread) panel. CC BY-SA 4.0 — [Commons](https://commons.wikimedia.org/wiki/File:Mattermost_reply.png)

**Rocket.Chat (2017)** — `.../screens/2017-rocketchat.png`: a dark
sidebar (Channels, Private Groups, Direct Messages), the channel header
with topic, a red announcement banner, avatar-grouped messages and a
composer. CC BY-SA 4.0 — [Commons](https://commons.wikimedia.org/wiki/File:Rocket.Chat_UI.png)

**Discord (shown: ~2020)** — `.../screens/2020-discord.png`: a small
image of the **Friends/Home** view. The server rail is on the far left,
then DMs, "Add Friend", and an "Active Now" column on the right. Fair use — [Wikipedia](https://en.wikipedia.org/wiki/File:Discord_screenshot.png)
*It does not show a server's channel list and member list. See Gaps.*

**Element (Matrix)**
- Element Web/Desktop 1.12 (2023) — `.../screens/2023-element-1.12.webp`:
  dark theme. A space rail of round icons with badges, a Home list with
  filter chips (Unreads / People / Rooms), a room header with a member
  avatar stack (224), a timeline with bridged-feed cards, collapsed
  membership events ("expand"), date dividers (Yesterday/Today), and a
  "Send an unencrypted message…" composer. AGPL — [Commons](https://commons.wikimedia.org/wiki/File:Element_1.12.7_screenshot.webp)
- Element X (mobile, 2023) — `.../screens/2023-element-x-composer.png`:
  a bubble with a reply quote, and a rich-text composer with a formatting
  bar (B, I, U, S, lists, send). Element blog, no licence stated — [Element X Ignition](https://element.io/blog/element-x-ignition/)

**ONCE Campfire (37signals, 2024)**
- `.../screens/2024-once-campfire-room.png`: an "All Talk" room. Messages
  are rounded bubbles with avatar, name and time, and your own messages sit
  on the right. Date pills are centred, reaction chips show avatars, and
  the composer is minimal (search, chat, attach, format, send). The right
  column has people avatars at the top and the rooms as pills (Travel,
  Design, Cash Money…) with a "+". once.com, no licence stated — [once.com/campfire](https://once.com/campfire)
- `.../screens/2024-once-campfire-dark-thread.png` (dark theme with
  threaded replies) and `.../screens/2024-once-campfire-mobile.png` (three
  phone screens: room, room members, profile). Same source.
- Campfire was relaunched in 2024 and, per a secondary source, open-sourced
  in 2025 — [Cloudron forum](https://forum.cloudron.io/post/112828) (not verified at a primary source)

**Pumble (2026)** — `.../screens/2026-pumble-desktop.webp`: the clearest
"full Slack-like" layout in the set. A top bar has an app grid, workspace
name, history and search. The sidebar holds Create new, Threads, Direct
messages, Mentions & reactions, Saved, Drafts & scheduled, then Favorites
/ Channels / Direct messages sections. The channel header has call buttons,
member count, pin and info. Messages are avatar-grouped, with a "4 replies
· Last reply today · View thread" footer and a calendar app card with
Yes/Maybe/No buttons. The composer has a full format toolbar, "Eric is
typing", and a right **Thread** panel with its own Reply composer and
"Also send to #marketing". pumble.com, no licence stated — [pumble.com](https://pumble.com/)

**Twist (thread-first)** — `.../screens/2022-twist-thread.jpg`: a sidebar
(Search, Inbox, Saved, Messages, then Channels). The thread reads like a
document: a large title, "64 participants · #Product Launch", a first post
with a reaction row, and replies below. A mobile Inbox Zero screen is
overlaid. This is a video poster image from twist.com, no licence stated
(Doist) — [twist.com](https://twist.com/)

**Buzz (Block, July 2026)** — `.../screens/2026-buzz-channel-thread.png`,
`.../screens/2026-buzz-channel-agents.png`. A light sidebar with search,
Inbox, Agents, sections per group, channels with unread dots, and DMs. The
channel header has member, huddle and settings buttons. A centred "NEW"
divider marks unread. Messages are avatar+name+time with reaction and
reply chips. An agent ("Fizz") posts a structured reply in the stream. The
composer has @, attach, emoji and format buttons. Images from the block/buzz
repo docs; the project is reported as Apache-2.0 — [block/buzz README](https://github.com/block/buzz); launch and model — [Hostinger explainer](https://www.hostinger.com/uk/tutorials/what-is-buzz), [flaviocopes.com/buzz](https://flaviocopes.com/buzz/)
- Buzz is a free, open-source team chat from Block, released 21 Jul 2026.
  It has channels, threads, DMs and voice, and AI agents are workspace
  members. Communities run on a Nostr relay — [Hostinger](https://www.hostinger.com/ph/tutorials/?p=131589); [eesel.ai](https://www.eesel.ai/blog/buzz-app)

### Inferences
- Pumble and Buzz show what a 2026 "default" team chat looks like. Our app
  will be compared against them first.
- Zulip's and Twist's screens are the only ones that make the **topic** the
  primary object. Slack, Teams (threads layout), Google Chat and Buzz all
  put threads in a side panel off one channel stream.
- ONCE Campfire is the deliberate counter-example: one column of bubbles,
  rooms as pills on the right, almost no chrome.

### Gaps
- **Discord**: no free or vendor image of the current server view (server
  rail, channel list with categories, member list) was found. Discord's
  site only has video posters, and the Wikipedia image is the Friends page.
- **Teams**: no image of the 2024–25 unified chat+channels list or of a
  channel in posts vs threads layout. Microsoft Learn pages yielded only an
  Open Graph image.
- **Google Chat**: no image of the legacy "threaded by topic" spaces or of
  current in-line threads.
- **Zulip**: no image of the Recent conversations view. Only Inbox was in
  the repo's landing-page assets; the help-centre pages did not expose
  image URLs to curl.
- **Element X desktop/web** was not found. Only a cropped mobile composer.
- **Chanty**: the homepage has many CDN images, but none was downloaded or
  checked.
- No Slack image from 2014 (pre-workspace-rail). The Wayback slack.com
  captures only gave icons and a video thumbnail that failed to download.

---

## Q4. Terminal clients: how do they lay out team chat?

### Takeaway
Terminal team-chat clients use the IRC three-pane frame: buffer/room list,
message pane, optional member list, then a status bar and input line.
The modern ones (gomuks, discordo, iamb) add box-drawn borders and
vim-style windows. They map Slack/Matrix/Discord/Zulip concepts onto that
frame without changing it.

### Cited Findings
- **irssi 1.2.3 (2019)** — `.../screens/2019-irssi-1.2.png`: one window,
  with the topic line at the top, `HH:MM <nick>` lines, a blue status bar
  with the window list (`[Act: 2,3]`), and the input line. GPL — [Commons](https://commons.wikimedia.org/wiki/File:Irssi_1.2.3_screenshot.png)
- **WeeChat 3.4 (2022)** — `.../screens/2022-weechat-3.4.png`: a buflist
  on the left (numbered buffers, highlights coloured), the chat with time,
  right-aligned nick and a `│` separator, a nicklist on the right, title
  and status bars, and the input. GPLv3 — [Commons](https://commons.wikimedia.org/wiki/File:WeeChat_3.4_screenshot.png)
- **wee-slack in WeeChat (2018)** — `.../screens/2018-wee-slack-weechat.gif`
  (animated) and the still `.../screens/2018-wee-slack-vs-slack-web.png`:
  WeeChat on top and the Slack web client below, showing the same #test
  channel. Slack's "typing" appears in WeeChat's status bar. From the
  wee-slack README (MIT project) — [wee-slack](https://github.com/wee-slack/wee-slack)
- **zulip-terminal (2022)** — `.../screens/2022-zulip-terminal.png`: a left
  column of views and streams, a centre with stream › topic recipient
  headers and messages, a right column of users with presence, and a footer
  with key hints. From the README (Apache 2.0 project) — [zulip-terminal](https://github.com/zulip/zulip-terminal)
- **gomuks 0.2.4 TUI (2022)** — `.../screens/2022-gomuks-0.2.4.png`: a
  room list grouped by tags on the left, the timeline in the centre, a
  member list on the right, and the input line. AGPL — [Commons](https://commons.wikimedia.org/wiki/File:Gomuks_0.2.4_screenshot.png)
- **gomuks web (2025)** — `.../screens/2025-gomuks-web.png`: the rewrite,
  now a web UI. A room list with bridge avatars, a timeline, and a right
  member panel. From preview.png in the repo — [gomuks](https://github.com/gomuks/gomuks)
- **iamb (2024)** — `.../screens/2024-iamb-room.png` and
  `.../screens/2024-iamb-split.png` (stills from the README demo GIF
  `.../screens/2024-iamb-demo.gif`): box-bordered windows titled with the
  room name, a date line, `@user:server` coloured sender, wrapped text,
  `[HH:MM:SS]` at the right, read-receipt initials in the margin, a vim
  `-- INSERT --` / `:command` line, and horizontal splits holding two rooms
  at once. iamb.chat (Apache-2.0 project) — [iamb README](https://github.com/ulyssa/iamb)
- **senpai (2024)** — `.../screens/2024-senpai.png`: a narrow channel list
  with unread markers on the left, then time, right-aligned coloured nick
  and text, a member list on the right, and highlighted mentions. From
  sr.ht; licence not checked — [senpai](https://git.sr.ht/~delthas/senpai)
- **discordo (2025)** — `.../screens/2025-discordo.png`: a Discord TUI in a
  dark theme with a guild/channel tree on the left, messages in a bordered
  pane with inline image previews, and the input at the bottom. From the
  README; licence not checked — [discordo](https://github.com/ayn2op/discordo)

### Inferences
- The TUI needs the same parts every time: a scrollable conversation list
  with unread/highlight colours, a stream with a fixed-width time column and
  a right-aligned name column, a status bar for typing and activity, and a
  single input line. WeeChat's buflist and iamb's splits are the two best
  models for showing threads in a terminal: a thread as its own buffer, or
  as a split.

### Gaps
- No terminal client showed a thread side panel. zulip-terminal and iamb
  were the closest, by opening threads as views. Not verified from images.

---

## Q5. Recurring visual elements

### Takeaway
The same building blocks appear everywhere. They are listed below with the
images that show each one best.

### Cited Findings (all from the images above)
- **Workspace/server rail.** Square team icons with ⌘-number labels
  (`2018-slack-classic-dracula.png`); round space icons with badges
  (`2023-element-1.12.webp`); Discord server rail (`2020-discord.png`);
  Gajim workspace rail (`2023-gajim.png`). In 2023 Slack turned this rail
  into a tab rail (`2023-slack-launch-tab-rail.png`), like Teams' app rail
  (`2023-microsoft-teams-new-web.png`).
- **Sidebar sections.** Channels / DMs / Apps with collapse arrows and "+"
  (Slack, Pumble, Buzz); topics nested under channels (Zulip); tags/groups
  (gomuks); filter chips over a unified list (Element Home, Slack Home
  filter, Teams 2024).
- **Channel header.** Name, then topic, member count/avatar stack, call or
  huddle, pins, details, search (`2018-slack-classic-dracula.png`,
  `2026-pumble-desktop.webp`). Zulip uses a breadcrumb (channel › topic).
- **Message rendering.** "Cozy": avatar, bold name and grey time, with
  later messages from the same sender grouped under one header (Slack,
  Pumble, Zulip, Buzz, Gajim). "Compact/IRC": `time name text` on one line
  (all IRC clients, Campfire 2006 table, TUIs). "Bubbles": Teams personal,
  ONCE Campfire, Conversations, Element X.
- **Thread side panel.** Mattermost 2019, Pumble, Buzz (reply chips), Slack
  "All Threads". The thread panel has its own composer and an "Also send to
  #channel" checkbox (`2026-pumble-desktop.webp`).
- **Composer with toolbar.** Format toolbar above the input (Pumble),
  toolbar below (Teams), minimal + and emoji (Slack classic), mobile format
  bar (Element X), typing indicator under the composer (Pumble).
- **Unread markers.** A centred "NEW" divider (`2026-buzz-channel-thread.png`),
  date dividers (Slack, Element, Campfire 2024), unread counts in the
  sidebar and Inbox (Zulip), bold or coloured buffers (WeeChat, senpai).
- **Reaction chips.** Emoji with a count in rounded pills (Pumble, Twist,
  Gajim). Zulip shows names in the chip; ONCE Campfire shows avatars in it.
- **Presence dots.** A green dot on the avatar or name (Slack, Pumble DMs,
  zulip-terminal user list), buddy-list status icons (Psi, Miranda, Skype
  for Business), and HipChat's "yellow = idle".
- **Density.** Highest in TUIs and IRC GUIs (one line per message), lowest
  in ONCE Campfire and Twist. Slack and Element offer both (compact/IRC
  layouts are a setting; not verified from images here).
- **Themes.** Dark and light versions of the same screen:
  `2025-zulip-light.png` / `2025-zulip-dark.png`; custom sidebar themes on
  Slack (`2018-slack-classic-dracula.png`); ONCE Campfire dark.

### Inferences
- A single "message row" design should have three densities (compact/IRC,
  cozy, bubble). The TUI is always compact.
- An unread "NEW" divider and per-conversation unread counts appear in
  every era. They are must-haves for all three UIs.

### Gaps
- The settings screens for compact vs cozy (Slack "Message display",
  Element "IRC/Modern/Bubble" layouts) were not captured.

---

## Q6. Sources and licences

### Takeaway
20 images are free-licensed via Commons; 9 are Wikipedia fair-use; the rest
are vendor, university, project-README or Wayback images with no stated
licence. **Keep the report private.**

### Cited Findings

| File | Client | Source | Licence / author |
|---|---|---|---|
| 1993-ircii.png | ircII | https://commons.wikimedia.org/wiki/File:Ircii.png | BSD, Rhapsody Scarlet |
| 1999-msn-messenger-1.0.png | MSN Messenger 1.0 | https://en.wikipedia.org/wiki/File:MSN_Messenger_1.0.png | Non-free (fair use) |
| 2000s-mirc.png | mIRC | https://en.wikipedia.org/wiki/File:MIRC_Screenshot.png | Non-free (fair use) |
| 2001-aim-4.7.png | AIM 4.7 | https://en.wikipedia.org/wiki/File:AIM_4.7_screenshot.png | Non-free (fair use) |
| 2006-campfire-lobby.gif | Campfire | https://web.archive.org/web/20060301214147/http://www.campfirenow.com/ (images/shot-lobby.gif) | No licence stated (37signals) |
| 2006-campfire-room-highlight.gif | Campfire | same, images/shot-highlight.gif | No licence stated (37signals) |
| 2007-campfire-room.png | Campfire | https://web.archive.org/web/20070104013856/http://www.campfirenow.com/ (homeshot-successful07.png) | No licence stated (37signals) |
| 2007-miranda-im-contacts.png | Miranda IM | https://commons.wikimedia.org/wiki/File:Miranda_IM_contact_list.png | GPL |
| 2007-psi-0.11.png | Psi 0.11 | https://commons.wikimedia.org/wiki/File:Psi-0.11.png | GPL |
| 2008-xchat-2.8.png | XChat 2.8 | https://commons.wikimedia.org/wiki/File:XChat_2.8.0_PL.png | GPL, MesserWoland |
| 2009-windows-live-messenger.png | Windows Live Messenger | https://en.wikipedia.org/wiki/File:Windows_Live_Messenger_Screenshot.png | Non-free (fair use) |
| 2010-hipchat-room.png | HipChat | https://web.archive.org/web/20101230212748/http://www.hipchat.com/ (img/screenshots/chat_room.png) | No licence stated (HipChat/Atlassian) |
| 2013-flowdock-mac.png | Flowdock | https://web.archive.org/web/20130112204148/https://www.flowdock.com/ | No licence stated |
| 2014-pidgin-2.10-buddylist.png | Pidgin 2.10.9 | https://commons.wikimedia.org/wiki/File:Pidgin_2.10.9.png | Public domain |
| 2016-mattermost.png | Mattermost | https://commons.wikimedia.org/wiki/File:Mattermost_UI.png | Apache 2.0 |
| 2016-skype-for-business.png | Skype for Business | https://en.wikipedia.org/wiki/File:Skype_for_Business_screenshot.png | Non-free (fair use) |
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
| 2022-zulip-terminal.png | zulip-terminal | https://user-images.githubusercontent.com/9568999/169362381-3c2b19e2-2176-4ad0-bd41-604946432512.png (README) | Project README (Apache 2.0 project) |
| 2023-element-1.12.webp | Element 1.12.7 | https://commons.wikimedia.org/wiki/File:Element_1.12.7_screenshot.webp | AGPL |
| 2023-element-x-composer.png | Element X | https://element.io/blog/content/images/2023/09/ex-format-1.png | No licence stated (Element) |
| 2023-gajim.png | Gajim | https://commons.wikimedia.org/wiki/File:Gajim_Screenshot.png | CC BY-SA 4.0 |
| 2023-microsoft-teams-new-web.png | New Teams (web, personal) | https://commons.wikimedia.org/wiki/File:Microsoft_Teams_Web_View_2_React.png | CC0 per uploader (UI © Microsoft) |
| 2023-slack-redesign-annotated.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/06/New%20Slack%20sidebar.png | No licence stated (Stanford UIT) |
| 2023-slack-home-filter.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/09/Home%20filter.png | No licence stated (Stanford UIT) |
| 2023-slack-dms-tab.png | Slack 2023 | https://uit.stanford.edu/sites/default/files/images/2023/11/09/DM%20view.png | No licence stated (Stanford UIT) |
| 2023-slack-launch-sidebar.png, 2023-slack-launch-tab-rail.png | Slack 2023 | https://d34u8crftukxnk.cloudfront.net/slackpress/prod/sites/6/Launch-hero.gif (frames 300, 550) | No licence stated (Slack) |
| 2023-slack-redesign-create-menu.png | Slack 2023 | https://d34u8crftukxnk.cloudfront.net/slackpress/prod/sites/6/IA4-Hero-920x920%402x.png | No licence stated (Slack) |
| 2023-zulip-demo.png | Zulip | https://commons.wikimedia.org/wiki/File:Zulip_screenshot_of_demo_content.png | Apache 2.0, Zulip contributors |
| 2024-conversations-2.17.jpg | Conversations 2.17 | https://commons.wikimedia.org/wiki/File:Screenshot_Conversations_2_17.jpg | CC BY-SA 4.0 |
| 2024-iamb-demo.gif, 2024-iamb-room.png, 2024-iamb-split.png | iamb | https://iamb.chat/static/images/iamb-demo.gif | Project demo (Apache-2.0 project) |
| 2024-once-campfire-room.png, -dark-thread.png, -mobile.png | ONCE Campfire | https://once.com/assets/images/campfire-01.png, -03.png, -02.png | No licence stated (37signals) |
| 2024-senpai.png | senpai | https://git.sr.ht/~delthas/senpai/blob/master/senpai.png | Repo image, licence not checked |
| 2025-discordo.png | discordo | https://raw.githubusercontent.com/ayn2op/discordo/HEAD/.github/preview.png | Repo image, licence not checked |
| 2025-gomuks-web.png | gomuks (web) | https://raw.githubusercontent.com/gomuks/gomuks/HEAD/preview.png | Repo image (AGPL project) |
| 2025-zulip-inbox.png | Zulip Inbox | https://github.com/zulip/zulip/blob/main/static/images/landing-page/engineers/inbox.png | Repo asset (Apache 2.0 repo) |
| 2025-zulip-light.png, 2025-zulip-dark.png, 2025-zulip-topic-view.png | Zulip | https://github.com/zulip/zulip/tree/main/static/images/landing-page/hello/original (screen-1, screen-1-dark, screen-2) | Repo asset (Apache 2.0 repo) |
| 2026-buzz-channel-thread.png, 2026-buzz-channel-agents.png | Buzz (Block) | https://github.com/block/buzz/tree/HEAD/docs/assets/screenshots | Repo docs (project reported Apache-2.0) |
| 2026-pumble-desktop.webp | Pumble | https://pumble.com/assets/images/schema/pumble-desktop-app-screenshot.webp | No licence stated (CAKE.com) |

### Inferences
- Free images exist for nearly all the open-source clients. For the
  commercial leaders (Slack, Teams, Google Chat, Discord), only fair-use,
  vendor or third-party images exist. Those should be replaced by our own
  screenshots or wireframes before anything is published.

### Gaps
- No screenshot was found for ICQ, Lotus/IBM Sametime, Yammer/Viva Engage,
  Chanty, the current Discord server view, Teams' 2024–25 unified
  chat+channels or threaded-channel layout, Google Chat threads, Zulip
  Recent conversations, or Element X on desktop.
- Image years are the capture or version year where known. For
  `1993-ircii.png` and `2000s-mirc.png`, the year is the era, not the
  capture date.
