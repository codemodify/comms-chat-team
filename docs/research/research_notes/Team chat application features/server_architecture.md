# Server-side architecture of team chat systems (input for a self-hostable Go chat server)

Scope note: about 17 search/fetch calls. Primary sources were fetched for Zulip (events system, sending messages), Discord (message storage, read states, Elixir scaling), Slack (real-time messaging, Flannel, Vitess), Matrix (MSC4186), Tinode and Mattermost HA docs. Items marked "[prior knowledge, unverified this session]" come from background knowledge and were not re-checked against a source in this session. The report writer should treat them as leads, not citations.

## Real-time delivery: event streams, resumption, reconnect/catch-up, ordering and idempotency

### Takeaway
The strongest pattern to copy is Zulip's: register a per-client event queue, fetch initial state, replay queued events over that state so it can't race, then keep receiving events with a monotonically increasing per-queue `last_event_id` acknowledgement. On top of that, use client-generated `local_id`s for local echo and idempotency. Matrix (`since`/`pos` tokens) and Slack (gateway servers subscribing to channel servers) are the same idea at different scales.

### Cited Findings
- **Zulip, how events are generated.** `send_event_on_commit(realm, event, users)` marshals the event to JSON onto the `notify_tornado` RabbitMQ queue. It is called inside the DB transaction, so an event is only emitted if the change commits. The realm is passed through for sharding. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Zulip, register and poll.** `POST /json/register` creates a per-client queue and returns `queue_id` plus an initial `last_event_id`. `GET /json/events` is long-polled; Zulip chose this over WebSockets for client compatibility. On each poll the client sends `last_event_id`, and the server deletes events with IDs at or below it. The docs call the result exactly-once delivery despite network failures. Event IDs are per-queue counters. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Zulip, heartbeats, expiry and restarts.** A heartbeat event is sent at least about every 45 s so NATs that drop connections idle for 60 s don't cut the poll. Queues are garbage-collected after 10 minutes of client inactivity by default. A client that comes back after that gets "queue not found" and must reload its full state. Queues are saved to disk and reloaded when Tornado restarts. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Zulip, race-free initial state.** The queue is created first. State is then fetched non-atomically (100 ms or more). Events that arrived since queue creation are applied to that state with `apply_events`, so the result equals an atomic snapshot. Message content is excluded from the initial state: clients fetch messages separately and drop events for messages they haven't loaded. The test helper `verify_action` checks that a stale state plus events equals a freshly fetched state. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Zulip, size of the delivery layer.** The Tornado code is roughly 2,000 lines in `zerver/tornado/`. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Zulip local echo and idempotency.** The client renders the message immediately with a temporary ID equal to the highest seen message ID + 0.01, so it sorts correctly and can't collide with a real ID. `POST /messages` carries `queue_id` and `local_id`. The server echoes `local_message_id` in the message event so the sender can replace the echoed message. The backend Markdown renderer is authoritative. The frontend renderer is used only for local echo, and only when `contains_backend_only_syntax` says the message is safe to render locally. — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)
- **Matrix Simplified Sliding Sync (MSC4186).** The client sends `POST /_matrix/client/v4/sync` (unstable path `org.matrix.simplified_msc3575`) with these parts:
  - **Lists:** server-maintained room lists sorted by activity, with filters (`is_dm`, `spaces`, `is_encrypted`, tags and others), an inclusive `range` window, and a total `count`. At most 100 lists.
  - **Room subscriptions:** explicit room IDs, at most 100.
  - **Per-room config:** `timeline_limit` and `required_state` (include/exclude matchers plus `lazy_members`).
  - **`pos` token:** each response returns one, and the next request must send the last processed `pos`. `conn_id` separates concurrent connections, with one request in flight per connection. The server can expire a connection with `M_UNKNOWN_POS` (HTTP 400), which makes the client restart.
  - **Unchanged fields** are omitted unless `initial` is true.
  - **Extensions** (to-device, e2ee, typing, receipts, presence, account data) are deferred to other MSCs.
  - **Removals:** compared with Synapse's experimental implementation, it drops `notification_count`/`highlight_count` and timeline filtering.
  - **Status:** still a draft on branch `erikj/sss`, using unstable prefixes. — [MSC4186](https://github.com/matrix-org/matrix-spec-proposals/blob/erikj/sss/proposals/4186-simplified-sliding-sync.md)
- **Slack real-time architecture.**
  - **Channel Servers (CS)** are stateful and in-memory, and hold recent channel history. Channels are consistent-hashed onto CS hosts, about 16M channels per host at peak.
  - **CHARMs** manage the hash ring. A replacement CS is ready in under 20 s, and affected channels see higher delivery latency meanwhile. Consul handles discovery.
  - **Gateway Servers (GS)** are stateful and hold per-user WebSocket subscriptions. They are deployed per region, with Envoy terminating TLS in front.
  - **Admin Servers (AS)** are stateless and route web-app writes to the right CS.
  - **Presence Servers** hash users. Clients get presence only for users visible on screen.
  - **Send path:** client POSTs to the web app API, then AS, then CS, then every subscribed GS worldwide, then clients. Delivery is about 500 ms worldwide.
  - **Boot:** the GS fetches the user's channels, sends the client its initial data, then subscribes asynchronously to the relevant CSs.
  - **Other events:** reactions and member joins take the same path. Typing indicators are transient: routed the same way but never stored. — [Slack: Real-time messaging](https://slack.engineering/real-time-messaging/)
- **Discord sessions.** One session process per WebSocket talks to guild processes on remote Erlang nodes, and the guild fans each event out to every connected session.
  - The original design worked for groups of 25 or fewer. Large guilds later reached about 30k concurrent users, and their guild processes fell behind.
  - A single `send/2` took 30–70 µs. A large guild publish took 0.9–2.1 s at peak.
  - The fix was Manifold: group recipient PIDs by node, make one send per node, then partition across cores on the receiving node. It keeps ordering.
  - Each session VM holds up to 500k sessions, and users average about 5 guilds. — [Discord: Scaling Elixir to 5M concurrent users](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)
- **Discord overload protection.** About 5M sessions flooded about 10 guild-registry processes, and retried timeouts caused memory exhaustion. Discord's fix was a semaphore built on `:ets.update_counter/4`, so callers skip calls likely to fail. They chose this over a circuit breaker. After that, a presence outage left sessions stable and presence rebuilt within minutes. — [Discord Elixir post](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)
- **Tinode transports.** JSON over WebSocket, with long-polling fallback, or protobuf over gRPC. — [tinode/chat](https://github.com/tinode/chat)

### Inferences
- **Delivery model for the Go server.** Use one in-process "hub" that holds per-client queues: a ring buffer of events with a monotonic `event_id`, keyed by `queue_id`. Serve them over both WebSocket and long-poll, since the terminal client may prefer simple HTTP. Delete events up to the acked ID on each request. Expire queues after N minutes, and when a client returns to an expired queue, re-register and refetch state.
- **Transactional outbox.** Emit events only after commit, as Zulip does with `send_event_on_commit`. In Go, that means an outbox table written in the same transaction, or a post-commit hook.
- **Idempotent sends.** Require a client-generated `local_id` (for example a UUID or ULID) on every send. Store a unique key of (sender, client/device, local_id) so retries after a reconnect don't create duplicates. Return the server ID in the echo event. This gives at-least-once transport with exactly-once effect.
- **Ordering.** A per-channel monotonic sequence number, allocated in the same transaction as the insert, gives clients a gap-detection signal: on reconnect, fetch messages after the last seq seen per channel. The per-queue `event_id` covers everything else.
- **Matrix vs Slack long-polling.** Matrix `/sync` with `since` and Slack's RTM WebSocket are both "token since last delivered" designs [prior knowledge, unverified this session: Slack deprecated RTM for new apps in favour of the Events API (HTTP push) and Socket Mode].

### Gaps
- I didn't fetch the classic Matrix `/v3/sync` `since`/`next_batch` semantics or Synapse's stream-token internals.
- I didn't fetch Slack RTM vs Events API deprecation details or the Socket Mode docs.
- I didn't fetch Mattermost's websocket reconnect `sequence`/`connection_id` resumption [prior knowledge, unverified this session: Mattermost added a websocket reconnect mechanism with a connection_id and missed-message buffer around v7].
- The Zulip doc doesn't describe the Tornado sharding scheme in detail.

## Data model: messages, channels, membership, threads, reactions, edits, attachments; IDs and pagination

### Takeaway
All systems use time-sortable 64-bit IDs (Discord and Twitter-style snowflakes) or a global monotonic sequence (Zulip's integer message IDs). Large-scale stores partition messages by channel plus a time bucket. Paginate by ID cursor ("before/after message_id, limit N"), never by offset.

### Cited Findings
- **Discord IDs and partitioning.** All IDs are snowflakes, so they sort chronologically. Messages are partitioned by (channel_id, bucket), where a bucket is a static time window, and replicated 3x. Hot partitions in big servers plus quorum reads slowed the whole cluster. — [Discord: How Discord stores trillions of messages](https://discord.com/blog/how-discord-stores-trillions-of-messages)
- **Slack resharding.** Slack moved from MySQL shards keyed by workspace ID (with a metadata cluster mapping team to shard, active-active across 2 DCs with async replication) to Vitess sharded by channel ID. Workspace sharding caused hot spots and shard-wide outages. Vitess reached 2.3M QPS at peak (2M reads, 300k writes), median 2 ms and p99 11 ms. The migration ran 2017 to end of 2020, with 99% of query load moved by late 2020. — [Slack: Scaling datastores with Vitess](https://slack.engineering/scaling-datastores-at-slack-with-vitess/)
- **Zulip edits and rendering.** Edit history is stored in `message.edit_history` and shown in the UI. The server renders Markdown during `check_message` validation. — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)
- **Zulip local-echo IDs.** The local-echo trick (max ID + 0.01) relies on message IDs being globally increasing integers. — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)

### Inferences
- **IDs.** At small-server scale, a Postgres or SQLite `BIGINT` identity column is a global monotonic ID and is simpler than snowflakes. If multi-node writers or client-sortable IDs are needed later, use snowflakes (ms timestamp + node + seq) or ULIDs. Snowflakes fit in int64, which helps JS clients only if kept below 2^53 or sent as strings (Discord sends strings [prior knowledge]).
- **Tables.** Suggested schema:
  - `messages(id, channel_id, thread_root_id NULL, sender_id, content_raw, content_rendered, created_at, edited_at, deleted_at, client_local_id)`
  - `message_edits(message_id, rev, content, edited_at, editor_id)`: a separate table rather than Zulip's JSON column, so history is queryable.
  - `reactions(message_id, user_id, emoji, PRIMARY KEY all three)`
  - `channel_members(channel_id, user_id, role, joined_at, last_read_message_id, mention_count)`
  - `attachments(id, sha256, size, mime, storage_key)` plus a join table `message_attachments`.
- **Threads.** Zulip-style topics fit as a `topic` string column, Slack/Mattermost-style threads as `root_id`.
- **Pagination.** Use `WHERE channel_id=? AND id < ? ORDER BY id DESC LIMIT n` with an index on (channel_id, id). This is the relational analogue of Discord's (channel, bucket) partitioning.

### Gaps
- I didn't fetch Mattermost's schema (Posts/Channels/ChannelMembers/Threads), Zulip's Message/Recipient model docs, or Matrix's event DAG/room-version model.
- I didn't fetch Rocket.Chat's MongoDB collections (`rocketchat_message`, `rocketchat_subscription`).

## Unread/read state at scale

### Takeaway
There are two models. In the per-message flags model (Zulip `UserMessage`), you write one row per recipient per message: it gives exact per-message read and star state, but write cost is O(subscribers), which Zulip offsets with "soft deactivation". In the per-user per-channel pointer model (Discord Read States, Slack, Mattermost `ChannelMembers` [prior knowledge]), you keep a last-read ID plus a mention counter: O(1) per read, with counts derived. A small Go server should use the pointer model and add flag rows only for sparse things such as mentions, stars and bookmarks.

### Cited Findings
- **Zulip UserMessage.** One `UserMessage` row per recipient, sender included, with a 32-bit flags bitfield (read, starred, mentioned, alert word, and so on). Each row is 3 integers. Writing N rows for N subscribers is the main DB cost of sending. — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)
- **Zulip soft deactivation.** Users idle for a few weeks are "soft-deactivated", and no `UserMessage` rows are written for them. `add_missing_messages` backfills when they return, optionally ahead of time from a nightly cron. Messages with interesting flags such as mentions still get rows at send time, because re-parsing them later costs over 10 ms. Before soft deactivation, send latency was about 1 s per 2,000 subscribers. After it, a 5,000-subscriber channel with 500 active users delivers in a couple hundred ms. — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)
- **Discord Read States.** There is one Read State per user per channel, billions of them. Each holds counters that are updated atomically and often reset to 0, such as the @mention count. The service is in the hot path on every connection, every message sent and every message read.
  - **Cache:** an in-memory LRU with millions of users and tens of millions of states per server, handling hundreds of thousands of updates per second.
  - **Persistence:** Cassandra. Each update schedules a commit 30 s later, and a commit also happens on eviction, which comes to tens of thousands of writes per second.
  - **Go problem:** the forced GC every 2 minutes scanned the huge LRU and caused latency spikes. Tuning GC percent did nothing.
  - **Rust rewrite (May 2019):** removed the spikes, and the cache was raised to 8M states.
  - **Gap in the article:** it does not explicitly name a "last read message id" field. — [Discord: Why switching from Go to Rust](https://discord.com/blog/why-discord-is-switching-from-go-to-rust)
- **Matrix MSC4186** removes `notification_count`/`highlight_count` from the sliding-sync room response, compared with Synapse's experimental implementation. — [MSC4186](https://github.com/matrix-org/matrix-spec-proposals/blob/erikj/sss/proposals/4186-simplified-sliding-sync.md)

### Inferences
- **Recommended model.** Store `channel_members.last_read_message_id` plus `mention_count` (and `unread_mention_ids` if needed). Compute the unread count as `COUNT(*) WHERE channel_id=? AND id > last_read`, cached or capped (for example "99+"). Mark-read is one UPDATE. Send a "read_state" event to the user's other devices for multi-device sync.
- **Write coalescing.** Discord's 30 s delayed-commit pattern is worth copying for high-frequency read-pointer updates: keep dirty state in memory and flush in batches. Only do this if you accept losing up to 30 s of read state on a crash.
- **Go GC lesson.** Discord's problem was a huge pointer-heavy heap in a GC'd language. Modern Go (1.19+ `GOMEMLIMIT`, 2-minute forced GC still present) plus pointer-free structures (maps of value structs, or an off-heap store) mitigates it. A small self-hosted server is orders of magnitude below that scale anyway.

### Gaps
- I didn't fetch Matrix read receipts (`m.read`, `m.read.private`, threaded receipts MSC3771) or how push rules compute notification counts in Synapse.
- I didn't fetch Mattermost ChannelMembers `MsgCount`/`MentionCount` semantics.
- The Zulip `unread-messages` subsystem doc URL returned 404.

## Search

### Takeaway
I didn't gather primary sources this session. Based on prior knowledge only: Mattermost defaults to database full-text search (Postgres/MySQL), offers Bleve as an embedded option, and offers Elasticsearch/OpenSearch for large or enterprise deployments. Zulip uses Postgres full-text search, with PGroonga as an option for CJK. For a single-binary Go server, SQLite FTS5 or Postgres `tsvector`, with permission filtering done by joining on channel membership, is the pragmatic default.

### Cited Findings
- No sources were fetched for search in this session.

### Inferences
- **Permission-aware search** is easiest when the search index lives in the same database as membership: `JOIN channel_members ON user_id=$me` in the same query. External indexes (Bleve, Meilisearch, OpenSearch) need channel IDs indexed per document plus a filter on the user's channel set at query time, and become stale when membership changes.
- **Upgrade path.** Bleve (Apache-2.0, pure Go) is the natural embedded upgrade path for a Go binary when SQLite FTS5/Postgres FTS isn't enough [prior knowledge].

### Gaps
- Mattermost's Bleve status: [prior knowledge, unverified this session: Mattermost marked Bleve as deprecated/experimental in later versions]. Needs verification.
- Zulip full-text search docs (`zulip.readthedocs.io/en/latest/subsystems/full-text-search.html`) weren't fetched.
- Meilisearch/Tantivy comparisons weren't researched.

## File storage

### Takeaway
Self-hosted chat servers support both local disk and S3-compatible storage, and transfer large objects out of band from the message stream. Clustered deployments require shared storage (S3 or NFS).

### Cited Findings
- **Tinode** stores and transfers large objects (images, documents) out of band, using local filesystem or Amazon S3, with pluggable "media handlers". — [tinode/chat](https://github.com/tinode/chat)

### Inferences
- **Upload flow.** Upload through a separate endpoint, which returns an attachment ID referenced in the message.
- **Dedup and keys.** Key blobs by SHA-256 for dedup.
- **Storage interface.** Use a `BlobStore` interface with local-fs and S3 implementations, where S3 means MinIO-compatible storage, presigned GET URLs and a short TTL.
- **Thumbnails** are generated asynchronously by a job queue.
- **Virus scanning** can be an optional ClamAV hook.
- **Access checks.** Serve files through an auth-checking handler, or presigned URLs, so channel membership is enforced.

### Gaps
- No primary sources were fetched on Mattermost, Zulip or Matrix media handling: Matrix authenticated media (MSC3916), thumbnails, Zulip's `LOCAL_UPLOADS_DIR` vs S3 backend, or Mattermost's S3 settings and file-preview generation.

## Scaling and deployment: single node first, horizontal scaling, pub/sub, presence

### Takeaway
Every large system ended up with consistent-hash routing of a stateful in-memory owner per channel or guild, plus a gateway tier holding client sockets. Self-hostable systems (Zulip, Mattermost, Campfire) target a single box first: Campfire runs Rails on SQLite on one machine. Mattermost clusters stateless app nodes that share a DB and file store, with gossip on port 8074. Presence is consistently called out as expensive and is treated as best-effort and rebuildable.

### Cited Findings
- **Slack.** Channels are consistent-hashed to channel servers (about 16M per host) and users to presence servers. Gateways are per region and drain to the nearest healthy region on failure. Delivery spikes at the top of each hour because of reminders, scheduled messages and calendar events. — [Slack: Real-time messaging](https://slack.engineering/real-time-messaging/)
- **Slack Flannel** is an application-level edge cache at PoPs. It keeps a WebSocket to the main region to consume events. Users on the same team and region are consistent-hashed to the same instance. It serves reconnect storms from cache: about 4M simultaneous connections at peak and 600k client queries per second. — [Slack: Flannel](https://slack.engineering/flannel-an-application-level-edge-cache-to-make-slack-scale/)
- **Discord.** The hash ring lookup was moved to FastGlobal (shared read-only heap, about 0.3 µs per read vs about 7 µs for ETS). Total ring lookup time fell from 17.5 s to about 750 ms. — [Discord Elixir post](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)
- **Discord storage.** The Cassandra messages cluster grew from 12 nodes (2017) to 177 nodes (early 2022). It suffered from JVM GC pauses, compaction backlog and a "gossip dance" of manual compaction. Discord migrated to ScyllaDB in May 2022, ending at 72 nodes with 9 TB per node. Historical fetch p99 went from 40–125 ms to 15 ms, insert p99 from 5–70 ms to 5 ms. — [Discord storage post](https://discord.com/blog/how-discord-stores-trillions-of-messages)
- **Discord migration and data services.**
  - **Migrator:** rewritten in Rust in an afternoon, cutting the estimate from 3 months to 9 days. It ran at 3.2M messages/s and stalled at 99.9999% on tombstone-heavy token ranges.
  - **Data services:** Rust gRPC services sit between the API and the DB, with roughly one endpoint per query and no business logic. They coalesce requests for the same row and route by consistent hash on channel ID. — [Discord storage post](https://discord.com/blog/how-discord-stores-trillions-of-messages)
- **Discord presence.** When a user comes online, the guild publishes a presence update to all connected sessions, which was a key fanout cost in large guilds. Presence services were later able to crash and rebuild within minutes without affecting sessions. — [Discord Elixir post](https://discord.com/blog/how-discord-scaled-elixir-to-5-000-000-concurrent-users)
- **Zulip.** Django processes publish to RabbitMQ (`notify_tornado`). Tornado holds the queues in memory and persists them on restart. The realm is passed for sharding. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Mattermost HA.**
  - **Gossip:** nodes use a gossip protocol on port 8074 (TCP and UDP), configured via `ClusterSettings` (`GossipPort`, `ClusterName`, `UseIpAddress`, `OverrideHostname`).
  - **Exposure:** 8065 (HTTP/WebSocket), 8067 (metrics) and 8074 stay internal behind the proxy.
  - **Kernel tuning:** kernel limits for WebSocket connections must be raised on each server. — [Mattermost HA configuration settings](https://docs.mattermost.com/configure/high-availability-configuration-settings.html); [Mattermost network ports](https://docs.mattermost.com/deployment-guide/server/prepare-network); [Mattermost HA deployment](https://docs.mattermost.com/administration-guide/scale/high-availability-cluster-based-deployment.html)
- **Tinode** offers sharded clustering with failover and supports MySQL/MariaDB, PostgreSQL, MongoDB and RethinkDB. RethinkDB is deprecated and slated for removal in 2027. — [tinode/chat](https://github.com/tinode/chat)
- **Campfire (ONCE)** is a Rails app storing data in SQLite, so it needs persistent storage. It was open-sourced under MIT. Forks swap in Postgres or AnyCable. — [Railway Campfire template](https://railway.com/deploy/campfire--campfire); [Sabha fork](https://github.gg22.workers.dev/sabha-co/sabha); [base-14/ember fork](https://github.com/base-14/ember). These are secondary sources; confirm against upstream `basecamp/once-campfire`.

### Inferences
- **Phase 1, single node.** One Go binary with an in-process hub (goroutine per connection, channel-based fan-out), SQLite (WAL) or Postgres, and local disk storage. Campfire shows one box is enough for most teams.
- **Phase 2, multiple nodes.** Stateless app nodes plus a pub/sub bus for events: Postgres LISTEN/NOTIFY (8000-byte payload limit [prior knowledge], so send IDs not bodies), NATS (Go-native, embeddable) or Redis. Every node subscribes, and each node delivers to its locally connected clients. This is essentially Mattermost's cluster broadcast design.
- **Phase 3, only if needed.** Slack/Discord-style consistent-hash ownership of channels.
- **Presence.** Keep presence in memory only. Push it only for users the client is viewing (Slack), or with coarse debouncing. Make it rebuildable from live connections after a crash (Discord).
- **Reconnect storms.** Add a reconnect jitter/backoff policy plus server-side admission control: a semaphore, as in Discord's `ets.update_counter`.

### Gaps
- No primary source was fetched for Zulip presence cost or Zulip's Tornado sharding (`tornado_sharding` by realm or user ID [prior knowledge]).
- No primary source on Mattermost's Redis cache option, cluster message types, or whether Bleve works in HA.
- Rocket.Chat microservices (Moleculer + NATS [prior knowledge]) and Synapse workers (Redis replication [prior knowledge]) weren't researched.
- IRC was not researched.

## Client API styles and versioning

### Takeaway
Zulip's integer `API_FEATURE_LEVEL` is the cleanest versioning model for a multi-client server: it is bumped on every API change, and clients branch on it. `client_capabilities` flags at registration let old clients keep receiving old event formats. Tinode shows JSON/WebSocket and protobuf/gRPC side by side.

### Cited Findings
- **Zulip feature levels.** Any new event or field requires documenting the change in the `GET /events` docs and bumping `API_FEATURE_LEVEL`. Breaking changes are gated by `client_capabilities`, so old clients get the old format. Event schemas are defined once in `event_schema.py` and drive both the tests and the OpenAPI docs. Events queued before an upgrade are translated by `from_dict`. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Tinode** speaks JSON over WebSocket or long poll, or protobuf v3 over gRPC. Server is GPL-3.0, clients Apache-2.0. — [tinode/chat](https://github.com/tinode/chat)
- **Matrix** versions endpoints by path (`/v3/sync` → `/v4/sync`) and uses unstable prefixes while MSCs are in draft. — [MSC4186](https://github.com/matrix-org/matrix-spec-proposals/blob/erikj/sss/proposals/4186-simplified-sliding-sync.md)

### Inferences
- **API style.** Use REST + JSON for commands and queries, and a single event stream (WebSocket with long-poll fallback) for push.
- **Single schema source.** Define event types in one schema (OpenAPI/JSON Schema, or protobuf generating JSON), as Zulip does with `event_schema.py`, so terminal, desktop and web clients share codegen.
- **Versioning.** Expose `feature_level` in an unauthenticated `/server_settings`-style endpoint.
- **Avoid GraphQL and DDP.** They add little for a chat event stream. DDP ties you to Meteor.

### Gaps
- Rocket.Chat DDP/REST details and Mattermost API v4 versioning weren't fetched.

## Offline-first and multi-device sync

### Takeaway
Clients cache state and resume from a token. When the token expires, they do a full re-sync. Two sources show the same lesson: for large teams, boot must be lazy rather than a full snapshot. Slack's Flannel cut boot payload 7x–44x, and Matrix sliding sync uses windowed room lists.

### Cited Findings
- **Slack rtm.start → Flannel.**
  - **The problem:** `rtm.start` sent the full team snapshot (users, channels, members, messages). For large teams that meant slow connects, high client memory, expensive reconnects and reconnect storms. Slack notes that load-everything boot is fine for small teams.
  - **What Flannel does:** returns a slimmed boot payload and lets clients lazy-load users and channels through query APIs (for example the Quick Switcher queries as you type). It also pre-pushes data clients will likely need, such as the user object of someone just mentioned.
  - **Result:** boot payload cut 7x for a 1.5k-user team and 44x for a 32k-user team. — [Slack: Flannel](https://slack.engineering/flannel-an-application-level-edge-cache-to-make-slack-scale/)
- **Zulip.** On queue expiry (10 min idle by default) the client reloads its full state. Message history isn't part of the state: it is fetched lazily, and events for unloaded messages are ignored. — [Zulip events system](https://zulip.readthedocs.io/en/latest/subsystems/events-system.html)
- **Matrix sliding sync.** Per-connection state lets the server send only changed rooms since the last `pos`. Omitted fields mean "unchanged". `M_UNKNOWN_POS` forces a client restart. — [MSC4186](https://github.com/matrix-org/matrix-spec-proposals/blob/erikj/sss/proposals/4186-simplified-sliding-sync.md)

### Inferences
- **Two-tier resume for clients:**
  - **Fast path:** resume the event queue by (`queue_id`, `last_event_id`).
  - **Medium path:** queue expired, so re-register. For each cached channel, fetch messages after the cached max ID, with a cap; if the gap is too big, drop that channel's cache. Then reconcile edits and deletes via an `updated_since` cursor or a per-channel change sequence.
- **Persist the outbox.** Desktop and terminal clients can keep a local SQLite cache keyed by server message ID, and persist unsent messages with `local_id` so retries after a restart are idempotent.

### Gaps
- No sources fetched on Zulip mobile's offline caching, Matrix client-side caching (matrix-rust-sdk event cache), or Mattermost mobile.

## Existing Go chat servers and libraries; system status changes

### Takeaway
- **Dendrite** (Go Matrix homeserver) is in maintenance mode: security fixes only. It moved to `element-hq/dendrite` in late 2024, and the Matrix.org Foundation doesn't fund it.
- **Tinode** (Go, GPL-3.0 server) is a live, feature-complete "beta-quality" option supporting MySQL/Postgres/MongoDB.
- **Mattermost** (Go) is the most production-proven Go reference [prior knowledge: AGPL-3.0/source-available mix with an MIT-licensed compiled binary option; verify].

### Cited Findings
- **Dendrite.** The README says maintenance mode with only security fixes (for example room version 12 support). Missing MSCs limit Element X compatibility. The project moved to `element-hq/dendrite` in late 2024, and the Foundation said it would not actively fund Synapse or Dendrite development. — [Dendrite README mirror](https://github.amrom.workers.dev/skaschimer/dendrite/blob/main/README.md); [Matrix.org "the future of synapse and dendrite" (mirror)](https://v2-c0k.pages.dev/news/the-future-of-synapse-and-dendrite). Both are mirrors; verify at github.com/element-hq/dendrite and matrix.org/blog.
- **Element and Dendrite.** A Hacker News comment (around Dec 2025) claims Element has invested little in Dendrite. This is anecdotal. — [HN comment mirror](https://sveltekit-hacker-news-pwa.vercel.app/item/46109326)
- **Tinode.** Server GPL-3.0, clients Apache-2.0. Supports MySQL/MariaDB/Percona, PostgreSQL, MongoDB, and RethinkDB (deprecated, removal planned in 2027). Transports: WebSocket/long-poll/gRPC. Sharded clustering. Local or S3 storage. Self-described "beta-quality". About 13.5k stars and 4,253 commits. Federation and E2EE are planned. — [tinode/chat](https://github.com/tinode/chat)
- **Campfire.** MIT-licensed after the ONCE product was open-sourced. Rails + SQLite. — [Railway template](https://railway.com/deploy/campfire--campfire); [base-14/ember](https://github.com/base-14/ember) (secondary).
- **Discord storage timeline.** Cassandra (2017) → ScyllaDB for all other DBs by 2020 → messages on ScyllaDB in May 2022. The Read States service moved from Go to Rust in May 2019. — [Discord storage](https://discord.com/blog/how-discord-stores-trillions-of-messages); [Discord Go→Rust](https://discord.com/blog/why-discord-is-switching-from-go-to-rust)

### Inferences
- **Licences.** GPL/AGPL code (Tinode, Mattermost server [prior knowledge], Dendrite AGPL-3.0 since the Element move [prior knowledge], Zulip Apache-2.0 [prior knowledge]) should be studied for design, not copied, if the new server wants a permissive licence.
- **Permissive Go building blocks** [prior knowledge, verify]: `nhooyr.io/websocket` (now `github.com/coder/websocket`), `gorilla/websocket`, NATS server (Apache-2.0, embeddable), Bleve (Apache-2.0), `modernc.org/sqlite` (pure Go) or `mattn/go-sqlite3`, `pgx`.
- **Rust Matrix servers.** Conduit → conduwuit → Tuwunel (Rust, RocksDB-embedded) show a single-binary embedded-KV approach to a homeserver. I didn't verify current status this session.

### Gaps
- Not verified this session:
  - Mattermost server's current licence wording.
  - conduwuit's archival and Tuwunel succession.
  - Synapse's licence change to AGPL (2023).
  - Rocket.Chat's licence and microservices status.
  - IRC server design (ircd-hybrid/InspIRCd/Ergo; Ergo is a Go IRCv3 server [prior knowledge]).
  - Zulip presence write-up.
- The Mattermost HA deployment page fetch returned empty content. Only search snippets were used.
