# Social media bridge platforms: X, LinkedIn (org pages), YouTube, TikTok, Reddit, Pinterest — feasibility for a two-way chat-channel bridge (state as of 2026-11-03)

Scope note: research was done on 2026-11-03. Primary docs (docs.x.com, learn.microsoft.com/linkedin, developers.google.com/youtube, developers.tiktok.com, developers.pinterest.com) were used where reachable. The X developer forum (devcommunity.x.com) returned HTTP 403 to fetches, so some X details come from X's own @XDevelopers post plus secondary write-ups. Many pricing figures were checked against docs.x.com directly.

## Access: API tiers, prices, partner approval, and shared app vs per-install keys

### Takeaway
X now runs on prepaid pay-per-use, billed per resource. There has been no general free tier since Feb 2026, and the legacy Basic and Pro plans have been moved onto pay-per-use. Posting is cheap ($0.015 per post) but posts containing a link cost $0.20, and self-serve apps can no longer reply freely. LinkedIn org-page access requires the vetted Community Management API (Development tier, then Standard tier after a screencast review), so it is realistic only as one vendor-run shared app, not as a developer app each self-hoster registers. YouTube is free within quota. TikTok, Pinterest and, since Nov 2025, Reddit each gate public or production use behind an audit or approval. That pushes all of them toward a vendor-run shared app.

