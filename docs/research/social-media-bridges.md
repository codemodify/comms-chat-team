# Bridge open networks first, rent Meta later

Of the 22 platforms checked, the D5 model works fully and cheaply on the open networks: Bluesky and Mastodon support posts, replies, mentions and DMs. The chat networks (Telegram, Discord, IRC, email, Slack, Matrix) work too, but by mirroring rooms rather than mapping posts. All of them run on credentials the business registers itself, cost nothing, and can be consumed over outbound connections from a server behind NAT. X is the next-best fit. It allows bring-your-own keys and has an outbound event stream, but it is now pay-per-use (**$0.015 per post, $0.20 if the post contains a link**). Since February 2026 a self-serve app may reply only to people who @mention or quote the account, which partly breaks "reply in the thread answers publicly". The Meta family (Facebook Pages, Instagram, Threads, Messenger) has the richest comment and DM APIs. It is feasible for a business that creates its own Meta developer app, but every event arrives by webhook to a public HTTPS endpoint, and Instagram fetches media from a public URL. LinkedIn, TikTok, Pinterest and Reddit gate production use behind vetting, audits or approval. In practice they work only through one vendor-run, reviewed app plus a relay or OAuth broker, which is a service this project has so far chosen not to run (D7 rules out a push relay). The recommended path has four tiers. Build a connector core modelled on mautrix bridgev2 and Chatwoot. Prove it on Bluesky, Mastodon, Telegram, Discord, IRC and email. Add X and YouTube with each install's own keys, then Meta with each install's own app. Gate LinkedIn, TikTok and Pinterest on a separate decision to run a vendor relay. This report builds on the general team chat research in [team-chat-apps.md](team-chat-apps.md) and does not repeat it.

## Three access regimes decide feasibility more than the APIs do

Almost every platform can publish, and most can read comments back. What separates them is **who must hold an approved developer app, and how events reach a server with no public address**. The platforms fall into three groups.

**Self-registered and outbound.** The business registers its own credentials in minutes: a Bluesky app password or atproto OAuth, a Mastodon OAuth app created on its instance, a Telegram BotFather token, a Discord application, a Slack app, an IRC nick, or a mailbox. No review is needed, and events arrive over outbound WebSockets, long-polls or polling.

**Bring-your-own developer keys with friction.** X, YouTube, and Meta for technically capable admins belong here. X and YouTube can run on outbound connections. Meta needs inbound webhooks.

**Vendor app or nothing.** LinkedIn, TikTok, Pinterest, Reddit and WhatsApp-for-others gate production use behind vetting, audits, Tech Provider status or approval. Only a vendor that holds one reviewed app can offer it to many self-hosted installs.

The table summarises all 22 platforms. "Self" means each install uses its own credentials. "Vendor" means a single reviewed app operated by the product's vendor.

| Platform | Publish | Comments → thread, reply publicly | Mentions | DMs → thread | Cost | Access | Events behind NAT | Verdict |
|---|---|---|---|---|---|---|---|---|
| Bluesky | Posts; ~1,666 creates/h | Yes | Yes | Yes (chat service, DM-scoped credential) | Free | Self | Poll notifications / Jetstream (outbound) | **Tier 1** |
| Mastodon | Statuses | Yes | Yes | `direct` visibility | Free | Self (per-instance OAuth app) | Streaming WebSocket (outbound) | **Tier 1** |
| Telegram | Channel/group messages | Reply chains, forum topics | Commands, replies | Business connection | Free | Self (bot token) | `getUpdates` long-poll | **Tier 1** |
| Discord | Forum posts via webhook | Threads | Yes | Bot DMs | Free | Self (<100 guilds, no verification) | Gateway WebSocket | **Tier 1** |
| IRC | Messages | No native threads (`+reply` tag) | Nick highlights | Queries | Free | None | Outbound TCP | **Tier 1** |
| Email | SMTP | `Message-ID` threading | — | Each sender a thread | Free | Self (mailbox) | IMAP IDLE | **Tier 1** |
| RSS/Atom | Hosted feed needs public URL | Read-only | — | — | Free | None | Polling | **Tier 1, inbound only** |
| X | Text, media, polls; $0.015/post, $0.20 with URL | **Only when summoned** | Yes (Activity API) | Yes; $0.010 read, $0.015 send | Prepaid pay-per-use | Self keys preferred | Activity stream (outbound) | **Tier 2** |
| YouTube | Video only; 100 uploads/day | Yes, with moderation | — | None exist | Free, 10k units/day | Self (Google Cloud project) | Comment polling | **Tier 2** |
| Slack | Channels | Threads | Yes | Yes | Free; history throttled | Self | Socket Mode | **Tier 2** |
| Matrix | Rooms | Threads | Yes | Yes | Free | Self (bot login) | `/sync` (outbound); appservice needs inbound | **Tier 2** |
| Nostr | Notes | Replies | Yes | NIP-17 | Free | Self (keypair) | Relay WebSockets | **Tier 2** |
| Facebook Pages | Text, link, photo, video; native schedule 10 min–30 days | Yes | Yes | Via Messenger | Free | Self app (app roles) or vendor + App Review | Webhooks only (public HTTPS); comments pollable | **Tier 3** |
| Instagram | Media only, JPEG, public URL, 50–100/24h | Yes | Yes | Yes (24h window) | Free | Same as FB | Webhooks; comments pollable | **Tier 3** |
| Threads | 500 chars; 250 posts and 1,000 replies/24h | Yes, plus reply approvals | Yes | **No API** | Free | Same; 60-day token refresh | Webhooks; replies pollable | **Tier 3** |
| Messenger | — | — | — | Yes; 24h window, 7-day human-agent tag | Free | Same | Webhooks only | **Tier 3** |
| WhatsApp Business | No posts | — | — | Yes; templates outside 24h | 1,000 free service msgs/number/month, then charged | Self app + verification; Tech Provider for others | Webhooks (mTLS) only | **Optional, after Tier 3** |
| LinkedIn pages | All post types | Yes, reply as org | `SHARE_MENTION` | **No page DM API** | Free | **Vendor** (vetted CMA) | Webhooks + 60-day pull | **Tier 4** |
| TikTok | Video/photo; private until audit | Not confirmed | Not confirmed | Not confirmed | Free | **Vendor** (audit) | Polling | **Tier 4, publish only** |
| Pinterest | Pins; sandbox on Trial | Not confirmed | — | — | Free | **Vendor** (Standard access) | Polling | **Tier 4, publish only** |
| Reddit | Subreddit posts | Classic API (unverified) | — | — | 100 QPM free; commercial negotiated | Approval since Nov 2025 | Polling | **Tier 4 or skip** |
| Teams | Channels | Threads | — | — | — | Azure bot (unverified) | **Public HTTPS required** | **Tier 4** |

