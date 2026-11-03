# Meta Platforms (Facebook Pages, Instagram, Threads, Messenger, WhatsApp) as two-way chat-channel bridges

Research date: 2026-11-03. The current Graph API version is **v26.0**, released 2026-07-29, with end of life not yet set. v25.0 (2026-02-18) is supported until 2028-07-29 and v24.0 (2025-10-08) until 2028-02-18 — [Graph API changelog](https://developers.facebook.com/docs/graph-api/changelog?locale=es_ES). Pin a version in the server config and plan to bump it about once a year, because each version has roughly a 2-year life.

## Publish: text, images, video, carousels, links, scheduling, daily limits

### Takeaway
All three posting surfaces (FB Pages, Instagram, Threads) support API publishing of images, video and carousels.
- **FB Pages** is the most flexible: text-only posts, links and native scheduling (10 min to 30 days ahead).
- **Instagram** has no text-only posts and needs publicly reachable media URLs. It has a 50 or 100 posts/24h cap; Meta's own docs contradict each other on the number.
- **Threads** allows 250 posts and 1,000 replies per 24h, with 500-character text.

"Post once, publish everywhere" therefore needs per-platform transforms. Text-only posts can't go to IG, and media must be served from a public URL for IG.

### Cited Findings
**Facebook Pages**
- Text/link post: `POST /{page_id}/feed` with `message` and optional `link`.
- Photo: `POST /{page_id}/photos` with `url`. Video uses the separate Video API.
- Scheduling: `published=false` plus `scheduled_publish_time`, which must be between 10 minutes and 30 days ahead.
- Permissions: `pages_manage_posts`, `pages_read_engagement`, `pages_manage_engagement`, `pages_read_user_engagement`, plus `publish_video` for video.
- The user must be able to perform the CREATE_CONTENT, MANAGE and MODERATE tasks on the Page, and calls use a Page access token.
- An app can only update posts it created. Delete is `DELETE /{page_post_id}`.
- No posting rate limit is listed on the page.
- Source: [Pages API – Posts](https://developers.facebook.com/docs/pages-api/posts)

**Instagram (Instagram API with Instagram Login)**
- Supported: single image (JPEG only), single video, Reels (`media_type=REELS`), trial reels, Stories (`media_type=STORIES`), and carousels of up to 20 mixed images/videos. A carousel counts as one post. — [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- Media must be on a publicly accessible server at publish time, because Meta fetches the URL with cURL. Resumable upload (`rupload.facebook.com`) supports local files but only for apps using Facebook Login for Business. — [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- The rate limit is contradictory inside Meta's own doc: the overview says 100 API-published posts per 24h moving window, and the carousel section says 50. Check `GET /<IG_ID>/content_publishing_limit` to know the real value. — [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing); a search summary of the same doc reported 50 — [IG Content Publishing (secure mirror)](https://developers.secure.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- Not supported: shopping tags and filters. Alt text works for images only. Pages that require Page Publishing Authorization can't publish until it is completed. — [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- Permissions by setup:
  - Instagram Login: `instagram_business_basic` and `instagram_business_content_publish`.
  - Facebook Login: `instagram_basic`, `instagram_content_publish` and `pages_read_engagement`.
  - All setups need Standard or Advanced Access.
  - Source: [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- Instagram Login has no access to ads or tagging. — [Instagram API with Instagram Login](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login)

**Threads**
- Limits per profile per 24h moving window: 250 API-published posts (a carousel counts as one), 1,000 replies, 100 deletions, 500 location searches.
- Check usage with `GET /{threads-user-id}/threads_publishing_limit`.
- Source: [Threads overview](https://developers.facebook.com/docs/threads/overview)
- Media specs:
  - Text: 500 characters.
  - Images: JPEG/PNG, up to 8 MB, 320–1440 px wide.
  - Video: MOV/MP4, up to 300 s and 1 GB.
  - Carousels: 2–20 items.
  - Source: [Threads overview](https://developers.facebook.com/docs/threads/overview)
- The April 2026 update added:
  - Text attachments of up to 10,000 characters with formatting.
  - "Ghost posts" that disappear after 24h.
  - Spoilers, GIFs via GIPHY, and cross-sharing to IG Stories.
  - Reply approvals.
  - Source: [What's new in the Threads API (2026-04-14)](https://developers.facebook.com/blog/post/2026/04/14/whats-new-in-the-threads-api/)
- Permissions named: `threads_basic`, `threads_content_publish`, `threads_manage_replies`, `threads_delete`, `threads_location_tagging`. — [Threads overview](https://developers.facebook.com/docs/threads/overview)

### Inferences
- The fan-out publisher needs a capability matrix:
  - FB: text, link, photo, video, schedule.
  - IG: requires media, JPEG only, public URL, no native scheduling found in the docs.
  - Threads: 500-character text, or a long-text attachment.
- Self-hosted servers behind NAT can't serve media to Meta for IG and Threads publishing. They need a public media URL: a relay, object storage with presigned URLs, or a tunnel.
- Scheduling for IG and Threads probably has to be done by the chat server itself (hold the post, then publish at the time), since only FB documents native `scheduled_publish_time`.

### Gaps
- No official FB Page posting cap per day was found; only general Graph API rate limiting applies, and it wasn't verified here.
- I couldn't confirm how link handling works on Threads (link attachments and link previews) or on IG (captions with links aren't clickable). It wasn't covered in the pages I fetched.
- I didn't verify whether IG via the API supports native scheduling. The doc only says scheduling apps must enforce the limit.
- Multi-photo FB posts (attaching several unpublished photos via `attached_media`) weren't covered in the fetched page.

## Read back: comments, replies, moderation, mentions, DMs, 24-hour window, tags, templates

### Takeaway
Comment threads map well onto chat threads on all three posting surfaces.
- **FB Pages:** comments and replies via the Graph comments edges.
- **IG:** comment management plus replies, and @mention detection.
- **Threads:** reply read/manage, mentions, and the new reply approvals.

DMs exist for Messenger, IG and WhatsApp, but **Threads has no DM API in the docs I reviewed**. All DM channels are bound by a 24h customer-service window.
- Messenger and IG have a 7-day HUMAN_AGENT tag, which fits a human-staffed support chat.
- WhatsApp outside 24h requires paid, pre-approved templates.

### Cited Findings
- **IG with Instagram Login** capabilities:
  - Comment moderation (manage and reply to comments on the account's media).
  - Mentions (find media where the account was @mentioned).
  - Messaging (send and receive DMs).
  - Media insights.
  - No linked Facebook Page is required.
  - Source: [Instagram API with Instagram Login](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login)
- IG scope names changed: `instagram_business_manage_comments` and `instagram_business_manage_messages` replace the old `business_*` scopes. The old scope values were deprecated on 2025-01-27, and apps that didn't update can't call the endpoints. — [Instagram API with Instagram Login](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login)
- **Threads** replies and mentions:
  - Reply webhooks need `threads_read_replies`; without it, reply fields are stripped from payloads.
  - The `mentions` webhook delivers public media that tags the user.
  - No notifications arrive when the reply or mention is on media created by a private account.
  - Source: [Webhooks for Threads](https://developers.secure.facebook.com/docs/threads/webhooks)
- Threads reply approvals (2026): create posts with approvals enabled, then approve or ignore pending replies. Reply and mention payloads now include `is_verified` and `profile_picture_url`. — [What's new in the Threads API](https://developers.facebook.com/blog/post/2026/04/14/whats-new-in-the-threads-api/)
- The Threads permission list includes `threads_read_replies`, `threads_manage_replies` and `threads_manage_insights`. — [Threads access tokens & permissions](https://developers.facebook.com/docs/threads/get-started/get-access-tokens-and-permissions)
- **Messenger and IG messaging window:**
  - The standard window is usually 24h after a user action (message, CTA click, m.me/ig.me ref links, reactions).
  - It extends to 7 days after a Click-to-Messenger or Click-to-Direct ad.
  - The **Human Agent tag** allows manual human replies within a separate 7-day period.
  - Tag misuse can restrict sending.
  - Source: [Messenger Platform policy overview](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)
- **Messenger-only features:**
  - One-time notification (beta): a single follow-up after opt-in; the token expires within 1 year. Not available on IG.
  - Sponsored Messages can be sent outside the window. Not on IG.
  - Source: [Messenger Platform policy overview](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)
- **Messenger bot rules:**
  - Bot type (automated, manual or hybrid) is declared in the App Dashboard.
  - Automated bots must respond within 30 s.
  - Where law requires, automated chats must disclose that they are automated.
  - Non-compliant Pages get 7 days to fix before sending is limited.
  - Source: [Messenger Platform policy overview](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)
- **WhatsApp:**
  - A 24h customer service window (CSW) opens or resets on each user message or call.
  - Inside it, free-form (non-template) messages are allowed. Outside it, only templates (marketing, utility, authentication) can be sent, and only to opted-in users.
  - User-to-business messages are free.
  - Source: [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)

### Inferences
- **Chat-thread mapping:**
  - FB/IG/Threads post → thread, and comment → message.
  - Replying in the thread → `POST /{comment-id}/replies` (IG) or `POST /{object-id}/comments` (FB), or a Threads reply (counts against the 1,000/24h limit).
- **DM threads:** human agents answering in team chat fit the Messenger and IG "Human Agent" 7-day tag. Messenger requires declaring the app as "manual/hybrid" to avoid the 30 s automated-response rule.
- **WhatsApp:** after 24h the chat UI must switch to a "send template" composer. The server must sync the template list and approval states.
- **Threads:** the bridge can't offer a DM/support thread type; only mentions and replies.

### Gaps
- The exact FB Page comment endpoints and moderation fields (`is_hidden`, private replies to commenters) weren't fetched. They are known from training data but not verified here.
- The same goes for IG comment hide/delete endpoints and IG "private replies" (DM a commenter within 7 days).
- I didn't confirm whether the Human Agent tag is available on IG; the policy page is ambiguous. I also didn't confirm the current status of the ACCOUNT_UPDATE, CONFIRMED_EVENT_UPDATE and POST_PURCHASE_UPDATE tags, which were reportedly deprecated for Messenger in 2024 (training data, not verified).
- Threads `threads_manage_mentions`, and hiding or deleting other people's replies: the permission name wasn't confirmed in the pages I fetched.
- IG Basic Display API shutdown (2024-12-04): not re-verified in this session (training knowledge).

## Real-time: webhooks vs polling, and implications for a self-hosted server behind NAT

### Takeaway
All five platforms deliver events through Meta Webhooks. Every webhook URL is configured **per app** (one callback URL per app per product) and must be a public HTTPS endpoint with a valid, non-self-signed certificate.
- **If each install has its own app:** each install needs public HTTPS, either via a tunnel or a relay.
- **With a shared vendor app:** there is only one callback URL. The vendor must run a webhook relay or fan-out service that routes events to each customer's self-hosted server, for example through an outbound websocket or long-poll from the install.
- **Polling** works for comments and replies on IG, FB and Threads. It isn't practical for DMs (Messenger, IG, WhatsApp), which are webhook-only in practice.

### Cited Findings
- **Endpoint requirements:**
  - HTTPS GET for verification and POST for events.
  - A valid TLS certificate is required; "Self-signed certificates are not supported."
  - Verification sends `hub.mode=subscribe`, `hub.challenge` and `hub.verify_token`; the endpoint echoes the challenge.
  - Payloads are signed with HMAC-SHA256 using the App Secret in `X-Hub-Signature-256`.
  - Source: [Webhooks getting started](https://developers.facebook.com/docs/graph-api/webhooks/getting-started)
- **Delivery behavior:**
  - Failed deliveries are retried at decreasing frequency for up to **36 hours**, then dropped. Deduplicate events.
  - Batches hold up to 1,000 updates.
  - Source: [Webhooks getting started](https://developers.facebook.com/docs/graph-api/webhooks/getting-started)
- **WhatsApp mTLS:** webhooks use mTLS with a Meta client cert; trust `meta-outbound-api-ca-2025-12.pem`, which replaced the DigiCert CA that expired on 2026-04-15. CN = `client.webhooks.fbclientcerts.com`. — [Webhooks getting started](https://developers.facebook.com/docs/graph-api/webhooks/getting-started)
- **Instagram setups:**
  - The webhook setup differs by API flavor: Instagram Login uses `graph.instagram.com` with an IG user token; Facebook Login uses `graph.facebook.com` and needs a linked Page.
  - Hosts, tokens, IDs and fields are "not interchangeable."
  - There is no historical notification store, so the app must keep its own event data.
  - Source: [Instagram Platform webhooks](https://developers.facebook.com/docs/instagram-platform/webhooks)
- **Threads webhooks:**
  - Need the webhooks sub-use case in the App Dashboard.
  - Fields include replies, mentions and, since April 2026, publish and delete events.
  - Source: [Webhooks for Threads](https://developers.secure.facebook.com/docs/threads/webhooks); [What's new in Threads API](https://developers.facebook.com/blog/post/2026/04/14/whats-new-in-the-threads-api/)

### Inferences
- **Recommended architecture:** a vendor-run "Meta gateway" hosts the shared app's callback, verifies signatures, and routes events by Page, IG or WABA ID to the right tenant. The tenant connects outbound, so no inbound ports are needed behind NAT.
  - Privacy cost: Platform Data transits the vendor, so the vendor becomes a data processor (see the Platform Terms section).
- **BYO-app installs:** document the options to put the server behind a reverse proxy with a public cert, or a Cloudflare Tunnel or ngrok-style tunnel.
- **Fallback polling:** poll FB `/{post}/comments`, IG `/{media}/comments` and Threads `/{media}/replies` every N minutes. This catches events missed after the 36h retry window expires.

### Gaps
- The exact Page webhook fields (the `feed` field for comments, `mention`, `messages`) and the full IG field matrix weren't fetched; the IG page links to a matrix I didn't open.
- I didn't verify whether apps in Development mode receive webhooks for tester accounts (commonly reported as yes for app-role users).

## Access: app review, business verification, permissions, Advanced Access, tokens, own app vs shared vendor app

### Takeaway
- **Using your own business's assets:** the app's own admins, developers and testers can use most permissions with Standard Access, without App Review. A business connecting **its own** Page, IG, Threads or WABA through its **own** developer app can get by in Development mode or with Standard Access.
- **Serving other businesses:** this requires Advanced Access, which requires Business Verification plus App Review per permission. Reports suggest review takes 1–3 weeks or about 20 days, with frequent rejections.
- **WhatsApp:** onboarding *other* businesses (Embedded Signup, Coexistence) requires being a Tech Provider or Solution Partner.

So the realistic options are:
- (a) **BYO-app:** each self-hosted customer creates its own Meta app and stays in Standard Access/dev mode, connecting only assets its admins manage. This is technically feasible, but the setup is painful for non-developers.
- (b) **Vendor shared app:** one verified, reviewed app plus a webhook relay. This is the only path to a one-click "Connect Facebook" UX.

### Cited Findings
- **Pages:** calls use a Page access token from Facebook Login by a person who manages the Page. For Pages the user doesn't manage, Page Public Content Access is needed. — [Pages API – Posts](https://developers.facebook.com/docs/pages-api/posts)
- **FB tokens:**
  - A long-lived User token lasts about 60 days and is obtained via `grant_type=fb_exchange_token`.
  - A Page token fetched with a long-lived user token via `/{user}/accounts` has **no expiration date**, though it can be invalidated under certain conditions.
  - An expired user token requires a fresh login.
  - Source: [Long-lived tokens](https://developers.facebook.com/docs/facebook-login/guides/access-tokens/get-long-lived)
- **Threads tokens:**
  - The short-lived token lasts 1h; the long-lived token lasts **60 days**.
  - Refresh via `GET graph.threads.com/refresh_access_token?grant_type=th_refresh_token` once the token is at least 24h old and not expired. A refresh gives a new 60 days; a token not refreshed within 60 days dies.
  - Private-profile permissions last 90 days.
  - Source: [Threads long-lived tokens](https://developers.facebook.com/docs/threads/get-started/long-lived-tokens)
- **Instagram:** all IG publishing setups require "Advanced or Standard Access." — [IG Content Publishing](https://developers.facebook.com/docs/instagram-platform/instagram-api-with-instagram-login/content-publishing)
- **Business Verification:**
  - Since 2023-02-01, Advanced Access requires completed Business Verification. — [postgate.studio](https://postgate.studio/blog/meta-advanced-access) (third-party)
  - Verification is required for certain developer features, and a decision may take up to 14 business days. — [Meta Business Help: Verify your business](https://www.facebook.com/business/help/2058515294227817)
- **Review difficulty:**
  - A `pages_manage_posts` screencast must show the app creating, editing or deleting posts, triggered by the user. Apps whose screencast shows only reads are rejected.
  - Review takes 1–3 weeks, usually with at least one rejection.
  - Sources: [singhamandeep.com 2026 guide](https://singhamandeep.com/facebook-page-api-permissions-app-review/); [woopsocial 2026](https://woopsocial.com/blog/meta-app-review-rejected-2026-fix-guide); [bundle.social "App Review now takes 20 days"](https://bundle.social/blog/meta-app-review-20-days). All third-party.
- **WhatsApp onboarding:**
  - Coexistence (the same number on the WhatsApp Business app and Cloud API) is enabled via Embedded Signup with `featureType=whatsapp_business_app_onboarding`.
  - It requires WA Business app 2.24.17 or later, and the integrator must already be a Solution Partner or Tech Provider.
  - Source: [WA Embedded Signup – onboarding business app users](https://developers.facebook.com/documentation/business-messaging/whatsapp/embedded-signup/onboarding-business-app-users)
  - Embedded Signup v4 shipped in October 2025. Coexistence offboard/reconnect webhooks were added 2026-04-03. — [WhatsApp changelog](https://developers.facebook.com/documentation/business-messaging/whatsapp/changelog/)
  - Hootsuite (September 2026) claims the v2 Embedded Signup endpoint retires in October 2026. This is unverified against Meta. — [Hootsuite](https://www.hootsuite.com/whats-new/whatsapp-coexistence-in-business-app-and-cloud-api)

### Inferences
- **Per-install own app is realistic only for technical customers.** They create an app, add the products (Pages, IG, Threads, WA Cloud), add their staff as app roles, and stay in dev mode or Standard Access.
  - This only works if every human who authorizes is an app role user, which is fine because a business connects its own accounts.
  - Even so, each install still needs Business Verification for some features (WA production number, payment method), and a public HTTPS webhook URL.
- **A shared vendor app** needs Business Verification of the vendor, App Review for each permission with screencasts (`pages_manage_posts`, `pages_read_engagement`, `pages_manage_metadata`, `pages_messaging`, `instagram_business_*`, `threads_*`), and for WhatsApp, Tech Provider enrollment.
  - The App Secret must stay on the vendor relay. Customers' servers must not hold it, because the Platform Terms forbid sharing app secrets.
  - As a consequence, token exchange and refresh calls that need `client_secret` (Threads, FB long-lived exchange) must also go through the vendor relay.
- **Token housekeeping:**
  - FB Page tokens are effectively permanent, so the main risk is invalidation (password change, role removal).
  - Threads and IG tokens need a 60-day refresh cron.

### Gaps
- I didn't fetch the IG Login token lifetimes (believed to be 60-day long-lived tokens with a refresh, like Threads) or the IG Login App Review specifics.
- I found no official Meta statement on whether self-hosted "one app per customer" deployments are allowed or discouraged. Platform Terms section 2.a forbids sublicensing the Platform, which seems to point toward a shared app with the vendor as the developer of record. This is my own interpretation.
- I didn't verify whether `pages_messaging` Advanced Access still needs a separate review for Messenger.

## Rate limits and costs (WhatsApp pricing as of 2026)

### Takeaway
- **FB, IG, Threads, Messenger:** free to use, with call-volume rate limits.
- **WhatsApp:** per-delivered-message pricing since 2025-07-01. Since **2026-10-01**, both service (free-form, in-window) replies beyond 1,000 per month per number and utility templates sent inside the window are **charged**. A human-staffed WhatsApp support thread now costs money per reply.

### Cited Findings
- **Threads:** the API call cap per app-user pair scales with impressions (4,800 calls per impression, with a minimum impression count of 10). Post, reply and delete quotas are listed in the publishing section above. — [Threads overview](https://developers.facebook.com/docs/threads/overview)
- **WhatsApp pricing model:**
  - Charged per **delivered** message, by category and recipient market (47 markets).
  - User-to-business messages are free.
  - Template categories: marketing, utility, authentication.
  - Non-template categories: service, and "Meta Business Agent" (launched 2026-07-01).
  - Source: [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)
- **Free allowances:**
  - 1,000 free service messages per month per business phone number.
  - The free-entry-point window (Click-to-WhatsApp ads) makes all categories free for up to 7 days.
  - Eligible governments and non-profits get free service messages through 2027-12-31.
  - Source: [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)
- **Changes on 2026-10-01:**
  - Service messages beyond the free tier are charged.
  - Utility messages sent inside an open CSW (free since 2025-07-01) are charged.
  - 40 rate updates.
  - Businesses without a payment method by 2026-09-30 may stop delivering service messages.
  - Source: [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)
- **Pricing mechanics:**
  - Pricing changes happen only on the first day of a quarter.
  - Volume tiers apply to utility and authentication only.
  - 16 billing currencies.
  - Meta Business Agent costs $2 per 1M tokens, about 4–5¢ per message.
  - Source: [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)
- **Indicative US rates (third-party, verify against Meta's rate card):** about $0.025 per marketing message and about $0.004 per utility or authentication message. — [quickreply.ai](https://www.quickreply.ai/whatsapp-automation/whatsapp-business-api-pricing); [unipile](https://www.unipile.com/whatsapp-business-api-pricing/)

### Inferences
- The WhatsApp channel UI should show per-message cost warnings and track the 1,000 free service messages per month per number.
- Billing goes to the business's own WABA payment method even with a shared vendor app, because a Tech Provider doesn't pay unless it is a Solution Partner with credit lines.

### Gaps
- I didn't retrieve the official service-message rate per market after October 2026; Meta publishes the rate cards as CSV/PDF.
- I didn't fetch the Graph API Business Use Case rate limits for Pages, IG and Messenger (for example, IG's per-account call caps and the Messenger send limits).

## Policy constraints: automation, data storage and deletion, mirroring content into third-party chat

### Takeaway
- **Platform Terms:** Platform Data may be stored only while needed for a legitimate business purpose. It must be deleted on user request, on account removal, or when the service stops. Data may be shared only with service providers acting on the developer's instructions, never sold, and app secrets and tokens must be protected.
- **Mirroring into a private team chat:** this is acceptable as the business's own support tool. Retention and deletion handling must be built in, including propagating platform deletes to chat messages.
- **Threads restriction:** the Threads terms limit displaying posts "solely to the person who created them." Mirroring the business's own posts to its staff is probably fine; mirroring third-party replies is a grey area.

### Cited Findings
- **Retention and deletion (Platform Terms):**
  - Delete Platform Data when it is "no longer necessary for a legitimate business purpose" (3.d.i.2.a), when you stop operating the product (3.d.i.2.b), and when the user requests deletion or no longer has an account (3.d.i.2.d).
  - Update or delete promptly on a request from Meta or the user (3.d.i.1).
  - Provide a public privacy policy that explains how users request deletion (4.a, 4.b).
  - Source: [Meta Platform Terms](https://developers.facebook.com/terms/dfc_platform_terms/)
- **Sharing and security (Platform Terms):**
  - Sharing is allowed with Service Providers acting "solely for you and at your direction" (3.c.ii.2, 5.a.i.1).
  - Selling or licensing Platform Data is banned (3.a.iv), as is sublicensing the Platform (2.a).
  - Protect, and do not share, user IDs, access tokens and app secrets (6.a.iv).
  - Report security incidents (6.b.i).
  - Meta may audit once a year and request attestations (7.c.i, 7.d).
  - Source: [Meta Platform Terms](https://developers.facebook.com/terms/dfc_platform_terms/)
- **Threads usage restriction:** the API may be used to publish on a person's behalf and to "display those posts in your app solely to the person who created them." — [Threads overview](https://developers.facebook.com/docs/threads/overview)
- **Webhooks:** Meta doesn't store notification history, so the app must keep the data it needs. — [Instagram Platform webhooks](https://developers.facebook.com/docs/instagram-platform/webhooks)
- **Messenger and IG automation rules:** automated-bot disclosure where law requires, a 30 s automated-response rule, approved-use-only message tags, and enforcement after a 7-day remediation period. — [Messenger Platform policy overview](https://developers.facebook.com/docs/messenger-platform/policy/policy-overview)
- **WhatsApp:** templates may be sent only to opted-in users outside the CSW. — [WhatsApp pricing](https://developers.facebook.com/documentation/business-messaging/whatsapp/pricing)

### Inferences
- The bridge should:
  - Subscribe to delete events and soft-delete or tombstone mirrored comments and messages (Threads offers delete webhooks; for FB/IG, `verb=remove` style events or re-polling).
  - Provide a configurable retention period for mirrored platform content.
  - Expose a data deletion request path, and document that the self-hosting business is the data controller.
- With a shared vendor app, the vendor is the "developer" under Platform Terms. It carries the obligations (privacy policy URL, data deletion callback, annual Data Use Checkup, audits) for data flowing through its relay to self-hosted installs. The installs are effectively the vendor's customers acting as "Users." This is a legal-design question for counsel.
- The Threads "display solely to the creator" clause should be reviewed before mirroring other users' Threads replies into a team chat that multiple staff can see.

### Gaps
- The Data Deletion Callback URL requirement and the annual Data Use Checkup are known App Dashboard requirements. The Platform Terms text I fetched doesn't name them, and I didn't verify them separately.
- I didn't fetch WhatsApp Business Messaging Policy specifics (opt-in requirements, prohibited content, human escalation requirement).
- I found no Meta-specific statement on retention periods for mirrored comments beyond "legitimate business purpose."