### Cited Findings
**X (Twitter)**
- Pay-per-use rate card on docs.x.com:
  - Post read $0.005 per resource; Post create $0.015 per request; Post create with URL $0.200 per request; Post create (summoned) $0.010 per request.
  - DM event read $0.010 per resource; DM interaction create (send) $0.015 per request.
  - User read $0.010; Media metadata $0.005; Owned Reads (your own data) $0.001 per resource.
  - Cap of 3 million Post reads per monthly billing cycle; more than that needs Enterprise.
  - Resources are deduplicated within a 24-hour UTC window. Credits are prepaid with auto-recharge.
  - Source: [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
- Webhook/stream events from the X Activity API are billed per delivered event: `post.create` $0.005, `follow.follow` $0.010, `dm.received` $0.010. `post.delete`, `chat.sent` and `dm.sent` are not billed. — [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
- Timeline of changes (secondary source, dated Sept 2026):
  - Feb 6, 2026: pay-per-use launched and the Free tier ended for most developers. Free remains only for apps X classifies as "Public Utility Apps".
  - Feb 23, 2026: reply restriction introduced.
  - Apr 20, 2026: writes rose to $0.015 and URL posts were set at $0.20. Quote posts and likes/follows were removed for self-serve apps. Owned reads dropped to $0.001.
  - Legacy Basic ($200/mo since Oct 2024) was migrated to pay-per-use after June 1, 2026, with a $200 initial credit and a $400 per-cycle spend cap.
  - Legacy Pro ($5,000/mo) was migrated after Sept 1, 2026, with a $5,000 credit and a $10,000 cap.
  - Enterprise is custom-priced and is needed above 3M reads.
  - Source: [Outstand – X API pricing](https://www.outstand.so/blog/x-api-pricing)
- Several other secondary sources also date pay-per-use as the default from February 2026 and agree on the $0.005 read and $0.015 write rates. One outlier (Zernio) lists about $0.010 per post create. — [Blotato](https://www.blotato.com/blog/twitter-api-pricing); [Postproxy](https://postproxy.dev/blog/x-api-pricing-2026/); [Zernio](https://zernio.com/blog/twitter-api-pricing)
- One secondary source says that since Oct 2026 X offers a one-time $20 credit for saving a card, plus a match of the first auto-recharge up to $50, and describes it as still rolling out. This is unconfirmed. — search summary of [opentweet.io](https://opentweet.io/x-api-pricing) / similar aggregators
- X Activity API subscription caps: self-serve 1,500 subscriptions; Enterprise 75,000; Partner 150,000. — [X docs – Activity API](https://docs.x.com/x-api/activity/introduction)

**LinkedIn (company pages)**
- The Community Management API (CMA) is a "Vetted Product with development and standard tiers".
  - Development Tier is initial approval with limited call volume. Its default limits are 500 requests per app and 100 per member; the doc does not state the time window.
  - Standard Tier requires an upgrade and a screencast video demonstrating each use case in the access form.
  - Source: [LinkedIn CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)
- CMA Development tier can be requested only on new developer applications that have no other API products. `r_member_social` (member post management) is closed to new requests. Partners must pass a "Technical Sign Off" against the Integration Requirements. — [LinkedIn CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)
- Approved CMA use cases: page management, including creating and managing company posts, comments and reactions; page, follower, share and video analytics; social metadata (reactions and comments); and employee advocacy, including Organization Social Action Notifications. — [LinkedIn CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)
- Versioned API cadence: Marketing version 202511 is sunset on Nov 16, 2026, and the current default is li-lms-2026-10. Integrations must keep migrating roughly yearly. — [LinkedIn Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)

**YouTube**
- Default quota is 10,000 units per day for most endpoints, plus separate buckets of 100 `search.list` calls and 100 `videos.insert` calls per day, each costing 1 point. Quotas reset at midnight Pacific Time. — [YouTube quota calculator](https://developers.google.com/youtube/v3/determine_quota_cost)
  - Conflict: older copies of the same page and snippets list `videos.insert` at 1,600 units ([developers.google.cn mirror](https://developers.google.cn/youtube/v3/determine_quota_cost?hl=en)). The live English page now shows the separate-bucket model, which suggests Google changed it recently.
- Comment method costs:
  - `commentThreads.list` 1.
  - `commentThreads.insert`, `comments.insert`, `comments.setModerationStatus` and `comments.delete` 50 each.
  - Source: [YouTube quota calculator](https://developers.google.com/youtube/v3/determine_quota_cost)

**TikTok**
- Direct Post requires the `video.publish` scope, which needs app approval and user authorization. "All content posted by unaudited clients will be restricted to private viewing mode" until the client passes an audit for Terms of Service compliance. — [TikTok Content Posting API – Get started](https://developers.tiktok.com/doc/content-posting-api-get-started)
- Unaudited clients:
  - Capped at 5 users posting per 24 hours, and those accounts must be private at posting time.
  - Posting to a public account returns 403 `unaudited_client_can_only_post_to_private_accounts`.
  - Audit is reported to take about 2–6 weeks; TikTok's FAQ says several days to two weeks.
  - Posts made before the audit stay private afterwards.
  - Sources (secondary): [Postiz docs](https://docs.postiz.com/self-host/providers/tiktok); [adaptlypost](https://adaptlypost.com/blog/why-does-my-app-need-approval-post-tiktok); [RapidDev](https://rapidevelopers.com/api-automations/how-to-automate-tiktok-video-posting-using-the-api)

**Reddit**
- Free tier since July 1, 2023: 100 queries per minute per OAuth client ID, and 10 QPM without OAuth. Commercial use was priced at $0.24 per 1,000 calls. — r/redditdev May 2023 announcement (via mirror) [r/redditdev](https://reddit.birdcat.cafe/r/redditdev/comments/13wsiks/_/jmmptma/?context=1); [Octolens](https://octolens.com/blog/reddit-api-pricing)
- Nov 11, 2025, "Responsible Builder Policy": developers, mods and researchers "will need to ask for approval to access our public API moving forward"; self-service key creation is closed, and existing access is not affected. Users report fast or automatic denials through Jan 2026 and later. — [r/redditdev announcement thread (mirror)](https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/noc31sg)

**Pinterest**
- Trial access allows 1,000 requests per day in total. Standard access allows 100 requests per second per user per app, with per-minute category limits. — [Pinterest rate limits](https://developers.pinterest.com/docs/reference/ratelimits/)
- Pins and Boards created with Trial access "are only visible to their creator as Sandbox entities". Pinterest recommends Standard access for offering capabilities to users; eligibility requires prior Trial approval and compliance with the Developer Guidelines. — [Pinterest access tiers](https://developers.pinterest.com/docs/key-concepts/access-tiers/)

### Inferences
- **X:** BYO keys per install are workable and in fact preferable. Each business pays its own prepaid credits, and a shared vendor app would concentrate costs and the 1,500-subscription cap. The cost of a typical business account (tens of posts and a few hundred replies or DMs a month) is likely single- to low-double-digit USD per month. Link posts at $0.20 are the main cost trap; consider putting links in a self-reply or warning users.
- **LinkedIn:** It is impractical for each self-hosting business to get CMA Standard tier on its own: vetting, screencast and technical sign-off. The realistic model is a vendor-run shared LinkedIn app, with an OAuth relay or broker that self-hosted installs call, or with tokens held by the vendor. This is the major architectural decision for LinkedIn.
- **TikTok and Pinterest:** Same conclusion. Per-install apps stay stuck in private or sandbox mode until audited, so only a vendor shared app with a passed audit or Standard access gives public posting.
- **YouTube:** Per-install Google Cloud projects with the default quota are feasible. OAuth consent screen verification may still be needed for sensitive scopes (see Gaps).
- **Reddit:** As of late 2025 new apps need approval, so neither model is guaranteed. A shared vendor app with an approved commercial agreement is the most plausible route.

### Gaps
- I could not fetch X's official statements on the reply restriction and Basic/Pro migration dates (devcommunity returned 403); the dates come from secondary blogs.
- The current X Enterprise price is not public.
- The DM endpoint per-user rate limits, and whether DMs can be sent to users who do not allow DMs from everyone, were not on the fetched page.
- Time window for the LinkedIn Development-tier limits (likely per day) is not stated on the page fetched.
- YouTube API Services audit and quota-extension process and timelines were not researched in detail. The same goes for whether Google OAuth app verification is required for the `youtube.force-ssl` scope.
- Reddit's current (2026) commercial pricing is not publicly documented. I found no official 2026 figures.
- The Pinterest Standard-access review process (demo video?) is only documented by third parties.

## Publish: text, images, video, links, threads/polls; limits; scheduling

### Takeaway
X publishes text, media and polls via `POST /2/tweets`, but URL-containing posts are priced 13x higher. LinkedIn org posts (text, image, video, article, carousel) go through the versioned Posts API under CMA. YouTube publishing means video upload only, capped at 100 uploads a day by default. TikTok supports video and photo Direct Post or Upload-to-inbox, private-only until audited. Pinterest creates Pins, sandbox-only on Trial. None of these sources documented native API scheduling for organic posts, so scheduling should live in the chat server.

### Cited Findings
- **X:** Post create costs $0.015; with a URL $0.20; the "summoned" reply is $0.010. Media metadata costs $0.005 per request. — [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
- **X:** Since Apr 20, 2026, quote posts and likes/follows were removed for self-serve apps. — [Outstand](https://www.outstand.so/blog/x-api-pricing)
- **X:** You may only @mention and quote users if they are already involved in the ongoing context (anti-spam rule, Feb 2026). — summary of [X devcommunity post](https://devcommunity.x.com/t/x-api-v2-update-addressing-llm-generated-spam/257909) and [@XDevelopers](https://x.com/XDevelopers/status/2026084506822730185)
- **LinkedIn:** CMA covers "create and manage company posts, comments, and reactions". Notification payloads classify shares by mediaCategory: NONE / ARTICLE / IMAGE / RICH / VIDEO / CAROUSEL. — [CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview); [Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)
- **YouTube:** `videos.insert` is limited by a separate default bucket of 100 calls per day. — [YouTube quota](https://developers.google.com/youtube/v3/determine_quota_cost)
- **TikTok:**
  - Video uses `/v2/post/publish/video/init/` (FILE_UPLOAD or PULL_FROM_URL from a verified domain).
  - Photos use `/v2/post/publish/content/init/` (URL from a verified domain only).
  - An Upload-to-inbox flow (`/v2/post/publish/inbox/video/init/`) also exists.
  - `/v2/post/publish/creator_info/query/` must be called before posting. It returns privacy_level_options, comment/duet/stitch disabled flags, and `max_video_post_duration_sec` (300 in the example).
  - Source: [TikTok Content Posting API – Get started](https://developers.tiktok.com/doc/content-posting-api-get-started)
- **Pinterest:** Trial-created Pins and Boards are sandbox-only. — [Pinterest access tiers](https://developers.pinterest.com/docs/key-concepts/access-tiers/)

### Inferences
- "Post once, publish everywhere" must adapt content per platform:
  - X text limit (not verified here; 280 for non-Premium accounts).
  - LinkedIn: full post.
  - YouTube and TikTok: video required.
  - Pinterest: image plus link.
  - Reddit: needs a target subreddit and must follow its rules.
- Polls and threads on X are achievable via self-replies, because replying in one's own conversation is "involved context". Each extra post still costs $0.015.
- TikTok requires a UI step: TikTok's guidelines (as relayed by the creator_info flow) expect the user to choose privacy level and interaction settings at post time. The chat composer would need per-platform options.

### Gaps
- I did not verify these from primary docs:
  - X character limits (280 standard, 25,000 for Premium), media counts (4 images / 1 video), video length limits, poll endpoint details.
  - LinkedIn post text limit (commonly 3,000 chars), image and video size limits, document posts.
  - Pinterest Pin creation fields.
- Native scheduling: LinkedIn and X self-serve APIs are not documented here as offering organic scheduling, and I did not confirm this.

## Read back: replies/comments, replying, moderation, mentions, DMs

### Takeaway
- **X:** Receives mentions, replies, quotes and DMs as events. Replying to a commenter on the account's own post is allowed only if that person @mentioned the account (normal replies to your post usually do). Auto-replies to arbitrary conversations are blocked for self-serve tiers. DMs can be read and sent via API at $0.010 / $0.015.
- **LinkedIn:** Supports reading comments, replying as the organization, and mentions (SHARE_MENTION). It offers no organisation-page messaging/DM API in CMA.
- **YouTube:** Supports full comment-thread read, reply and moderation via the API.
- **TikTok, Reddit, Pinterest:** Comment support is weaker or not officially documented in what I found.

### Cited Findings
- **X:**
  - Feb 23, 2026: "programmatic replies via POST /2/tweets are now restricted for X API. You can only reply if the original author @ mentions you or quotes your post. Non-replies will remain unchanged." Applies to Free, Basic, Pro and Pay-Per-Use. Enterprise and Public Utility apps are not affected. — [@XDevelopers](https://x.com/XDevelopers/status/2026084506822730185); [X devcommunity](https://devcommunity.x.com/t/x-api-v2-update-addressing-llm-generated-spam/257909); [PiunikaWeb](https://piunikaweb.com/2026/02/24/x-api-blocks-automated-spam-replies/)
  - The pricing card has a separate "Post create (summoned)" line at $0.010, meaning a reply where the account was summoned. — [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
  - DM endpoints:
    - `POST /2/dm_conversations` creates a conversation.
    - `POST /2/dm_conversations/with/:participant_id/messages` sends in a one-to-one conversation.
    - `POST /2/dm_conversations/:dm_conversation_id/messages` sends to an existing conversation.
    - `DELETE /2/dm_events/:id` deletes a DM for yourself.
    - Text plus optional media by media_id; needs OAuth 2.0 PKCE user tokens.
    - Source: [X docs – Manage DMs](https://docs.x.com/x-api/direct-messages/manage/introduction)
  - DM pricing: read $0.010 per event, send $0.015. — [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
  - Activity API covers both encrypted XChat events (`chat.received`, `chat.sent`, `chat.conversation_join`) and legacy DM events (`dm.received`, `dm.sent`, `dm.read`, `dm.indicate_typing`). — [X docs – Activity API](https://docs.x.com/x-api/activity/introduction)
- **LinkedIn:**
  - Notification actions: LIKE, COMMENT, SHARE, SHARE_MENTION, ADMIN_COMMENT, COMMENT_EDIT, COMMENT_DELETE.
  - The comment payload includes the comment URN, owner (person or organization) and object (the share). Details are fetched via the Social Actions / Comments APIs.
  - LIKE, COMMENT and SHARE webhooks fire only for posts with visibility PUBLIC.
  - Source: [Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)
  - CMA lists posts, comments, reactions, Social Metadata and People Typeahead (for @mentions), and does not list any messaging capability. — [CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)
- **YouTube:**
  - Reading `commentThreads.list` costs 1 unit.
  - Replies (`comments.insert`) and new top-level comments (`commentThreads.insert`) cost 50.
  - Moderation (`comments.setModerationStatus`, i.e. hold/publish/reject) and `comments.delete` cost 50 each.
  - Source: [YouTube quota](https://developers.google.com/youtube/v3/determine_quota_cost)
- **TikTok:** No official comment read/reply endpoint was found in the Content Posting docs. Third-party unified APIs (e.g. UnifyPort) advertise replying to top-level comments on the connected account's own posts, which implies an underlying TikTok Business API capability, but I did not verify it on TikTok's site. — [UnifyPort on dev.to](https://dev.to/unifyport/how-to-reply-to-tiktok-comments-via-api-without-creating-duplicate-replies-17j2); [bundle.social](https://bundle.social/tiktok-auto-reply-api)

### Inferences
- **X thread mapping works for most cases.** A user's reply to the business's post is addressed to the business: X normally includes the @handle in reply context. So replying back is usually "summoned" and allowed. Explicit mentions in the post body are what the Activity API counts, though, and edge cases (deep sub-replies between third parties) will fail with a 403-type error. The bridge should surface such failures in-thread.
- **LinkedIn support threads:** Mentions map to SHARE_MENTION. Private DMs to a LinkedIn Page cannot be bridged with CMA, so the "DMs as threads" feature is unavailable for LinkedIn.
- **YouTube:** Its comment model maps cleanly to threads (commentThread equals the chat thread under the video post). There are no DMs on YouTube.
- **Reddit:** Comments and modmail are part of the classic Reddit API (OAuth scopes like `submit`, `modmail`, `privatemessages`). This is not verified in this session, and new access requires approval.

### Gaps
- I could not confirm whether X auto-prefixed reply mentions (as opposed to body mentions) satisfy the "summoned" rule, because devcommunity was not fetchable. This needs a hands-on test.
- X hide-replies (`PUT /2/tweets/:id/hidden`) availability on pay-per-use was not verified.
- LinkedIn comment delete or moderation on org posts, and comment-on-comment nesting depth, were not verified in this session.
- TikTok official comment APIs (Business API "Comments" for business accounts) and their access requirements were not found.
- Reddit modmail API, inbox and mention notifications, and Pinterest comment APIs were not verified. Pinterest likely has no public comment-reply API (unconfirmed).

## Real-time: webhooks, streams, polling budgets

### Takeaway
- **X:** The X Activity API offers webhooks and a persistent stream to self-serve pay-per-use apps, with per-event billing and up to 1,500 subscriptions.
- **LinkedIn:** Has true webhooks for org social actions, plus a 60-day pull API for backfill.
- **YouTube:** Push (PubSubHubbub) covers uploads and title/description changes only, so comments need polling (1 unit per `commentThreads.list` call, cheap within 10k a day).
- **TikTok, Reddit, Pinterest:** I found no documented webhooks for comments, so they need polling.

### Cited Findings
- **X Activity API:**
  - Delivery is via a persistent HTTP stream (`GET /2/activity/stream`) or webhooks.
  - Post events: `post.create`, `post.delete`, `post.mention.create`, `post.reply.create`, `post.quote.create`, `post.repost.create`. Plus DM/chat, likes, follows and OAuth revocation events.
  - Mentions count only when explicit in the post body.
  - Private events (DMs, mentions, replies) require user-context OAuth 2.0.
  - Filters include `post_id` for replies, with up to 8 qualifiers.
  - Optional `expires_at` on subscriptions.
  - Self-serve cap is 1,500 subscriptions.
  - Source: [X docs – Activity API](https://docs.x.com/x-api/activity/introduction)
- **X:** Webhook events are billed per delivery (`post.create` $0.005, `dm.received` $0.010). — [X docs – Pricing](https://docs.x.com/x-api/getting-started/pricing)
- **LinkedIn:**
  - Webhook URL must be registered and validated. Each admin member subscribes via `PUT /rest/eventSubscriptions/(developerApplication:…,user:…,entity:urn:li:organization:…,eventType:ORGANIZATION_SOCIAL_ACTION_NOTIFICATIONS)` with `rw_organization_admin`.
  - Subscriptions die when the member's grant expires or is revoked, or when they stop being an admin.
  - Payloads arrive in batches of 10. Retries happen every 5 minutes for 8 hours.
  - Notifications can be pulled via `organizationalEntityNotifications?q=criteria` and are retained for 60 days. LinkedIn recommends pull for bootstrap and error recovery only.
  - Source: [Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)
- **YouTube:** Push notifications fire on video upload and title/description updates. The guide does not mention comments. — [YouTube push notifications](https://developers.google.com/youtube/v3/guides/push_notifications)
- **YouTube:** `commentThreads.list` costs 1 unit out of 10,000 a day. — [YouTube quota](https://developers.google.com/youtube/v3/determine_quota_cost)
- **Reddit:** The free tier allows 100 QPM per OAuth client ID, averaged over a 10-minute window. — [Octolens](https://octolens.com/blog/reddit-api-pricing); [r/redditdev 2023](https://reddit.birdcat.cafe/r/redditdev/comments/13wsiks/_/jmmptma/?context=1)

### Inferences
- **X and LinkedIn webhooks need a public endpoint.** Every self-hosted install would need a publicly reachable HTTPS endpoint. For installs behind NAT, X's stream mode (an outbound connection) is the friendlier option.
- **LinkedIn shared-app relay.** With one vendor-run app, LinkedIn webhooks arrive at the vendor, who must relay them to each install. Alternatively, installs poll the pull API, but LinkedIn discourages that as the primary mechanism.
- **YouTube polling budget.** Polling `commentThreads.list?allThreadsRelatedToChannelId` once a minute is about 1,440 units a day, leaving roughly 8,500 units for about 170 replies or moderation actions a day at 50 units each.

### Gaps
- Whether X still offers the legacy Account Activity API (AAA) and filtered stream to pay-per-use accounts was not stated on the pages fetched. XAA appears to be the current self-serve mechanism.
- The YouTube PubSubHubbub lease duration was not stated on the fetched page.
- I found no evidence of webhooks for TikTok comments, Reddit or Pinterest; absence was not definitively confirmed.

## Tokens and OAuth flows

### Takeaway
- **X:** Uses OAuth 2.0 Authorization Code with PKCE; a refresh token is issued only when `offline.access` is requested.
- **LinkedIn:** Access tokens last 60 days. Programmatic refresh tokens last 365 days and cannot be extended, so admins must re-authorize at least yearly. Refresh tokens are guaranteed only for approved MDP partners.
- **TikTok, YouTube:** Standard OAuth 2.0 (details not verified here).

### Cited Findings
- **X:**
  - User tokens are created via OAuth 2.0 PKCE. The refresh token is issued "only if `offline.access` scope is requested".
  - Refresh by POSTing `grant_type=refresh_token` to `https://api.x.com/2/oauth2/token`. Confidential clients use Basic auth.
  - Source: [X docs – OAuth 2.0 user access token](https://docs.x.com/fundamentals/authentication/oauth-2-0/user-access-token)
- **LinkedIn:**
  - Access tokens are valid for 60 days and refresh tokens for 1 year.
  - Refreshing does not reset the refresh token's TTL. For example, refreshing on day 59 leaves the refresh token 306 days.
  - When the refresh token expires the member must re-authorize.
  - Programmatic refresh tokens are available to approved MDP partners.
  - Source: [LinkedIn programmatic refresh tokens](https://learn.microsoft.com/en-us/linkedin/shared/authentication/programmatic-refresh-tokens)
- **LinkedIn:** Webhook subscriptions are valid only as long as the member's grant is valid. — [Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)

### Inferences
- The bridge needs a token-health UI: "LinkedIn re-auth due in N days" and "X token refresh failed". On LinkedIn re-auth it must also re-create event subscriptions.
- Under a vendor-run shared app, the client secret cannot live in self-hosted installs. The vendor needs an OAuth broker that performs the code exchange and refreshes, and hands installs only access tokens (or proxies calls).

### Gaps
- Not confirmed from primary docs:
  - X access-token lifetime: commonly 2 hours (from training knowledge, not this session).
  - Whether X refresh tokens rotate.
  - TikTok access and refresh token lifetimes (commonly 24h / 365d).
  - Google refresh-token behaviour for unverified "testing" apps (7-day expiry).
  - Reddit token lifetime (1 hour, permanent refresh tokens).

## Policy constraints: automation rules, storing/displaying content, rate limits

### Takeaway
X's 2026 anti-spam rules forbid unsolicited automated replies, mentions and quotes from self-serve apps. A human-in-the-loop bridge that answers people who engaged the account fits within them. LinkedIn restricts use to approved CMA use cases and ties data access to live admin rights. TikTok, Pinterest and Reddit require audits or approval before public or production use. A chat server that mirrors comments off-platform must handle deletions and edits: LinkedIn sends COMMENT_DELETE and COMMENT_EDIT events, and X has `post.delete`.

### Cited Findings
- **X:** The Feb 2026 change was explicitly to combat LLM-generated reply spam. Programmatic @mentions and quotes of users are allowed only if those users are already involved in the context. — [@XDevelopers](https://x.com/XDevelopers/status/2026084506822730185); [X devcommunity](https://devcommunity.x.com/t/x-api-v2-update-addressing-llm-generated-spam/257909)
- **X:** Activity events for protected accounts are not delivered. — [X docs – Activity API](https://docs.x.com/x-api/activity/introduction)
- **LinkedIn:**
  - Before each notification, LinkedIn checks that the subscriber is still an admin with a valid grant, and skips the notification otherwise.
  - A 403 response means the member is no longer an admin.
  - LinkedIn requires dedupe via notificationId.
  - Source: [Org Social Action Notifications](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/organizations/organization-social-action-notifications)
- **LinkedIn:** Standard tier requires a screencast showing each use case, and partners undergo Technical Sign Off against the integration requirements. — [CMA overview](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/community-management-overview)
- **TikTok:** The audit checks Terms of Service compliance; unaudited content is private-only. — [TikTok Content Posting API](https://developers.tiktok.com/doc/content-posting-api-get-started)
- **Reddit:** The Responsible Builder Policy (Nov 2025) requires approval for API access. Reports describe automated rejections citing "non-compliance with the policy and/or missing details". — [r/redditdev mirror](https://r.datuan.dev/r/redditdev/comments/1oug31u/introducing_the_responsible_builder_policy_new/nrxva1s/?context=3)
- **Pinterest:** Rate limits are subject to change without notice. — [Pinterest rate limits](https://developers.pinterest.com/docs/reference/ratelimits/)

### Inferences
- **Feasibility ranking for a self-hosted two-way bridge (late 2026):**
  1. **YouTube:** High. Free, a per-install Google project works, full comment read, reply and moderate via polling. No DMs.
  2. **X:** High for publish, mentions and DMs; medium for replies (summoned rule). Pay-per-use with BYO keys per install fits self-hosting well. Watch costs for link posts.
  3. **LinkedIn:** Medium. Comments, mentions and webhooks are strong, but there are no Page DMs. The vetted CMA forces a vendor-run shared app plus a relay or broker, and the yearly re-auth adds friction.
  4. **Pinterest:** Low–medium. Publishing works only after Standard access (shared app); comment bridging is unverified.
  5. **TikTok:** Low–medium. Publishing works after audit (shared app); official comment and DM APIs were not confirmed.
  6. **Reddit:** Low. New API access requires approval since Nov 2025. Commercial terms are negotiated, and subreddit rules on self-promotion add risk.
- "Post once, publish everywhere" should include per-platform preflight: link-cost warning on X, video required on YouTube and TikTok, subreddit choice on Reddit.

### Gaps
- I did not review the full text of these platforms' developer terms on storing and displaying content off-platform: X Developer Agreement content-redistribution and deletion-compliance clauses, LinkedIn API Terms data-retention limits, YouTube API Services Developer Policies (e.g. the 30-day refresh/deletion rule for stored data), and the TikTok, Reddit and Pinterest terms. Each is likely to impose delete-sync obligations; this needs a dedicated follow-up.