Two cross-cutting facts follow from the table. First, **D5's "one channel bridged to one account" fits the social platforms, but not the chat networks**. On Discord, IRC, Slack, Matrix and Telegram groups, the bridged object is a room, not an account. The bridge must therefore support a second mode: one channel mirrored to one external room. That is the matterbridge "gateway" model, and it sits alongside the post-as-thread model. Second, **DMs are the weakest primitive**. Threads, LinkedIn pages and YouTube have no DM API at all. Every Meta DM channel runs inside a 24-hour customer-service window. On X, each DM read and send is billed.

## Meta has the best inbox APIs and the hardest plumbing

### What the four surfaces allow

**Facebook Pages are the most flexible publishing target.** They accept text-only and link posts through `POST /{page_id}/feed`, photos by URL, video through the Video API, and native scheduling between 10 minutes and 30 days ahead. Deletion is `DELETE /{page_post_id}`, and an app may only update posts it created ([Meta Pages API](https://developers.facebook.com/docs/pages-api/posts)).

**Instagram publishes images, video, Reels, Stories and carousels of up to 20 items, but never text alone.** Images must be JPEG. Media must sit on a publicly reachable server at publish time, because Meta fetches the URL itself. Meta's own page states the daily cap as **100 API posts per 24 hours** in one place and **50** in another. The real value comes from `GET /<IG_ID>/content_publishing_limit` ([IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)). Instagram Login covers comment moderation, mention lookup and DMs without a linked Facebook Page ([Instagram API with Instagram Login](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login)).

**Threads allows 250 posts, 1,000 replies and 100 deletions per profile per 24 hours, with 500-character text** ([Threads overview](https://developers.facebook.com/docs/threads/overview)). The April 2026 update added 10,000-character text attachments, reply approvals, and publish and delete webhooks ([Threads API news](https://developers.facebook.com/blog/post/2026/04/14/whats-new-in-the-threads-api/)). Threads has **no DM API**. Its terms also say the API may display posts "solely to the person who created them" ([Threads overview](https://developers.facebook.com/docs/threads/overview)). That clause makes mirroring other people's Threads replies into a channel several staff can read a grey area, which needs a legal read before launch.

**Messenger and Instagram DMs fit a human-staffed support thread.** The standard window is 24 hours after the user's last action. A separate **Human Agent tag allows manual replies for 7 days**. The Messenger app must declare its bot type as manual or hybrid, because automated bots must respond within 30 seconds and must disclose automation where the law requires it ([Messenger policy](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)).

### Webhooks are the only real-time path

**Every Meta surface delivers events by webhook, configured once per app.** The endpoint must be public HTTPS with a certificate that is not self-signed. It must echo a `hub.challenge` to verify itself, and it must check an HMAC-SHA256 `X-Hub-Signature-256` signature. Meta retries failed deliveries for up to **36 hours** and then drops them, so consumers must deduplicate ([Meta Webhooks](https://developers.facebook.com/docs/graph-api/webhooks/getting-started)). Meta keeps no notification history, so the app must store what it needs ([Instagram webhooks](https://developers.facebook.com/docs/instagram-platform/webhooks)). Comments on Facebook, Instagram and Threads can also be polled as a fallback. DMs cannot be polled in practice.

### Access: own app or vendor app

**A business that connects only its own Page can avoid App Review.** It creates its own Meta app, adds its staff as app roles, and stays on Standard Access. Serving *other* businesses requires Advanced Access, which requires Business Verification (a decision can take up to 14 business days) plus a per-permission App Review ([Meta Business Help](https://www.facebook.com/business/help/2058515294227817)). Practitioners report reviews of 1–3 weeks or about 20 days. They also report frequent rejections, for example a `pages_manage_posts` screencast that shows only reads ([bundle.social](https://bundle.social/blog/meta-app-review-20-days); [woopsocial](https://woopsocial.com/blog/meta-app-review-rejected-2026-fix-guide)).

**Token lifetimes differ by surface.** Page tokens derived from a long-lived user token do not expire, though they can be invalidated ([Meta long-lived tokens](https://developers.facebook.com/docs/facebook-login/guides/access-tokens/get-long-lived)). Threads tokens last 60 days and must be refreshed before they lapse ([Threads tokens](https://developers.facebook.com/docs/threads/get-started/long-lived-tokens)).

**A shared vendor app pulls the vendor into the data path.** The Platform Terms forbid sharing app secrets and tokens, so the vendor's relay must perform the token exchange and refresh calls itself. The same terms require deleting Platform Data when it is no longer needed, on the user's request, or when the account goes away ([Meta Platform Terms](https://developers.facebook.com/terms/dfc_platform_terms/)).

### WhatsApp is now a metered support line

WhatsApp Business has no posts at all, so it is only ever a DM bridge. **Since 1 October 2026, service replies beyond 1,000 per month per number are charged**, and so are utility templates sent inside the 24-hour window. Outside that window only paid, pre-approved templates may be sent, and only to users who opted in ([WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)). Onboarding other businesses through Embedded Signup requires Tech Provider or Solution Partner status ([WA Embedded Signup](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-business-app-users)).

The design keeps messenger-type apps out of scope, and a WhatsApp bridge would need a template composer and a per-reply cost meter. Both point to treating WhatsApp as optional.

## X fits self-hosting on cost but restricts the reply that D5 depends on

**X dropped its general free tier in February 2026 and now bills a prepaid balance per resource.** The rates are $0.005 per post read, $0.015 per post created, **$0.200 per post containing a URL**, $0.010 per "summoned" reply, $0.010 per DM read, $0.015 per DM sent and $0.001 per owned read. Monthly reads are capped at 3 million. Events from the Activity API are billed per delivery, for example $0.005 per `post.create` and $0.010 per `dm.received` ([X pricing](https://docs.x.com/x-api/getting-started/pricing)). The legacy Basic and Pro plans were migrated onto pay-per-use during 2026 ([Outstand](https://www.outstand.so/blog/x-api-pricing)).

A typical business account might make 30 link posts, 300 summoned replies, 200 inbound DMs and 200 outbound DMs a month. That costs roughly $6 + $3 + $2 + $3 = **about $15 a month**. Bring-your-own keys per install is therefore the right model. Each business pays its own bill, and no vendor app runs into the self-serve cap of **1,500 Activity API subscriptions** ([X Activity API](https://docs.x.com/x-api/activity/introduction)).

**Events can arrive with no public endpoint.** The Activity API offers webhooks and also a persistent outbound stream (`GET /2/activity/stream`). It carries mention, reply, quote, delete and DM events, including encrypted XChat events. Note that mentions count only when they are explicit in the post body ([X Activity API](https://docs.x.com/x-api/activity/introduction)). Tokens come from OAuth 2.0 with PKCE, and a refresh token is issued only when `offline.access` is requested ([X OAuth 2.0](https://docs.x.com/fundamentals/authentication/oauth-2-0/user-access-token)).

**The blocking issue is the reply rule.** Since 23 February 2026, "programmatic replies via POST /2/tweets are now restricted… You can only reply if the original author @ mentions you or quotes your post." The rule applies to every self-serve tier, while Enterprise and "Public Utility" apps are exempt ([@XDevelopers](https://x.com/XDevelopers/status/2026084506822730185); [PiunikaWeb](https://piunikaweb.com/2026/02/24/x-api-blocks-automated-spam-replies/)). Quote posts, likes and follows were also removed for self-serve apps ([Outstand](https://www.outstand.so/blog/x-api-pricing)).

**Nobody has confirmed whether the @handle that X adds to a reply counts as "mentioning you".** If it does, replies to the brand's own posts remain answerable, and only deep sub-threads between third parties fail. If it does not, the X connector can answer mentions and DMs but not ordinary comments. This needs a hands-on test with a paid key before any UI promises are made.

Either way, the connector must surface a refused reply in the thread as a visible failure. It should also offer a "reply on x.com" link rather than failing silently.

## LinkedIn, TikTok, Pinterest and Reddit need a vendor app

**LinkedIn's Community Management API is a vetted product.** A Development tier, with default limits of 500 calls per app and 100 per member, can be requested only on a new app that has no other products. Standard tier needs a screencast for each use case and a Technical Sign Off ([LinkedIn CMA](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)). For a pages bridge, the API is good once access is granted. Webhooks report LIKE, COMMENT, SHARE, SHARE_MENTION, COMMENT_EDIT and COMMENT_DELETE in batches of 10, with retries every 5 minutes for 8 hours. A pull API retains notifications for 60 days, but LinkedIn recommends it only for bootstrap and recovery. Subscriptions die when the admin's grant lapses ([LinkedIn org notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)).

LinkedIn also has three hard limits for this design. **It offers no page-DM API.** **Refresh tokens last 365 days and cannot be extended**, so an admin must re-authorise every year, and programmatic refresh is guaranteed only for approved partners ([LinkedIn refresh tokens](https://learn.microsoft.com/en-us/linkedin/shared/authentication/programmatic-refresh-tokens)). **Marketing API versions sunset about yearly**, so the connector needs a version bump every year.

**TikTok keeps every post from an unaudited client private.** Unaudited clients are also limited to 5 posting users per 24 hours ([TikTok Content Posting API](https://developers.tiktok.com/doc/content-posting-api-get-started)). Third parties report that the audit takes 2–6 weeks ([Postiz docs](https://docs.postiz.com/self-host/providers/tiktok)). Before posting, the app must query creator info and let the user choose privacy and interaction settings, so the composer needs per-platform options. No official comment API was confirmed.

**Pinterest shows Trial-access Pins only to their creator** ([Pinterest access tiers](https://developers.pinterest.com/docs/key-concepts/access-tiers/)).

**Reddit closed self-service API keys on 11 November 2025 under its "Responsible Builder Policy"**, and users report automatic denials ([r/redditdev mirror](https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/noc31sg)). Subreddit self-promotion rules add a second barrier on top of API access.

For all four platforms, an app that a self-hoster registers alone stays stuck in sandbox, private or denied mode. **They are realistic only through one vendor-held, audited app.** TikTok and Pinterest would bridge as publish-only, because their read-back side is unconfirmed.

**YouTube is the exception among the big platforms. It is free, and a per-install Google Cloud project works.** The default quota is 10,000 units a day. Listing comment threads costs 1 unit, while each reply, moderation action or delete costs 50. Uploads have a separate bucket of 100 a day ([YouTube quota](https://developers.google.com/youtube/v3/determine_quota_cost)). Push notifications cover uploads only ([YouTube push](https://developers.google.com/youtube/v3/guides/push_notifications)), so comments must be polled.

Polling once a minute uses about 1,440 units a day. That leaves room for about 170 public replies or moderation actions a day. Whether Google requires OAuth verification for the `youtube.force-ssl` scope on a per-install project is still unverified. If it does, the setup gets harder.

## Open protocols and chat networks bridge cleanly from behind NAT

**Bluesky is the best reference connector, because it has all four D5 primitives with no review.** Posts and replies use strong references (root and parent), so a post's reply tree maps directly onto a topic. Writes are limited to 5,000 points an hour and 35,000 a day, where a create costs 3 points ([Bluesky rate limits](https://docs.bsky.app/docs/advanced-guides/rate-limits)).

DMs go through a separate chat service. An app password without the DM flag gets `Bad token scope` errors, and that flag cannot be added to an existing password later ([dev.to](https://dev.to/rulestack/bluesky-app-passwords-have-two-scopes-diagnosing-bad-token-scope-on-the-dm-endpoints-a39)). The OAuth equivalent is `transition:chat.bsky` ([atproto scopes](https://atproto.com/guides/scopes)).

Polling notifications and the chat log is the simple ingest path. Jetstream (MIT/Apache-2.0) gives an outbound, low-latency alternative ([Jetstream](https://github.com/bluesky-social/jetstream)). The official Go library, indigo, warns that its interfaces "have not stabilized" ([indigo](https://github.com/bluesky-social/indigo)), so pin a commit.

**Mastodon needs an OAuth app registered dynamically on each instance, and streams events over one outbound WebSocket.** The streams include `user`, `user:notification` and `direct` ([Mastodon streaming](https://docs.joinmastodon.org/methods/streaming/)).

A DM on Mastodon is just a status addressed only to the mentioned actors. A reply must therefore keep the mention list intact. If it drops it, the reply either leaks to a wider audience or never notifies the person ([Mastodon ActivityPub spec](https://docs.joinmastodon.org/spec/activitypub/)).

Turning the channel into its own ActivityPub actor (`@brand@chat.example.com`) is possible, but it needs WebFinger, signed requests and a public HTTPS domain. Go also lacks a maintained full ActivityPub stack: go-fed is largely dormant, and the GoToSocial fork is archived ([ecosyste.ms](https://awesome.ecosyste.ms/projects/github.com%2Fsuperseriousbusiness%2Factivity)). That makes a native actor a later project, not part of the first bridge.

**Telegram covers both of its D5 uses.** For support DMs to the business's own Telegram account, a bot receives `business_message` updates through a business connection and replies on the account's behalf. For community mirroring, supergroup forum topics (`message_thread_id`) map one-to-one onto chat topics ([Telegram Bot API](https://core.telegram.org/bots/api)).

`getUpdates` long-polling holds updates for 24 hours and is outbound only. Bots in groups need privacy mode switched off to see everything. Sending is limited to about 1 message a second per chat and 20 a minute per group. The cloud Bot API caps uploads at 50 MB, and a self-hosted Local Bot API server lifts that to 2,000 MB ([Telegram Bots FAQ](https://core.telegram.org/bots/faq)). `go-telegram/bot` is MIT-licensed, has no dependencies, and tracks Bot API 10.3 ([go-telegram/bot](https://github.com/go-telegram/bot)).

**Discord is the one platform where per-user display is cheap and sanctioned.** A webhook accepts a `username` and `avatar_url` per message, and `thread_name` creates a forum post. So each internal author can appear under their own name, and each chat topic can become a forum post ([Discord webhooks](https://docs.discord.com/developers/resources/webhook)).

Reading messages needs a bot connected to the gateway with the privileged MESSAGE_CONTENT intent. An app in fewer than 100 servers can switch that intent on without verification ([Discord gateway](https://docs.discord.com/developers/events/gateway)). Each business's own app stays well under that limit, but a centrally hosted shared bot would not.

**IRC has no threads, so it maps to topics differently.** Each IRC channel becomes one topic, and each private query becomes a topic per nick. The IRCv3 tags `echo-message`, `msgid`, `server-time`, `account-tag` and the client-only `reply` tag help with echo suppression, attribution and loose threading ([IRCv3](https://ircv3.net/irc/)). A relay bot that prefixes `<nick>` is the practical default. Per-user puppet connections multiply connections and run into network limits.

**The remaining platforms vary in how well they fit:**

- **Slack.** Socket Mode removes the need for a public Request URL ([Slack Socket Mode](https://api.slack.com/apis/connections/socket)). Backfill is limited, because Slack throttles `conversations.history` for unlisted apps to 1 request a minute ([Slack changelog](https://api.slack.com/changelog/2026-02-real-time-search-api)).
- **Matrix.** A plain bot login that syncs over an outbound connection works behind NAT. An appservice needs the homeserver to push to the bridge. mautrix-go is MPL-2.0 and usable as a library ([mautrix/go](https://github.com/mautrix/go)).
- **Nostr.** It runs over outbound relay WebSockets. DMs should use NIP-17 gift-wrapping rather than the metadata-leaking NIP-04 ([NIP-17](https://nips.4rs.nl/nips/17)).
- **Email.** It needs nothing exotic: IMAP IDLE in, SMTP out, and threading by `Message-ID`, `In-Reply-To` and `References` ([RFC 5322](https://www.rfc-editor.org/rfc/rfc5322)). The sibling comms-mail project already covers most of this.
- **RSS.** It is read-only polling. Publishing a feed needs a public URL.
- **Teams.** It delivers bot traffic only to a public HTTPS endpoint ([Hermes Teams guide](https://hermes-agent.nousresearch.com/docs/user-guide/messaging/teams)). Microsoft's own documentation was not reviewed, so its cost and registration details remain unverified. That puts Teams last.

## Prior art: copy the core of Chatwoot and mautrix, the composer of the social suites

**Commercial social suites combine three products in one:**

- **A composer and scheduler** with approvals and a calendar.
- **A unified inbox** of comments, mentions and DMs, with assignment, labels and saved replies.
- **Analytics.**

Sprout's Smart Inbox merges DMs, mentions and comments across networks. Buffer's community inbox handles comments but not DMs or mentions ([Buffer vs Sprout](https://buffer.com/resources/buffer-vs-sprout-social/)). Agorapulse adds assignment, saved replies and labels ([socialrails](https://socialrails.com/blog/sprout-social-vs-agorapulse)).

**The open-source schedulers stop at publishing.** Postiz (AGPL-3.0, TypeScript, Temporal for job orchestration) supports 14 networks with per-provider edits, but documents no engagement inbox ([Postiz](https://github.com/gitroomhq/postiz-app)). Mixpost Lite is MIT but deliberately limited compared with its paid Pro edition ([Packagist](https://packagist.org/packages/inovector/mixpost)). **No open-source product found does two-way threads**, which is what D5 needs. That is the gap this feature fills.

From the suites, take the "one post, tailored variants" model. A canonical body and media set gets per-network overrides, each validated live against that network's limits, with its own publish status and external link. From Postiz, take the warning about scale. Temporal is heavy machinery, and a single Go daemon should use a database-backed job table instead.

**Chatwoot's model is the identity layer to copy.** An Inbox is one connected channel. A ContactInbox links a Contact to that Inbox through a channel-specific `source_id`. An unknown `source_id` creates a new contact, and cross-channel identity is unified only by an explicit, auditable merge ([Chatwoot wiki](https://www.github.com/chatwoot/chatwoot/wiki/Building-on-Top-of-Chatwoot:-Importing-Existing-Contacts-and-Creating-Conversations); [merge contacts](https://developers.chatwoot.com/api-reference/contacts/merge-contacts.md)). Its "API channel" is effectively a connector SDK, and it deserves an equivalent here: a "custom bridge" type.

One correction for D8: **the Chatwoot repository states it is released under the MIT licence** ([Chatwoot](https://github.com/chatwoot/chatwoot)), not GPL or AGPL. Its `enterprise` folder may carry a separate licence. Ideas-only remains a safe policy, but the reason in D8 should be fixed.

**mautrix bridgev2 (MPL-2.0) is the best connector design in Go.** It has a small required NetworkConnector/NetworkAPI and optional capability interfaces discovered by type assertion (edit, reaction, backfill, read receipts). Its main concepts are Portals with a serialised event loop, Ghosts for remote users, and UserLogins for remote accounts. It uses typed RemoteEvents, transaction-ID echo matching with a pending-message timeout, and backfill queues ([bridgev2](https://pkg.go.dev/maunium.net/go/mautrix/bridgev2)). The library may be linked, but modified MPL files stay MPL. The concrete mautrix bridges are believed to be AGPL and must not be copied.

**matterbridge (Apache-2.0) shows the room-mirroring "gateway" model, but it is not a dependency to take on.** Upstream has been quiet since December 2024, and a community fork (matterbridge-org) carries the bug fixes ([matterbridge](https://github.com/42wim/matterbridge); [Wikimedia T415313](https://phabricator.wikimedia.org/T415313)). It also targets chat-to-chat relaying, not posts and comments. Its protocol clients can be read and reused with notice.

**Help desks show where public-reply accidents come from.** Chatwoot toggles note and reply with Alt+P and paints notes amber ([Chatwoot private notes](https://chatwoot.com/features/private-notes)). Intercom users asked to disable Reply entirely, because the composer auto-switches to public when a new customer message arrives ([Intercom community](https://community.intercom.com/ideas/allow-restricting-reply-and-keeping-only-note-for-specific-teammates-13024)). Zendesk has a marketplace app whose only job is to warn about switches between internal and public replies ([Zendesk marketplace](https://www.zendesk.com/marketplace/apps/support/254967/)). **Accidental public replies are a known, recurring failure.** A chat app is more exposed to it than a help desk, because staff are used to chatting freely in threads.

## The connector architecture: one core, stateless connectors, four ingress transports

### Where bridges live

Everything below runs in the **server daemon** (D1), which already owns bridges and the event queue. Clients see bridged topics as ordinary topics, plus metadata about the external source. A bridged channel is always topics-required (D2), and each external object maps onto a topic:

- **Published post:** a topic named after the post, for example "Post · 3 Nov · Launch day".
- **DM conversation:** a topic named after the contact, for example "DM · @alice".
- **Mention outside the brand's own posts:** a topic of its own.
- **Room-mirror channel** (Discord, IRC, Matrix, Slack, Telegram group): each external thread, forum post or IRC channel becomes a topic.

External commenters are *not* org members (D4) and not guests (D2). They render as contact cards, the Ghost concept from mautrix. Staff replies go out as the brand. The server records which staff member wrote each public reply for audit, even though the platform shows only the brand.

### The interface

The interface follows bridgev2's split between a small required core and optional capabilities. Connectors hold no durable state, and all mappings live in the core.

```go
type Connector interface {
    Info() Capabilities // limits: chars + counting rule, media types/sizes,
                        // supports edit/delete/DM/threads, reply window, cost table
    Open(ctx context.Context, acct BridgeAccount, creds Credentials) (Session, error)
}

type Session interface {
    Ingress() IngressMode // Stream | Poll | Webhook | Relay
    Events(ctx context.Context, cursor Cursor) (<-chan InboundEvent, error)
    Publish(ctx context.Context, v PostVariant, txn TxnID) (ExternalRef, error)
    Reply(ctx context.Context, parent ExternalRef, m OutMessage, txn TxnID) (ExternalRef, error)
    Close() error
}

// Optional, discovered by type assertion:
type Editor interface{ Edit(ctx context.Context, ref ExternalRef, m OutMessage) error }
type Deleter interface{ Delete(ctx context.Context, ref ExternalRef) error }
type Moderator interface{ Hide(ctx context.Context, ref ExternalRef, hidden bool) error } // FB/IG hide, YouTube hold, Threads approvals
type DirectMessenger interface{ SendDM(ctx context.Context, conv ExternalRef, m OutMessage, txn TxnID) (ExternalRef, error) }
type WindowReporter interface{ ReplyWindow(conv ExternalRef) (open bool, until time.Time, tags []string) } // Meta 24h/7-day, WhatsApp
type TemplateSender interface{ Templates(ctx context.Context) ([]Template, error); SendTemplate(...) }  // WhatsApp
type WebhookParser interface{ Verify(r *http.Request) error; Parse(body []byte) ([]InboundEvent, error) }
type Backfiller interface{ Backfill(ctx context.Context, since time.Time) (<-chan InboundEvent, error) }
```

**Keep the webhook parser separate from webhook transport.** The same `Parse` must run whether the payload reached the server through the install's own public URL, a tunnel, or a vendor relay. Choosing between those transports then becomes deployment configuration, not connector code.

**Polling should exist as a fallback even where webhooks do**, with the poll cursor stored per bridge account. Facebook, Instagram, Threads, YouTube and LinkedIn's 60-day pull API all support it. It recovers events lost after Meta's 36-hour retry limit or LinkedIn's 8-hour one.

### ID mapping and idempotency

One table carries most of the correctness:

`external_refs(connector, bridge_account_id, external_id, external_parent_id, kind, internal_message_id, internal_topic_id, part_index, origin, created_at)`

It has a **UNIQUE constraint on `(connector, bridge_account_id, external_id)`**. That one constraint makes webhook retries and overlapping polls no-ops. It also lets edits, deletes and replies find their target, and `part_index` covers a long message split into several platform posts.

Raw inbound payloads go to an `inbound_events` table with a dedupe key. The receiver returns 200 at once and a worker processes the event later. That is the split Chatwoot uses, and it suits Meta's 1,000-update batches. Identity follows Chatwoot: `external_identities(bridge_account, platform_user_id) → contact_id`, merged only by explicit admin action. Platform IDs are often scoped per app or per Page, so automatic matching on display names would merge the wrong people.

### Echo and loop prevention

Three layers keep the bridge from looping:

1. **Register before sending.** Before calling a platform, the server writes a pending row with a transaction ID. When the platform echoes the send back (Meta marks page-sent messages `is_echo`; IRCv3 has `echo-message`; X emits `post.create` for the account's own posts), the echo reconciles to that row rather than creating a second message. This is the bridgev2 pending-message pattern.
2. **Tag origin.** Every message carries an `origin` field (internal, or connector:account). No connector ever receives a message whose origin is itself.
3. **Fan out only from the canonical post.** A publish group fans out only from the internal canonical post, never from one external network to another. A comment on Instagram never reposts to Bluesky, and room mirrors relay only between explicitly paired endpoints.

### Rate-limited, cost-aware outbound queues

Use one queue per (connector, bridge account), backed by a job table in SQLite now and Postgres later (D3). In SQLite, take jobs with a lease column. In Postgres, use `FOR UPDATE SKIP LOCKED`. Each queue limits on four kinds of budget:

- **Rate:** Telegram's 20 messages a minute per group, the Bluesky points budget.
- **Daily quota:** Threads 250 posts and 1,000 replies, the Instagram publishing limit endpoint, YouTube's units.
- **Money:** X credits, WhatsApp service messages after the 1,000 free.
- **Reply window:** Meta's 24-hour and 7-day windows.

The queue honours `Retry-After` and rate-limit reset headers and backs off exponentially with jitter. A job that keeps failing lands in a dead-letter state that is visible in the thread.

Social APIs rarely accept idempotency keys. After an ambiguous timeout, the worker must check the account's recent posts before retrying, or it will double-post.

**Scheduling also lives in the server.** Only Facebook documents native scheduling, so the server holds a post and publishes it at the set time. That is one more reason the server daemon must run continuously.

### Publishing everywhere, formatting and media

A **publish group** is a group of bridged channels (D2 scenario 3). Each post in it is stored as follows:

- **One canonical post:** an internal Markdown AST plus media.
- **Per-channel variants:** text override, media selection, first comment, and platform options (TikTok privacy, YouTube title, Reddit subreddit, Pinterest board).
- **Per-channel status:** draft, awaiting approval, scheduled, publishing, published (with external ID and link), or failed (with error).

Publishing creates the post's topic in every channel of the group, so each network's comments land in that network's own topic.

**The composer preflights each variant before anything is queued.** It runs each network's counting rule, checks media type, size and duration, and warns about cost. Examples:

- Instagram needs media and rejects text-only posts.
- YouTube and TikTok need video.
- Threads allows 500 characters.
- Bluesky counts graphemes, not bytes.
- A link post on X costs $0.20.

**Formatting is rendered per connector from the internal Markdown AST:**

- Mastodon receives a sanitised HTML subset ([Mastodon spec](https://docs.joinmastodon.org/spec/activitypub/)).
- Bluesky receives rich-text facets with byte offsets, and the client builds the link card itself.
- Discord and Slack keep their own Markdown dialects.
- X, Threads, Instagram and LinkedIn get plain text with Unicode.
- Mentions resolve per network through the contact's external identities.

**Media needs a public URL for Instagram, Threads, Facebook photos and TikTok pull uploads**, which a server behind NAT cannot provide. The blob store's planned S3 driver with short-lived presigned URLs solves this without a relay, so connectors should request "a public URL valid for N minutes" from the blob layer.

### Internal note versus public reply

D5 says replying in a bridged thread "answers publicly". The help-desk evidence argues for making public replies **explicit, never accidental**:

1. **Two visibly different send actions.** A "Reply publicly as @Brand on Instagram" mode shows the network icon, the account, a character counter and a distinct composer colour. It sits beside an internal-note mode.
2. **No automatic mode switch.** Inbound activity never switches the mode, which is the Intercom failure.
3. **Per-account permission** to post publicly.
4. **Optional approval** for public replies, reusing the post-approval workflow.
5. **An undo window of 5–10 seconds** held in the server queue, because platform deletion is not always possible.
6. **Collision display:** "Bob is replying publicly".
7. **Lint before sending:** warn on @mentions of internal users and links to internal hosts.

Public messages render with a distinct banner in the topic.

**AI agents (D4)** may draft public replies but should not send them without human approval by default. X's February 2026 rule targets LLM-generated reply spam ([@XDevelopers](https://x.com/XDevelopers/status/2026084506822730185)). Messenger also imposes disclosure and 30-second rules on automated responders ([Messenger policy](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)).

### Credentials, compliance and deletion

- **Tokens:** encrypted at rest with envelope encryption. A health panel per bridge account warns about Threads' 60-day refresh, LinkedIn's yearly re-authorisation, and failed X refreshes. A LinkedIn reconnect must also re-create its event subscriptions.
- **Platform deletes:** these arrive as Threads delete webhooks, LinkedIn `COMMENT_DELETE`, X `post.delete` and Telegram `deleted_business_messages`. Each becomes a tombstone, and per D6 the deletion event carries no content.
- **Retention:** a period configurable per bridge account. Meta requires deletion once data is no longer needed for a legitimate business purpose, and on the user's request ([Meta Platform Terms](https://developers.facebook.com/terms/dfc_platform_terms/)).
- **Meta app callbacks:** any Meta app, self-run or vendor-run, needs a deauthorisation callback and a data-deletion request URL ([Meta Instagram app setup](https://developers.facebook.com/docs/instagram-platform/create-an-instagram-app)).
- **Data subject requests:** these act on the merged Contact across all of its external identities.
- **Encryption:** bridged channels are never end-to-end encrypted (D6).
- **Unverified terms:** the X, YouTube, TikTok and LinkedIn terms on storing content were not reviewed. Assume each requires deletes to be synced and confirm before launch.

### Libraries and licences

| Need | Library | Licence | Status |
|---|---|---|---|
| Bluesky | bluesky-social/indigo | Not stated in notes | Official, unstable API; pin a commit |
| Bluesky stream | bluesky-social/jetstream | MIT / Apache-2.0 | Active |
| Telegram | go-telegram/bot | MIT | Tracks Bot API 10.3 |
| Matrix, bridge patterns | mautrix/go (bridgev2) | MPL-2.0 | Active; library use is fine |
| ActivityPub | go-fed/activity | BSD-3 | Largely unmaintained |
| Room-mirror reference | matterbridge / matterbridge-org | Apache-2.0 | Upstream stalled; fork active |
| Scheduler reference | Mixpost Lite | MIT | Read for ideas |
| Do not copy | Postiz; mautrix-* bridges | AGPL-3.0 | Ideas only |

discordgo, go-mastodon, ergochat/irc-go, slack-go and go-nostr are the usual choices for their platforms, but their licences and current versions were not verified and need checking before adoption.

## Rollout in four tiers, gated by one relay decision

**Tier 1: no review, no vendor service, outbound only.** Ship Bluesky first as the reference social connector, because it exercises posts, reply trees, mentions and DMs. Then add Mastodon (streaming, per-instance OAuth), Telegram (business-connection DMs plus forum-topic mirroring), Discord (webhook display plus gateway intake), IRC (relay bot), email (reusing comms-mail) and RSS intake. This tier delivers five of the eight platforms D5 names. It also proves the hard parts: the connector interface, ID mapping, echo suppression, publish groups, the public-reply composer and tombstones. None of it depends on an approval that could take weeks.

**Tier 2: bring-your-own developer keys, still outbound.** X runs on each business's own prepaid key through the Activity API stream. Run the reply-rule test first, and ship with in-thread refusal handling and cost warnings. YouTube runs on the business's own Google Cloud project, with comments polled within quota. Slack (Socket Mode), Matrix (bot login) and Nostr complete the tier.

**Tier 3: Meta, through each business's own app.** Facebook Pages, Instagram, Threads and Messenger connect through each business's own Meta app on Standard Access. Ingress uses a documented tunnel or reverse proxy for webhooks, with polling as the fallback for comments. Media goes through presigned public URLs. Before Threads ships, get a legal read on its display clause. WhatsApp follows only if users ask for it, with the template composer and cost meter.

**Tier 4: needs a vendor-run shared app and relay.** LinkedIn pages, TikTok and Pinterest (publish only), Reddit (if approval can be obtained), Teams, and a native ActivityPub actor. The same relay would also give Meta a one-click "Connect Facebook" path for non-technical admins.

## Open decisions for the design review

| # | Decision | Options | Evidence-based lean |
|---|---|---|---|
| 1 | **Run a vendor relay and OAuth broker?** | (a) Never: Tier 4 is unavailable and Meta stays for technical admins only. (b) Run it as the product's service: verified business, App Review per permission with screencasts, LinkedIn CMA Standard tier with Technical Sign Off, TikTok audit, Pinterest Standard access, WhatsApp Tech Provider, a privacy policy and deletion callbacks, and becoming Meta's "developer" for every install's data. (c) Publish the relay as open software that an agency or larger org runs as its own shared app. | Build ingress so the relay is just one more transport (Webhook/Stream/Poll/Relay) and ship Tiers 1–3 without it. Decide before Tier 4. If it is built, copy the Zulip push-relay pattern from [team-chat-apps.md](team-chat-apps.md): installs connect outbound and authenticate with an org key, and the relay stores nothing beyond a delivery buffer. Note the conflict with D7's no-relay stance. |
| 2 | **X reply restriction** | Accept summoned-only replies and show refusals with a "reply on x.com" link; buy Enterprise (price not public); or treat X as publish, mentions and DMs only | Test first whether replies to the brand's own posts count as summoned, then accept with visible refusals. Enterprise pricing cannot be justified at the expected volume. |
| 3 | **Default composer mode in bridged topics** | Public by default (D5 literal) or internal by default with an explicit public mode | Internal by default for support channels. Per-channel setting for marketing channels. Never switch automatically. |
| 4 | **Two bridge modes** | Keep D5 as one account per channel, or add room mirroring for Discord, IRC, Slack, Matrix and Telegram groups | Add room mirroring and amend D5. |
| 5 | **AI agents and public replies** | Agents send freely; agents draft and humans approve | Draft and approve by default, given X's anti-LLM rule and Messenger's automation rules. |
| 6 | **Retention of mirrored content** | Keep forever; per-account period; follow platform deletes only | Per-account period plus mandatory delete sync. |
| 7 | **WhatsApp** | Skip; BYO app only; via the relay as Tech Provider | Skip until asked for, because replies are charged and templates are required. |
| 8 | **Threads third-party replies** | Mirror to all channel members; restrict visibility; skip | Get a legal reading of the "display solely to the person who created them" clause. |
| 9 | **D8 wording** | — | Chatwoot is MIT, not GPL or AGPL. Correct the reason; keeping ideas-only is still fine. |

## Conclusion

The research reverses the usual priority. The famous networks are the hardest to bridge from a self-hosted server, and the open ones are the easiest. The cost is not in the APIs but in app review, vetting and public webhook endpoints, each of which assumes a central vendor. A self-hosted product inherits that assumption the moment it wants LinkedIn or one-click Meta. Meanwhile Bluesky, Mastodon, Telegram, Discord and IRC deliver the whole D5 experience with outbound sockets and no permission from anyone. That makes them more than easy wins: they are the right ground on which to harden the parts every connector shares.

The deeper implication is about scope. A vendor relay for social bridges would be the same kind of service the earlier research found other self-hosted products running for mobile push. It is a hosted, liability-bearing component that quickly becomes the line between free and paid. D7 avoided that for push. Bridges reopen the question, so the relay decision is really a decision about whether this project runs a service at all. Designing the ingress as a pluggable transport now keeps both answers open at no cost. The X result adds a caution: platform rules can remove a core feature in a single announcement. The connector capability model and visible in-thread failures are therefore product requirements, not polish.
