# Admin, Identity, Security and Compliance Features of Team Chat Applications

Scope: Slack (incl. Enterprise Grid / Enterprise+), Microsoft Teams, Google Chat, Zulip, Mattermost, Rocket.Chat, Discord, Element/Matrix (Synapse, ESS), Basecamp ONCE Campfire. Research date: 2026-11-03.
Method note: about 20 tool calls. Primary sources were pricing/edition pages and official docs. Several pricing pages lost table column alignment when extracted, so the tier mapping is flagged where it was inferred. Items labelled "background knowledge (unverified)" in Inferences come from prior knowledge and were not re-checked in this session. The report writer should treat them as lower confidence.

## 1. Edition gating: what is table-stakes vs paywalled (identity/SSO/compliance)

### Takeaway
Every vendor puts SAML/SCIM, retention, legal hold, compliance export, audit logs and DLP behind paid tiers. Retention/export/legal hold usually sit in the top tier. The free or open-source tier normally includes password auth, 2FA, guest/basic roles and OAuth/Google login. Zulip is the most generous self-hosted vendor: its Business tier, at $6.67/user/month, includes SAML, LDAP, retention and compliance export. Campfire has essentially no enterprise admin features.

### Cited Findings
**Slack** (plans are now Free / Pro / Business+ / Enterprise+; the pricing page no longer uses the name "Enterprise Grid")
- Prices: Free $0; Pro $8.75 monthly / $7.25 annual; Business+ $18 / $15; Enterprise+ about $45 annual via sales. — [Slack pricing](https://slack.com/pricing)
- Free plan: 90-day visible message history, and data is deleted after 1 year. 10 app integrations. OAuth with Google only. — [Slack pricing](https://slack.com/pricing)
- 2FA, session duration and native device management are listed on all plans. SAML SSO appears to start at Pro/Business+ (column alignment inferred). SCIM is listed for Business+ and Enterprise+. — [Slack pricing](https://slack.com/pricing)
- Full-message data exports: Business+ and above. Single-user export: Enterprise+ only. Data residency: Business+ (likely) and Enterprise+. — [Slack pricing](https://slack.com/pricing)
- Enterprise+ only: legal holds, Discovery API, information barriers, native DLP, Audit Logs API, HIPAA support, domain claiming, granular roles, flagged content, and multiple SAML configurations. EKM is a paid add-on. GovSlack is a separate government offering. — [Slack pricing](https://slack.com/pricing)

**Mattermost** (editions: Professional / Enterprise / Enterprise Advanced. Prices are not published on the page.)
- Professional: SSO via SAML, OpenID Connect and OAuth 2.0. LDAP/AD user sync. Guest accounts. MFA. ABAC access control. — [Mattermost pricing](https://mattermost.com/pricing/)
- Enterprise adds: AD/LDAP/Entra ID group, team and channel sync; delegated granular admin roles; data retention policies including per-team/per-channel rules; legal hold; compliance export to Actiance, Global Relay and custom formats; "advanced logging to multiple destinations"; cluster HA; up to 50,000 concurrent users. — [Mattermost pricing](https://mattermost.com/pricing/)
- Enterprise Advanced adds: air-gapped/DDIL operation, Zero Trust attribute policies, classified information controls, mobility hardening, Intune MAM for iOS, and ID-only push notifications. Up to 200,000 concurrent users. — [Mattermost pricing](https://mattermost.com/pricing/)
- Guest pricing: single-channel guests are free up to a 1:1 ratio with paid seats. Multi-channel guests count as paid users. Every server, including non-production, needs its own license. — [Mattermost pricing](https://mattermost.com/pricing/)

**Zulip**
- Cloud Free: 10,000-message search history and 5 GB storage, but it does include "advanced roles and permissions" and guest accounts. — [Zulip plans](https://zulip.com/plans/)
- Cloud Standard ($6.67 annual / $8 monthly): custom groups, message retention policies. Cloud Plus ($10 / $12, 10-user minimum): SAML SSO, SCIM user and group sync. — [Zulip plans](https://zulip.com/plans/)
- Self-hosted Free: all features, but mobile push notifications are limited to 10 users unless the organisation qualifies as an eligible community. Self-hosted Basic ($3.50/user/month): unlimited push. — [Zulip plans](https://zulip.com/plans/)
- Self-hosted Business ($6.67 annual / $8 monthly, 25-user minimum): SAML and Entra ID SSO, AD/LDAP user sync, guests with configurable access, full and compliance data exports, data retention policies. Self-hosted Enterprise (custom pricing): OpenID Connect SSO, SAML/OIDC group sync, SCIM. — [Zulip plans](https://zulip.com/plans/)
- Note: Zulip is 100% open source. On self-hosted, the "plan" mainly buys the push-notification relay and support entitlement, not code. That is background knowledge consistent with "Self-hosted Free: all features" on [Zulip plans](https://zulip.com/plans/).

**Rocket.Chat**
- Current tracks are Starter (free, self-managed; "core collaboration and security features"), Commercial, Government and Defense. Prices are only available via sales. Voice, native video and "Sovereign AI" are add-ons. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- The comparison table includes SAML, LDAP/AD, OAuth/OIDC, custom roles/RBAC, audit trails, retention, read receipts, DLP, E2EE and air-gapped deployment. The tier mapping could not be extracted. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- Certifications/claims: ISO 27001 and SOC 2 Type 2. HIPAA-supportive (BAA available), FINRA/MiFID II, NIS2/DORA and GDPR for Commercial. FIPS 140-3 and Iron Bank for Government/Defense. DoD ATO up to IL6. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- Items marked "Planned for release in 2026": FIDO2/WebAuthn MFA, customer-controlled key management, post-quantum E2EE and TLS, DISA STIG-hardened deployment, and MDM/AppConfig. In other words, WebAuthn MFA was not GA as of the page snapshot. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)

**Element / Matrix (ESS)**
- Community edition: free, AGPL, self-hosted, intended for non-professional use and evaluation, 1–100 users. Enterprise (ESS Pro with Synapse Pro): per-seat, 100+ users. Sovereign: air-gapped Pro, priced per deployment. — [Element pricing](https://element.io/pricing)
- Features listed (tier mapping not extractable): OIDC SSO, LDAP/AD, SCIM ("Advanced Identity and Access Management"), admin console, in-room auditing/reporting, rules-based retention for messages and media, and the Secure Border Gateway add-on (federation firewalling). Compliance: ISO/IEC 27001:2022, ISO/IEC 5230, Cyber Essentials Plus, Cyber Resilience Act readiness, SBOMs. — [Element pricing](https://element.io/pricing)

**Campfire (ONCE)**
- Now "100% Free" and open source under the MIT license. Self-hosted, can run air-gapped, and pings the vendor once a day for updates (this can be disabled). Has a simple HTTP bot API. No import ("Campfire is a fresh start"). SSO, export, roles and deactivation are not mentioned on the product page. — [Campfire](https://once.com/campfire)

**Microsoft Teams**
- E2EE for meetings requires the organiser to have a Teams Premium licence (attendees don't need one). E2EE for one-to-one calls does not require Premium. — [MS Learn: E2EE meetings](https://learn.microsoft.com/en-us/MicrosoftTeams/end-to-end-encrypted-meetings)

**Google Chat**
- Chat auto-deletion interacts with Vault: deleted messages are subject to Chat and Vault retention rules. When no Vault rule applies, auto-deleted messages are kept for 30 days. — [Google Admin Help 13364888](https://support.Google.com/a/answer/13364888)
- Workspace client-side encryption (CSE) with Vault support is gated to Enterprise Plus and Education tiers. The cited post is about Gmail, not Chat. — [Workspace Updates, Jan 2023](https://workspaceupdates.googleblog.com/2023/01/vault-support-for-client-side-encrypted-emails.html)

### Inferences
- **Table-stakes for a self-hosted small/mid team product:** email+password, invite links, domain-restricted sign-up, TOTP 2FA, OAuth/OIDC login (Google/GitHub/GitLab/generic OIDC), guest accounts, basic roles, deactivation, a session list with remote logout, and basic export. Competitors give these away (Zulip free; Mattermost Professional; Slack's 2FA and session controls on all plans).
- **"Business" tier, with real demand from 25–500-seat orgs:** SAML, LDAP/AD sync, SCIM, retention policies, full export, audit log. Zulip prices this whole bundle at about $6.67/user.
- **"Regulated enterprise" tier:** legal hold, eDiscovery/compliance export connectors (Actiance, Global Relay, Smarsh), DLP, EKM/BYOK, information barriers, data residency, HA clustering, FedRAMP/IL-x, air-gap.
- The open-core vendors (Mattermost, Rocket.Chat, Element) gate SSO/LDAP/SCIM/retention behind licences. Zulip and Campfire don't gate code. A new app that ships OIDC + TOTP + WebAuthn + retention in the open-source core would stand out from the open-core vendors.
- Background knowledge (unverified this session): Mattermost Team Edition / Free supports GitLab SSO and email/password + MFA, and gates SAML/AD to paid tiers. Mattermost "permission schemes" (system, team override, channel moderation) are an Enterprise/Professional feature.

### Gaps
- Exact tier mapping for Rocket.Chat and Element features. The pricing tables did not extract cleanly.
- Mattermost list prices (not shown on the page). Whether the free "Mattermost Entry"/Team Edition still exists and what limits it has was not verified this session.
- Teams and Google Chat admin-tier mapping beyond E2EE and Vault was not researched in depth: Purview retention/eDiscovery is E3/E5, and Google Vault is Business Plus and above. Both are background knowledge only.

## 2. User lifecycle and authentication methods

### Takeaway
SSO protocol coverage is now SAML + OIDC + LDAP + SCIM across the serious products, with OIDC increasingly the primary path. Matrix has moved auth to an OIDC-native service (MAS). Passkeys/WebAuthn are still uneven: Rocket.Chat lists FIDO2/WebAuthn MFA as only planned for 2026.

### Cited Findings
- Mattermost Professional supports SAML, OIDC and OAuth 2.0 SSO, plus LDAP/AD user sync. Group sync is Enterprise. — [Mattermost pricing](https://mattermost.com/pricing/)
- Zulip ships SAML, Entra ID, LDAP/AD, OIDC and SCIM with plan gating (see section 1). — [Zulip plans](https://zulip.com/plans/)
- Synapse can delegate all authentication to Matrix Authentication Service (`matrix_authentication_service` config with endpoint and shared secret, disabled by default). Without it, Synapse keeps its legacy internal auth. — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- Synapse sign-up controls include registration tokens (`rc_registration_token_validity` rate limit), `limit_usage_by_mau` / `max_mau_value`, `block_non_admin_invites`, and `hs_disabled` to block all users. — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- ESS lists OIDC SSO, LDAP/AD auth and SCIM. — [Element pricing](https://element.io/pricing)
- Rocket.Chat lists SAML, LDAP/AD and OAuth/OIDC. FIDO2/WebAuthn MFA is "planned for release in 2026". — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- Slack: Google OAuth on Free, SAML on paid plans, SCIM from Business+, multiple SAML configs and domain claiming on Enterprise+. — [Slack pricing](https://slack.com/pricing)
- Discord: servers can require moderators to have 2FA. Permissions marked `*` require 2FA when the server enforces it. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Campfire: invite-based joining. No SSO is mentioned. — [Campfire](https://once.com/campfire)

### Inferences
- Design suggestion: treat OIDC as the first-class SSO path, since it covers Entra, Google, Okta, Keycloak and Authentik. Add SAML for enterprises. Add SCIM 2.0 for provisioning and deprovisioning (the deactivation lifecycle). LDAP should be optional or delegated to the IdP. Matrix's MAS approach (separate OIDC auth service) is a precedent for keeping the chat server out of credential handling.
- Domain-restricted sign-up, invite links with expiry/use-count, and admin-approved registration are all cheap to build and expected.
- Background knowledge (unverified): Zulip supports "restrict sign-up to email domains", invitation-only orgs, custom profile fields, and user groups with group-based permissions. Slack and Mattermost also support custom profile fields, and Slack/Teams map these from SCIM/Entra attributes.

### Gaps
- Passkey support status in Slack, Teams, Zulip and Mattermost was not verified this session.
- Magic-link login support per product was not verified. Slack historically supports email "magic code" sign-in (background knowledge).

## 3. Roles, permissions and moderation models

### Takeaway
Two dominant models exist. One is fixed tiered roles plus per-setting policy (Slack, Zulip, Mattermost schemes). The other is a composable permission bitfield with per-channel allow/deny overwrites (Discord). Matrix uses per-room numeric power levels. Discord's model is the best-specified one to copy for flexible per-channel roles.

### Cited Findings
- Discord permissions are a bitfield serialised as a string (big-integer). A member's base permissions are the union of the `@everyone` role and all their roles. The guild owner has everything. `ADMINISTRATOR` grants all permissions and bypasses overwrites. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Discord overwrite resolution order, where later steps override earlier ones:
  1. Base `@everyone`
  2. Role grants
  3. `@everyone` channel deny
  4. `@everyone` channel allow
  5. Role channel denies
  6. Role channel allows
  7. Member deny
  8. Member allow
  — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Discord's role hierarchy only governs management actions: assigning roles, editing them, and kicking/banning lower-ranked members. Allow vs deny between roles is not position-based; allow wins. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Discord implicit permissions: no `VIEW_CHANNEL` makes everything else in the channel irrelevant. No `SEND_MESSAGES` implicitly disables mention-everyone, attachments and embeds. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Discord moderation primitives: timed-out members keep only `VIEW_CHANNEL` and `READ_MESSAGE_HISTORY`. Threads require `SEND_MESSAGES_IN_THREADS`. Categories use "permission syncing", not inheritance. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Recent Discord permission splits: `PIN_MESSAGES` (bit 51), `BYPASS_SLOWMODE` (bit 52), and `CREATE_GUILD_EXPRESSIONS` (bit 43) vs `MANAGE_GUILD_EXPRESSIONS`. Also `SEND_POLLS`, `USE_EXTERNAL_APPS` and `SET_VOICE_CHANNEL_STATUS`. Starting 16 Nov 2026, bots without view permission get obfuscated channel visibility by default. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Mattermost: delegated granular admin roles (Enterprise) and ABAC (all paid tiers). Enterprise Advanced adds Zero Trust attribute policies. — [Mattermost pricing](https://mattermost.com/pricing/)
- Slack: "granular roles" and "flagged content" are Enterprise+ only. — [Slack pricing](https://slack.com/pricing)
- Zulip Cloud Free already includes "advanced roles and permissions" and guests. Custom groups are Standard and up. — [Zulip plans](https://zulip.com/plans/)
- Synapse has a report rate limit (`rc_reports` 1/s, burst 5), meaning user "report content" is a server feature. — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- Rocket.Chat lists custom roles/RBAC. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)

### Inferences
- Recommendation: a Discord-style bitfield with role and member overwrites at the channel level gives custom roles "for free". Present it in the UI as named presets (Owner/Admin/Moderator/Member/Guest) so small teams never need the matrix. Add slow mode with a bypass bit, timeouts, kick/ban, and pin as its own bit.
- Background knowledge (unverified): Matrix power levels are integers (0 user, 50 moderator, 100 admin by default) stored in the `m.room.power_levels` state event, with per-event-type thresholds (ban, kick, redact, state_default, events{}). Room v12 (2025) gave room creators "infinite" power level to fix state-reset/takeover issues. Zulip roles are Owner/Admin/Moderator/Member/Guest, with many settings definable as "who can X" via user groups. Mattermost permission schemes are System scheme → Team override schemes → Channel moderation settings.
- Background knowledge: spam/abuse tooling in open-source products is weak compared with Discord AutoMod. Matrix relies on Mjolnir/Draupnir moderation bots and Synapse spam-checker modules.

### Gaps
- No primary sources were fetched for Matrix power levels, Zulip roles, Mattermost permission schemes, Slack/Teams moderation, or Discord AutoMod. The background knowledge above needs verification.

## 4. Data governance: retention, legal hold, eDiscovery, export, DLP, audit, residency

### Takeaway
Retention policies (global plus per-channel override) are the governance feature mid-size self-hosters ask for most. Legal hold, eDiscovery connectors and DLP are top-tier in every commercial product. Matrix's retention is interesting because it is per-room and policy-bounded by the server admin.

### Cited Findings
- Synapse retention: `retention.enabled` is false by default. Rooms set an `m.room.retention` state event. The admin bounds it with `allowed_lifetime_min` / `allowed_lifetime_max` and a `default_policy`. Purge jobs run daily and can be split by lifetime range. `redaction_retention_period` defaults to 7 days, meaning redacted content is kept that long before being purged. — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- Mattermost Enterprise: retention policies with per-team/channel rules, legal hold, and compliance export (Actiance, Global Relay, custom). — [Mattermost pricing](https://mattermost.com/pricing/)
- Mattermost v11.3 (Enterprise Advanced) added "burn-on-read" self-deleting messages. Two CVEs followed: CVE-2026-2578, where content leaked through a WebSocket deletion event, and CVE-2026-6339, affecting the reveal endpoint in 11.4.x/11.5.x. — [Mattermost v11.3 blog](https://mattermost.com/blog/mattermost-v11-3-is-now-available/); [CVE-2026-2578](https://vulert.com/vuln-db/CVE-2026-2578); [OSV CVE-2026-6339](https://osv.dev/vulnerability/CVE-2026-6339)
- Slack: full exports from Business+, legal hold, Discovery API, DLP, information barriers and Audit Logs API on Enterprise+. On Free, data is deleted after 1 year. — [Slack pricing](https://slack.com/pricing)
- Zulip: retention policies (Cloud Standard+, Self-hosted Business+). Full and compliance exports (Self-hosted Business). GDPR is listed. — [Zulip plans](https://zulip.com/plans/)
- Google Chat: retention and auto-deletion governed by Google Vault, with a 30-day grace period when no Vault rule applies. — [Google Admin Help](https://support.Google.com/a/answer/13364888)
- ESS: rules-based retention for messages and media, plus in-room auditing. — [Element pricing](https://element.io/pricing)
- Rocket.Chat lists audit trails, retention and DLP (tier unknown). — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- Campfire: no import, and no export is mentioned. — [Campfire](https://once.com/campfire)

### Inferences
- Background knowledge (unverified this session):
  - Slack's export is a ZIP of per-channel folders with one JSON file per day, plus `users.json` and `channels.json`. It has become the de facto import format: Zulip, Mattermost and Rocket.Chat all import Slack exports.
  - Zulip also imports from Mattermost and Rocket.Chat and has its own tarball export/import used for Cloud↔self-hosted migration.
  - Mattermost's compliance export formats are Actiance XML, GlobalRelay EML and CSV.
- For the new app: support Slack-export import early (it drives migration), plus a documented JSON export. A compliance export in CSV/EML and audit-log streaming (JSON to syslog/webhook) cover most mid-market needs. Legal hold can be a retention exemption flag per user/channel.
- Lesson from the burn-on-read CVEs: deletion events and real-time fanout must not carry content, and ephemeral-message features need to be threat-modelled across all transports.

### Gaps
- Data residency options per vendor beyond Slack were not researched.
- Teams/Purview retention, eDiscovery and DLP specifics were not fetched.
- Zulip's export/import doc pages were not fetched. Formats are stated from background knowledge only.

## 5. Encryption: TLS, at rest, E2EE and its tradeoffs

### Takeaway
Only Matrix (and Rocket.Chat, in a limited way) offer E2EE for text chat among the self-hosted products. Teams uses E2EE only for calls and meetings. Slack offers customer-managed keys (EKM) instead of E2EE. Every vendor that ships E2EE documents losing server-side search, auditing and bots. Matrix's ongoing pain is device verification and key backup UX, now being forced by MSC4153. MLS is still not production in Matrix as of late 2026.

### Cited Findings
**Matrix / Element**
- MSC4153 is accepted. The spec now says encrypted to-device messages "SHOULD NOT be sent to non-cross-signed devices". Element planned to switch its clients' defaults to exclude non-cross-signed devices in April 2026, and clients were going to start forcing users to verify their own devices beforehand. — [matrix.org, Nov 2025: Exclude insecure devices](https://matrix.org/blog/2025/11/exclude-insecure-devices/)
- This is part of the "invisible cryptography" effort, which includes MSC4161 terminology and identity pinning. Users must verify their own devices, not other people's. — [Matrix Conf 2024 slides](https://2024.matrix.org/documents/talk_slides/LABG%202024-09-20%2014_15%20Valere%20Fedronic%20-%20Invisible%20Cryptography.pdf)
- MLS in Matrix: the 2023 "giant leap with MLS" proof of concept was decentralised-MLS work funded partly via BWI. A Matrix Conference 2026 talk still describes "ongoing work on next generation encryption". The arewemlsyet.com proof of concept does not persist state. — [matrix.org MLS blog 2023](https://matrix.org/blog/2023/07/a-giant-leap-with-mls/); [Matrix Conf 2026 talk](https://cfp.2026.matrix.org/matrix-conference-2026/talk/8ZCYUQ/); [arewemlsyet.com](https://arewemlsyet.com/)

**Microsoft Teams**
- E2EE covers one-to-one calls and meetings only. It is managed through enhanced encryption policies (`Set-CsTeamsEnhancedEncryptionPolicy`). Meetings require the organiser to have Teams Premium. One-to-one call E2EE is off by default in the Global policy. — [MS Learn](https://learn.microsoft.com/en-us/MicrosoftTeams/end-to-end-encrypted-meetings); [MS Learn: Teams E2EE](https://learn.microsoft.com/microsoftteams/teams-end-to-end-encryption)
- Teams E2EE tradeoffs: no recording, live captions or transcription. Users subject to compliance recording can't join. Meetings are limited to 200 participants (50 for Teams Rooms/Surface Hub). Sensitivity labels can enforce E2EE. — [MS Learn](https://learn.microsoft.com/en-us/MicrosoftTeams/end-to-end-encrypted-meetings)

**Slack**
- Slack has no E2EE. Its EKM add-on keeps the customer master key in the customer's AWS KMS, which wraps Slack's data keys. Rotating the key re-encrypts all messages and files. Revocation can be scoped (for example per channel, time window or file). AWS CloudTrail logs key requests. — [Slack Engineering: EKM](https://slack.engineering/engineering-dive-into-slack-enterprise-key-management); [Slack EKM blog](https://slack.com/intl/en-in/blog/transformation/introduction-enterprise-key-management-for-security)

**Rocket.Chat**
- E2EE is available only for DMs, discussions and private channels, not public channels. It is enabled in Administration → Workspace → Settings → End-to-end encryption. Encrypted messages are excluded from search, can't be audited, and bots can't read them unless they support E2EE. Mentions can work in encrypted content. — [Rocket.Chat E2E docs](https://docs.rocket.chat/e2e-encryption); [Rocket.Chat E2EE user guide](https://docs.rocket.chat/docs/end-to-end-encryption-user-guide); [GitHub PR #32551](https://github.com/RocketChat/Rocket.Chat/pull/32551)
- Customer-controlled key management and post-quantum E2EE/TLS are planned for 2026. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)

**Mattermost**
- There is no official E2EE for messages. In May 2025 Mattermost and Qrypt announced a joint development program for quantum-secure E2EE, with no shipped release found. Quarkslab's community E2EE plugin (WebCrypto, non-extractable keys) appears unmaintained since around mid-2024. Mattermost has run a community survey on E2EE use cases. — [Qrypt announcement](https://business.mammothtimes.com/mammothtimes/article/gnwcq-2025-5-8-mattermost-and-qrypt-announce-joint-development-program-for-quantum-secure-end-to-end-encryption-collaboration-platform); [Quarkslab plugin](https://blog.quarkslab.com/mattermost-end-to-end-encryption-plugin.html); [Mattermost forum](https://forum.mattermost.com/t/your-input-needed-end-to-end-encryption-e2ee-in-mattermost/20590)
- Enterprise Advanced has "ID-only push notifications", meaning no message content is sent through the push provider. — [Mattermost pricing](https://mattermost.com/pricing/)

**Zulip**
- Zulip has no message E2EE. A 2019 third-party analysis says this is because full-text search and shared stream history are hard to build on E2EE, and that messages are stored as plaintext in PostgreSQL. No official Zulip statement was found. — [Medium, 2019](https://sunitha98selvan.medium.com/how-secure-is-zulip-2af8da0b7289)
- Recent: E2EE for mobile push notifications is supported on Zulip Server 11.0+ and Cloud. Admins can require it, and notifications then omit content for clients without support. Zulip 12.0 (about April 2026) is reported to expand on this. The source is a secondary aggregator, and its headline overstates this as "adds end-to-end encryption". — [pulse.bot (secondary)](https://www.pulse.bot/saas/news/zulip-120-launch-adds-endtoend-encryption-and-docker-upgrade-for-saas-chat-0b009daf-b5dc-447f-9d2a-5035f5e4bf67/); [Zulip mobile notifications help](https://zulip.ietf.org/help/mobile-notifications)
- Real-world consequence: conda-forge moved private discussions from Element to Zulip but noted that Zulip's lack of E2EE makes it unsuitable for sensitive matters. — [conda-forge CFEP-23](https://github.com/conda-forge/cfep/blob/main/cfep-23.md)

**Google Chat**
- CSE exists in Workspace for Enterprise Plus tiers. When content is CSE-encrypted, Vault sees only metadata. The cited evidence is for Gmail. Chat CSE was not confirmed. — [Workspace Updates](https://workspaceupdates.googleblog.com/2023/01/vault-support-for-client-side-encrypted-emails.html)

### Inferences
- Pragmatic design for a self-hosted team app: TLS everywhere plus encryption at rest (DB/disk, optional app-level envelope encryption with an external KMS, in the style of Slack EKM) gives the admin-visible, searchable, compliance-exportable model that teams expect. Two cheap wins: content-free or encrypted push notifications (Zulip, Mattermost precedent) and authenticated media.
- If E2EE is offered, follow the Rocket.Chat/Teams pattern: opt-in, scoped to DMs and private channels, with documented loss of search, bots, audit and compliance export. MLS (RFC 9420) is the modern choice for a centralised server. Matrix's difficulty is MLS in a decentralised setting, which a single Go server avoids.
- The Matrix lesson: key backup, cross-signing and device verification are the main UX cost. Matrix is now forcing verification (MSC4153). If E2EE is built, design recovery-key/passkey-backed key backup from day one.
- Background knowledge (unverified): Discord added E2EE (the DAVE protocol, MLS-based) for voice/video calls in 2024–2025, but text remains unencrypted.

### Gaps
- Whether Element actually shipped the April 2026 MSC4153 default change was not confirmed from a primary source.
- Official Zulip statement on E2EE: the help page URL tried returned 404.
- Google Chat CSE availability was not confirmed.
- Certifications: Slack, Teams and Google hold SOC 2, ISO 27001, HIPAA (BAA) and FedRAMP (GovSlack, GCC High) per background knowledge only. Rocket.Chat's and Element's certifications are cited above.

## 6. Rate limiting, abuse prevention, sessions, devices, analytics

### Takeaway
Synapse's documented `rc_*` token-bucket limits are a ready-made template for per-action rate limiting. Session duration and device management are table-stakes (Slack offers them on all plans). Mobile device management (MDM/MAM) is enterprise-tier.

### Cited Findings
- Synapse defaults (token bucket of `per_second` + `burst_count`):
  - `rc_message`: 0.2/s, burst 10
  - `rc_registration`: 0.17/s, burst 3
  - `rc_login`: address/account 0.003/s, burst 5; failed_attempts 0.17/s, burst 3
  - `rc_joins`: local 0.1/s, burst 10; remote 0.01/s, burst 10
  - `rc_invites`: per_room/per_issuer 0.3/s, burst 10; per_user 0.003/s, burst 5
  - `rc_room_creation`: 0.016/s, burst 10
  - `rc_media_create`: 10/s, burst 50
  - `rc_reports`: 1/s, burst 5

  — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- Synapse abuse and privacy controls: `max_upload_size` 50M, per-user `media_upload_limits`, `max_pending_media_uploads`, `enable_authenticated_media` (default true), `ip_range_blacklist` (SSRF protection for URL previews etc.), `federation_domain_whitelist`, `limit_profile_requests_to_users_who_share_rooms`, `require_auth_for_profile_requests`, and `limit_remote_rooms`. The admin API is at `/_synapse/admin`. — [Synapse config docs](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html)
- Slack: 2FA, session duration and native device management are on all plans. — [Slack pricing](https://slack.com/pricing)
- Mattermost Enterprise Advanced: Intune MAM for iOS and mobility hardening. — [Mattermost pricing](https://mattermost.com/pricing/)
- Rocket.Chat: MDM/AppConfig and managed mobile enforcement are planned for 2026. — [Rocket.Chat pricing](https://www.rocket.chat/pricing)
- Discord: timeouts strip permissions; there are 2FA requirements for moderation permissions; `BYPASS_SLOWMODE` is its own bit. — [Discord permissions](https://docs.discord.com/developers/topics/permissions)
- Campfire: phones home daily for updates (can be disabled), which is relevant to privacy-sensitive admins. — [Campfire](https://once.com/campfire)

### Inferences
- Build per-action token buckets (message, login per IP/account, failed login, registration, invite, channel creation, upload, report) as configurable limits from the start. Expose a "sessions/devices" list per user with admin-forced logout. Make SCIM deactivation revoke all sessions.
- Analytics: background knowledge only. Slack has workspace analytics (active members, messages) on paid plans. Mattermost has System Console site statistics. Zulip has `/stats` usage graphs. A basic admin stats page (DAU/WAU, messages per channel, storage) is table-stakes for self-hosters.

### Gaps
- Admin analytics features were not researched from primary sources for any product.
- Teams and Google Chat session/device management (Entra Conditional Access, Google endpoint management) was not fetched.
- Zulip and Mattermost rate-limit defaults were not fetched.
