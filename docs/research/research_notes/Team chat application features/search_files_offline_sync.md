# Search, File Storage, and Client Offline Sync / Send Pipeline (primary-source pass, Nov 2026)

Scope: what a small self-hostable Go chat server (single binary, SQLite or PostgreSQL) can take from Zulip, Mattermost, Rocket.Chat, Synapse/Matrix and Campfire. Items marked **[UNVERIFIED]** come from background knowledge and were not confirmed against a primary source in this pass.

## 1. Message search

### Takeaway
Every comparable product with a small footprint uses the database's built-in full-text search: Zulip (Postgres FTS), Synapse (Postgres tsvector / SQLite FTS), Campfire (SQLite FTS5). Mattermost deprecated its embedded Bleve engine in v11.0 and retired it in v11.4 (Feb 2026), and recommends database search below about 2–3M posts and Elasticsearch/OpenSearch above that. CJK text is the weak spot everywhere: Zulip uses PGroonga, Mattermost uses per-language ES analyzer plugins, and SQLite offers the trigram tokenizer. For a Go single binary, the evidence favours SQLite FTS5 or Postgres tsvector behind a search interface, with permission filtering done in SQL. An external engine should be an optional later backend.

### Cited Findings
**Zulip**
- Uses PostgreSQL built-in full-text search with "a custom set of English stop words". Indexing is deferred: "the full-text search index is updated for newly sent messages in the background, after the message has been delivered", by the `process_fts_updates` script that usually runs on the DB server. Only English is supported by default — [Zulip full-text search docs](https://zulip.readthedocs.io/en/latest/subsystems/full-text-search.html)
- PGroonga is an experimental option. It supports "all languages simultaneously, including Japanese and Chinese", and Zulip expects to make it the always-on backend. Enabling it needs `USING_PGROONGA = True` and `manage.py migrate pgroonga`. The migration can take a long time and users cannot send messages until it finishes — [Zulip full-text search docs](https://zulip.readthedocs.io/en/latest/subsystems/full-text-search.html)
- That page publishes no performance or index-size numbers, and it defers the list of operators to the in-app "Search filters" help — [Zulip full-text search docs](https://zulip.readthedocs.io/en/latest/subsystems/full-text-search.html)

**Mattermost**
- "Core database search is intended for deployments under roughly 2–3 million posts. Above 3 million posts, Elasticsearch or OpenSearch is required." — [Mattermost environment configuration settings](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)
- ES/OpenSearch settings:
  - `Backend` is `elasticsearch` or `opensearch`. `EnableIndexing`, `EnableSearching` and `EnableAutocomplete` are separate toggles.
  - `LiveIndexingBatchSize` defaults to 1, so posts are indexed synchronously; higher values add a delay before new posts are searchable.
  - `BatchSize` (bulk reindex) defaults to 10000. `AggregatePostsAfterDays` defaults to 365.
  - `EnableSearchPublicChannelsWithoutMembership` defaults to false, so search is membership-scoped by default.
  - `EnableCJKAnalyzers` (v11.6+) uses the `analysis-nori`, `analysis-kuromoji` and `analysis-smartcn` plugins and requires a purge and rebuild.
  - Source: [Mattermost environment configuration settings](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)
- File content search: `FileSettings.ExtractContent` (default true) extracts text from PDF, DOCX and ODT, and optional tools add more formats. `ArchiveRecursion` (default false) searches inside ZIP files and adds load — [Mattermost environment configuration settings](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html)
- Bleve was deprecated from v11.0 — [Mattermost deprecated configuration settings](https://docs.mattermost.com/administration-guide/configure/deprecated-configuration-settings.html). It was retired in Server v11.4 (February 2026), and "If Bleve is enabled, search will not work until DisableDatabaseSearch is set to false" — [Mattermost removed and deprecated features](https://docs.mattermost.com/product-overview/deprecated-features.html). The forum announcement cites stability and resource focus as the reasons — [Mattermost forum: Transitioning from Bleve](https://forum.mattermost.com/t/transitioning-from-bleve-search-in-mattermost-v11/22982). A community article describes having to restore Japanese search on Postgres after v11 because Bleve had been handling CJK for many installations — [Zenn: mm11 postgres fulltext](https://zenn.dev/smikitky/articles/mm11-postgres-fulltext)

**Synapse (Matrix)**
- Uses an `event_search` table. On Postgres it has a `vector` tsvector column with GIN or GiST index handling; on SQLite it uses an FTS virtual table queried with `MATCH`. Background updates build and reindex it — [Synapse search.py (mirror)](https://git.hackliberty.org/Matrix-Mirrors/synapse-product/raw/commit/ecd254bc4966c0560fcb65620fe784134484c020/synapse/storage/search.py)
- Since around Synapse 1.71 / issue #11635, both backends share one syntax: quoted phrases, AND, OR, `-` negation and stemming. On SQLite the query is parsed and rewritten into FTS syntax. Postgres 10 falls back to `phraseto_tsquery`. Null bytes are replaced with spaces before indexing. The issue also notes that the language must be known at index time, or a separate index per language is needed — [synapse#11635](https://github.com/matrix-org/synapse/issues/11635)
- Whether the SQLite path uses FTS3 or FTS4 was not confirmed. The source suggests the fts3/fts4 family, not FTS5.

**Campfire (ONCE, open source)**
- `Message::Searchable` keeps a SQLite FTS5 table, `message_search_index`, in sync through model callbacks. `match_terms` wraps each word in double quotes so that AND, OR and NOT are treated as plain words.
- `search_reachable(user, query)` takes up to 1,000 of the newest matches and keeps those in rooms the user belongs to. If too few remain, it pages older matches by FTS rowid so SQLite walks the index newest-first instead of sorting every match. This is permission filtering after the search, with a probe limit.
- Source: [once-campfire searchable.rb](https://raw.githubusercontent.com/basecamp/once-campfire/main/app/models/message/searchable.rb); secondary summary at [DeepWiki: Campfire search](https://deepwiki.com/basecamp/once-campfire/5.5-search). A fork (base-14/ember) replaces this with Postgres tsvector and `websearch_to_tsquery` — [base-14/ember](https://github.com/base-14/ember)

**Rocket.Chat**
- **[UNVERIFIED]** Message search uses a MongoDB `$text` index on `msg` by default, with optional search providers. No primary source was fetched in this pass.

**SQLite FTS5 mechanics** (all from [sqlite.org/fts5.html](https://www.sqlite.org/fts5.html))
- Tokenizers:
  - `unicode61` is the default. Letters, numbers and Co characters are tokens and everything else is a separator. Diacritics are removed by default.
  - `ascii`.
  - `porter` is a stemming wrapper for English only.
  - `trigram` indexes every 3-character sequence. This gives substring matching and indexed `LIKE`/`GLOB`, but "Substrings consisting of fewer than 3 unicode characters do not match any rows".
- External content tables (`content='t1', content_rowid='a'`) are kept in sync with documented INSERT/DELETE/UPDATE triggers. Existing rows need `INSERT INTO fts_idx(fts_idx) VALUES('rebuild')`. Contentless tables with `contentless_delete=1` (SQLite 3.43.0+) support DELETE and INSERT OR REPLACE.
- `bm25()` returns lower values for better matches (k1=1.2, b=0.75) and takes per-column weights. `highlight()` and `snippet()` are built in (snippet is capped at 64 tokens). `prefix='2 3'` builds prefix indexes.
- **Index size numbers** on about 1636 MiB of email: `detail=full` 743 MiB, `detail=column` 340 MiB, `detail=none` 134 MiB. `column` loses phrase and NEAR queries; `none` also loses column filters.
- CJK: the page does not discuss CJK. Inference: `unicode61` treats an unbroken run of CJK characters as one token, so word search fails, and `trigram` cannot match 1–2 character words, which are common in Chinese and Japanese.

**Go engines**
- **[UNVERIFIED]** Bleve (blevesearch.com) is pure Go with CJK analyzers. Tantivy is reachable only through cgo/FFI bindings. Meilisearch would be an HTTP sidecar. None were fetched. Mattermost's retirement of Bleve for "stability" is the only primary data point on Bleve in production.

### Inferences
- Recommended design: a `SearchBackend` interface with two first-party implementations.
  - SQLite: an FTS5 external-content table with `unicode61 remove_diacritics 2` for words, optionally a second trigram table for CJK and substring queries.
  - Postgres: a `tsvector` column with a GIN index and `websearch_to_tsquery`, with `pg_bigm` or PGroonga as an opt-in for CJK.
  - Bleve, Tantivy or Meilisearch only as optional external adapters later.
- Permission-aware search: apply the membership filter inside the SQL query, for example `JOIN memberships ON channel_id ... WHERE user_id=?`. This is preferable to Campfire's approach of filtering after a 1,000-row probe, which can miss results for users in a few rooms of a large server. Mattermost's default (no public-channel search without membership) is a reasonable default.
- Operators (`from:`, `in:`, `has:link/file`, `before:`, `after:`, `is:pinned`): parse them in Go into structured SQL predicates on indexed columns (sender_id, channel_id, created_at, has_attachment flags), and send only the free-text remainder to FTS. Quote user terms the way Campfire does so that stray FTS syntax cannot cause errors.
- Index asynchronously after the message commits, as Zulip does, or in the same transaction for SQLite simplicity. Indexing inside the transaction keeps search consistent but adds write latency.

### Gaps
- No published search latency or index-size benchmarks for Zulip, Synapse or Mattermost database search; only the SQLite FTS5 email sizes above.
- The Rocket.Chat search implementation and the Bleve, Tantivy and Meilisearch details were not verified from primary sources.
- The exact operator list for Zulip and Mattermost was not fetched; both are documented in their user help.

## 2. File storage

### Takeaway
All four products support a local-disk driver plus S3-compatible storage behind one setting, and each warns that local disk does not scale beyond one node. Synapse is the best source for the hard parts. It pre-computes thumbnail sizes, caps the image pixels it will thumbnail, retains remote and local media for configurable periods, and requires an explicit IP blacklist before URL previews will run, which guards against SSRF. Matrix 1.11 (June 2024) moved media downloads behind authentication (MSC3916).

### Cited Findings
**Mattermost** (all from [Mattermost environment configuration settings](https://docs.mattermost.com/administration-guide/configure/environment-configuration-settings.html))
- `FileSettings.DriverName` is `local` (default), `amazons3` or `azureblob`, and a restart is needed after changing it.
- `Directory` defaults to `./data/`. `MaxFileSize` defaults to 104857600 bytes (100 MiB), and a reverse proxy's limit (nginx `client_max_body_size`) must be raised to match.
- S3 settings: `AmazonS3Endpoint` (works with S3-compatible services), `AmazonS3SSL` defaults to true, SigV4 by default with `AmazonS3SignV2=false`, `AmazonS3SSE` (Enterprise only), `AmazonS3StorageClass`, `AmazonS3RequestTimeoutMilliseconds` defaults to 30000, `AmazonS3UploadPartSizeBytes` minimum and default 5 MiB.

**Zulip** (all from [Zulip upload backends](https://zulip.readthedocs.io/en/latest/production/upload-backends.html))
- Local storage is the default and "doesn't work with multiple Zulip servers and doesn't scale". The S3 backend uses separate buckets for auth-required uploads and world-readable avatars, and the uploads bucket "should not be world-readable".
- nginx keeps a local disk cache of S3-backed uploads (`s3_disk_cache_size` 200MB, `s3_cache_inactive_time` 30 days).
- `MAX_FILE_UPLOAD_SIZE=0` disables uploads. Migration is done with `manage.py transfer_uploads_to_s3`. Chunked uploads go through `tusd`.
- **[UNVERIFIED]** Zulip serves files after an auth check through nginx `X-Accel-Redirect`, and proxies external images through camo/go-camo. The subsystem page that would confirm this returned 404.

**Rocket.Chat**
- Storage types are GridFS (default), AmazonS3, Google Cloud Storage, WebDAV and FileSystem. "GridFS is not recommended for production environments due to the high load it places on the database". FileSystem is recommended only for single-instance deployments. S3 uses SigV4 by default. Files uploaded before a storage-type change are not available after it — [Rocket.Chat file upload docs](https://docs.rocket.chat/file-upload); [Rocket.Chat file upload recommendations](https://docs.rocket.chat/use-rocket.chat/workspace-administration/settings/file-upload/recommendations-for-file-upload)

**Synapse media repository** (all from [Synapse config manual](https://element-hq.github.io/synapse/latest/usage/configuration/config_documentation.html))
- Storage and upload limits:
  - `media_store_path` defaults to `media_store`. `media_storage_providers` adds pluggable backends (for example S3) with `store_local`, `store_remote` and `store_synchronous` flags.
  - `max_upload_size` defaults to 50M. `media_upload_limits` sets per-user quotas over a time period.
  - `max_pending_media_uploads` defaults to 5 (an async create-then-upload flow). `unused_expiration_time` defaults to 24h.
- Thumbnails:
  - `max_image_pixels` defaults to 32M; larger images are not thumbnailed, which guards against decompression bombs.
  - `thumbnail_sizes` defaults are 32×32 crop, 96×96 crop, 320×240 scale, 640×480 scale and 800×600 scale, precalculated on upload.
  - `dynamic_thumbnails` defaults to false.
- Retention and remote media:
  - `media_retention.local_media_lifetime` and `remote_media_lifetime` default to null (never purge); the example values are 90d and 14d. Quarantined media is never purged.
  - Remote media downloads are rate-limited per IP (`remote_media_download_burst_count` 500MiB). `prevent_media_downloads_from` blocks listed domains.
- URL previews (SSRF):
  - `url_preview_enabled` defaults to false. If it is enabled, `url_preview_ip_range_blacklist` must be set because there is no default list.
  - The recommended list covers loopback, RFC1918, CGNAT 100.64/10, link-local 169.254/16, documentation, benchmark and multicast ranges, plus IPv6 ::1, fe80::/10, fc00::/7, ff00::/8 and fec0::/10. `0.0.0.0` and `::` are always blocked.
  - `url_preview_ip_range_whitelist` holds exceptions. `url_preview_url_blacklist` "is a usability feature, not a security one".
  - `max_spider_size` defaults to 10M. `url_preview_accept_language` and oEmbed provider lists are configurable.
- `enable_authenticated_media` defaults to true since Synapse 1.120.

**Matrix authenticated media (MSC3916)**
- Matrix 1.11 (mid-June 2024) implements MSC3916, requiring authentication to fetch media. matrix.org froze unauthenticated media on **4 September 2024**. Media uploaded before the freeze stays available on both old and new endpoints; later media is available only through authenticated endpoints. A stated downside is that pasted media URLs no longer work outside a room — [Matrix.org: Sunsetting unauthenticated media](https://matrix.org/blog/2024/06/26/sunsetting-unauthenticated-media/)
- In the spec, the `/_matrix/media/v3/` download, thumbnail, preview_url and config endpoints are marked deprecated in favour of `/_matrix/client/v1/media/*`. `POST /_matrix/media/v3/upload` is not deprecated — [Matrix client-server spec](https://spec.matrix.org/latest/client-server-api/)
- Lessons the spec authors drew: the MSC did not specify guest access, and alternatives were not documented — [Travis Ralston, Matrix Conf 2024 slides](https://conference.matrix.org/documents/talk_slides/LAB4%202024-09-21%2010_45%20Travis%20Ralston%20-%20Authenticated%20Media%20&%20How%20to%20ship%20spec%20features.pdf). A related proposal, MSC4097, covers redirect-with-auth to a CDN — [MSC4097](https://git.sudo.is/matrix/matrix-doc/src/branch/travis/msc/media-redirect-auth-cdn/proposals/4097-media-redirect-with-auth.md)

### Inferences
- Go design: a `BlobStore` interface (Put, Get, Stat, Delete, optional PresignGet) with `local` (content-addressed directory) and `s3` drivers, for example using minio-go or aws-sdk-go-v2. Changing the driver needs a migration command, not just a config flip; both Rocket.Chat and Zulip warn about this.
- Serve media only through an authenticated endpoint that checks channel membership, following Matrix's post-2024 position. With S3, either stream through the server or redirect to a short-lived presigned URL; the MSC4097 discussion covers the CDN case. Keep avatars and custom emoji public, as Zulip does with its separate public bucket.
- Thumbnails: precompute a few fixed sizes on upload as Synapse does, and set a pixel cap before decoding. Pure-Go `image` plus `golang.org/x/image` avoids cgo; libvips through govips is faster but needs cgo.
- Link unfurling: a dedicated HTTP client whose dialer `Control` hook rejects resolved IPs in a deny-list like Synapse's. Checking at dial time catches DNS rebinding and redirects. Also cap the bytes read (10 MB as in Synapse), set timeouts, and fetch asynchronously after send, the way Zulip's `embed_links` queue re-renders the message — [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html).
- Content type: sniff with `http.DetectContentType` and do not trust the client's MIME type. Serve user files with `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff` unless they are allow-listed inline image or video types (an inference from general practice, not from a fetched source).

### Gaps
- Virus-scanning hooks were not verified. **[UNVERIFIED]** Matrix has a separate `matrix-content-scanner` project, and Mattermost relies on plugins.
- Zulip's thumbnailing (pyvips, formats) and file-serving internals were not retrieved because the page returned 404.
- No primary source was found on how Mattermost generates image previews.

## 3. Client offline sync and send pipeline

### Takeaway
The common pattern has five parts:
1. The client generates an ID per send (Matrix `txnId`, scoped per device and endpoint; Zulip `queue_id` + `local_id`).
2. The client shows the message immediately as a local echo, ordered as if it were the newest message.
3. The server dedupes retries by that ID and echoes it back in the event stream so the client can swap the echo for the real message.
4. A persistent per-room ordered outbox stops on a hard failure ("wedged") and waits for the user to retry or discard.
5. Edits, reactions and redactions on unsent messages are applied locally, or chained as dependent requests.

### Cited Findings
**Matrix transaction IDs**
- "The scope of a transaction ID is for a single device, and a single HTTP endpoint." On a retransmission with the same txnId, "the homeserver should return the same HTTP response code and content as the original request". Clients should use v4 UUIDs or a timestamp concatenation. Before v1.7 the scope was "client sessions" — [Matrix client-server spec, Transaction identifiers](https://spec.matrix.org/latest/client-server-api/)
- How long servers must remember txnIds was not found in the portion read.

**Zulip local echo**
- A temporary ID is the highest seen ID + 0.01 (`local_message.get_next_id_float`). "The use of a floating point value is critical, because it means the message should sort correctly." `queue_id` identifies the client (for example a browser tab) and `local_id` is unique within it. The server adds `local_message_id` to the `message` event so the sender recognises its own message. The client updates the echoed message in place (ID, timestamp) in `process_from_server`, and the HTTP 200 may arrive before or after the event.
- Messages whose Markdown only the backend can render are not echoed. Content edits are also echoed locally.
- Source: [Zulip sending messages](https://zulip.readthedocs.io/en/latest/subsystems/sending-messages.html)
- That page does not cover failure, retry UI or dedupe guarantees.

**matrix-rust-sdk send queue** (used by Element X; all from [matrix-sdk send_queue module docs](https://matrix-org.github.io/matrix-rust-sdk/matrix_sdk/send_queue/index.html) and [SendHandle](https://matrix-org.github.io/matrix-rust-sdk/matrix_sdk/send_queue/struct.SendHandle.html))
- Queueing and persistence:
  - Each room has its own ordered `RoomSendQueue`, run by a background task. Unsent requests are persisted and reloaded at startup through `respawn_tasks_for_rooms_with_unsent_requests()`.
  - A `LocalEcho` is shown immediately and `SendHandle` manipulates it (`edit_raw`, `abort`, `unwedge`).
- Failure handling:
  - Errors are retried "a few times", after which the queue disables itself and emits an error.
  - Unrecoverable errors mark the request "wedged", which blocks later requests in that room so ordering is preserved until the user retries or aborts.
  - Global and per-room `set_enabled()` toggles exist, and errors are observable through `subscribe_errors`.
- Edits on unsent messages:
  - If the target is still local, an edit or abort is applied in the local DB. If it is already sent, "it is 'too late'", and a separate edit or redaction event goes out.
  - Dependent requests (one parent, many children) become sendable once the parent completes.
- Media: the file is cached under a temporary local MXC ID. The upload is followed by a dependent `FinishUpload` request that injects the real MXC into the event, and the thumbnail is uploaded first.

**Zulip drafts sync**
- `POST /api/v1/drafts` creates drafts with `type` (""/stream/private), `to` (IDs), `topic`, `content` and `timestamp`, and drafts sync to other clients through `drafts` events. GET, PATCH and DELETE endpoints exist — [Zulip API: create drafts](https://zulip.com/api/create-drafts)
- **[UNVERIFIED]** Draft sync is gated by the user setting `enable_drafts_synchronization`.

**Slack `client_msg_id`**
- Only indirect evidence: method error codes `duplicate_message_not_found` and `duplicate_channel_not_found` refer to `client_msg_id`, which suggests server-side duplicate lookup. This comes from third-party copies of the Slack method docs — [slack_kit chat.postMessage.json (hex.pm)](https://hex.pm/packages/slack_kit/1.0.0-alpha.0/files/priv/docs/methods/chat.postMessage.json). The dedupe window and semantics were not confirmed from Slack docs.

**Synapse search syntax** (relevant to clients that query the server instead of local caches)
- See section 1 — [synapse#11635](https://github.com/matrix-org/synapse/issues/11635)

### Inferences
- Wire protocol for the Go server:
  - Require a client-generated `client_id` (a UUIDv4 or ULID) on every mutating request. Store a unique key on `(device_id, client_id)` in the messages table and return the original response on a duplicate. Using the database constraint gives durable idempotency instead of a time-limited cache.
  - Echo `client_id` in the realtime event so the client can reconcile.
- Client outbox (terminal, desktop and web):
  - A per-channel FIFO in local storage (SQLite for TUI and desktop, IndexedDB for web) with states `pending → sending → sent | failed(retryable) | wedged`.
  - Exponential backoff for network and 5xx errors; a hard 4xx stops the queue for that channel and shows "Retry / Delete".
  - Order echoes by a fractional key above the max known ID, as in Zulip.
- Edits and deletes of pending messages: if the message is not yet sent, rewrite or remove it in the outbox. Otherwise queue a dependent edit or delete keyed to the parent's client_id, as matrix-rust-sdk does.
- Reconnect and gap fill: give the server a monotonically increasing per-server or per-channel sequence and let clients resume with `since=<cursor>`. If the gap exceeds N events, return a `limited=true` flag plus a `prev_batch` cursor, as Matrix sync does, and let the client back-paginate lazily instead of replaying everything. Edits and deletes should arrive as events in the same stream so caches converge.
- Conflicts: last-writer-wins on edits by server sequence, and delete beats edit.
- Drafts: a server-side drafts table keyed by (user, channel, thread) with a timestamp, using last-write-wins as in Zulip's API shape and pushed through events.

### Gaps
- The Matrix spec text on `/sync` `limited`, `prev_batch`, `unsigned.transaction_id` and txnId retention lies beyond the portion fetched. **[UNVERIFIED]** from background knowledge: `limited: true` means the timeline was truncated and the client should paginate backwards from `prev_batch` with `/messages`, and `unsigned.transaction_id` is included only for the sending device.
- The Element X / matrix-rust-sdk event cache (its SQLite store and how it persists linked chunks) was not fetched.
- The Zulip mobile and Slack desktop cache designs were not researched; Slack's internals are not publicly documented.
- No source found for Slack draft sync internals.
