# Storage and runtime

Storage is where Keel's memory budget is won or lost, and where "the ledger is the only truth"
becomes concrete SQL. This page covers the engine → mount → binding model (SQLite by default,
external PostgreSQL mounts optional), the blob layer (chunked in-database plus content-addressed
overflow), admission pooling, the resource budget, and the measured numbers that back them.

## 1. Storage: engine → mount → binding

A deployment declares `[[storage.mounts]]` and points `storage.core_mount` at one of them. The
core mount MUST be a `sqlite` mount; a `postgres` mount is an external provider for non-core
namespaces only and is rejected as core. v1 has two engines:

- **`sqlite` (default, embedded; the only core/kernel backend).** One control DB plus one file per tenant/cell, with `board` and
  `superagent` namespace files. Only the control DB opens at boot; tenant files open lazily behind
  a reference-counted LRU (default 16) with 1–2 connections each. A single process owns the files.
- **`postgres` (external; board/superagent/plugins namespaces only).** A normal PostgreSQL 18 database reached through `dsn_env`; Keel never
  embeds, downloads or starts it.

`board` and `superagent` are namespaces that default to the core mount and may be bound to another
declared mount (`keel storage bind board <mount>`; the binding lives in the core store's
`storage_bindings` table and takes effect on restart). A deployment has
exactly one core mount; tenant directories/files belong to it. There is no cross-mount transaction
and no tenant sharding across mounts. The full layout, identity anchor and migration matrix are in
`docs/STORAGE-MOUNTS.md`; SQLite's multi-file semantics and capability matrix are in
`docs/SQLITE.md`.

### PostgreSQL isolation

The core schema is SQLite-only; a PostgreSQL mount is an external provider for non-core namespaces
(board, superagent, plugins). Those namespaces carry `tenant_id` on every row and composite keys;
the board adapter and the plugin-namespace store apply their own `tenant_isolation` policies
(`internal/pluginstorage/postgres.go:343`). The legacy PostgreSQL core catalog (`internal/store`)
is test-only now and keeps the same policy model — `tenant_id` on every row, row-level security
on by default: `ENABLE` + `FORCE ROW LEVEL SECURITY` with a `tenant_isolation` policy that
compares `tenant_id` with `current_setting('app.tenant_id', true)` and a dedicated non-owner
role (`internal/store/rls.go:327`, `internal/store/rls.go:66`); operator paths opt out with
`app.bypass_rls = 'on'` (`internal/store/rls.go:360`).

`disable_rls = true` on a PostgreSQL mount (in the project/global deployment config) is the explicit
escape hatch for a managed cluster that forbids `CREATE ROLE`; it is never auto-disabled. The
isolation and quota layers around this schema are on [Tenancy](/core/tenancy).

On SQLite there is no RLS; the tenant file is the boundary, every statement still carries
`tenant_id`, and database-enforced guard triggers refuse a row tagged with another tenant. The
per-file LRU and 1–2 connection cap bound page-cache memory (see `docs/SQLITE.md`).

The schema lives in two places for PostgreSQL:

- `internal/store/schema.sql` — the base tables;
- `internal/kernel/schema/0001…0005*.sql` — kernel migrations: fencing, tool-call index,
  external/handoff, pending input, loadout revision. Migrations run at startup, inside a
  transaction with `SET LOCAL statement_timeout=0`; lock waits are bounded by `lock_timeout=30s`
  with automatic retry on `55P03` (`docs/RUNBOOK.md`).

SQLite carries the same logical tables in `internal/store/sqliteadapter` / `internal/kernel/sqlite.go`
migrations with its own ledger; a foreign or newer ledger fails closed. The tenant schema is at
version 35 (`internal/store/sqliteadapter/schema.go:94`): v33 added `assistant_drafts` and four
partial event indexes (`internal/store/sqliteadapter/schema_v33.go:17`), v34 added `usage_ledger`
(`internal/store/sqliteadapter/schema_v34.go:13`), v35 added `sessions.access_mode`
(`internal/store/sqliteadapter/schema_v35.go:8`); the control schema is at v5, adding `mcp_app_audit` (nullable tenant/session, monotonic `audit_id`).

| Table | Purpose | Notable detail |
|---|---|---|
| `tenants` | tenant row + `config jsonb` + `config_revision` | the revision is the change identity; no ETag/mtime semantics on top |
| `sessions` | one row per session; `next_seq` allocates the event sequence | also carries the external marks: `state_owner`, `external_backend`, `external_ref`, `external_status`, `metering` |
| `events` | **the ledger**: `(tenant_id, session_id, seq)` primary key, `kind`, `payload jsonb`, `dedupe_key` | partial unique index `events_dedupe` on `(tenant_id, session_id, dedupe_key)` where not null; partial indexes on `events` for `user.message`/`compaction`/`config.rotated`/`skill.loaded` keep bounded fact queries indexed (`internal/store/sqliteadapter/schema_v33.go:31`) |
| `assistant_drafts` | bounded streaming output chunks (text/thinking/tool), keyed by `(tenant_id, session_id, attempt_id, seq)` | ≤64KiB per chunk, 4MiB per session; recovery evidence only — never read into model context, transcript, checkpoint or SSE replay (`internal/kernel/drafts.go:54`) |
| `checkpoints` | compaction summaries up to `upto_seq` | a projection, never a source of truth |
| `submissions` | request idempotency `(tenant_id, session_id, request_id)` | one submission per retried request |
| `tasks` | durable task rows (submissions/generation/nested tools, structured output) | the durable project state; both engines implement the same state machine |
| `runs` | one run row per session: `status`, `lease_until`, `attempts`, `cursor_seq`, `last_error`, `pending_input`, `read_watermark`, `loadout_*` | PostgreSQL claims with `FOR UPDATE SKIP LOCKED`; SQLite uses one `BEGIN IMMEDIATE` transaction per file |
| `blobs` / `blob_chunks` / `blob_refs` | blob metadata + 64KiB chunk rows + refcount keyed by the owning event | `UNIQUE (tenant_id, sha256)` dedupes uploads; PostgreSQL keeps compressed bytes out of TOAST, SQLite uses ordinary blob columns |
| `resource_blobs` | identity-document blob refs (`bots.avatar`, `projects.logo`) | one row per `(tenant_id, resource_type, resource_id)`; the sweeper excludes a named blob even when its `expires_at` is past |
| `usage_ledger` | one row per provider request, keyed by the runner-generated `request_id` | **no price columns** by design; `unaccounted` rows are upgraded in place when usage is recovered |
| `mcp_oauth_pending` / `mcp_oauth_credentials` | MCP OAuth state machine and encrypted credentials | AES-256-GCM with AAD = tenant+server |
| `model_settings` / `model_settings_history` / `tenant_secrets` | tenant model document + secret storage | secrets are encrypted; only references appear in configuration |
| `groups` / `session_placement` | placement containers and each session's lease (`epoch` + `lease_until`) | run slots are counted from `runs` per group and the tenant quota across groups, so two workers cannot oversell a group (`internal/store/schema.sql:1499`, `internal/store/schema.sql:1540`) |
| `file_manifest` / `session_snapshot` | the file plugin's path → hash projection and the tree hash recorded per event seq | both are projections: `fs.write` commits before the manifest changes, and a fork/snapshot materializes the prefix from the tree (`internal/store/schema.sql:1460`, `internal/store/schema.sql:1476`) |
| `task_cards` / `task_events` | the task panel's card rows and their event stream | a card is UI memory; a durable `tasks` row is scheduling bookkeeping (`internal/store/schema.sql:1284`, `internal/store/schema.sql:1321`) |
| `plugins` / `plugin_audit` | installed plugin inventory and its append-only audit | process-level on purpose: plugin enablement is not a tenant fact, so the tenant role gets no grant (`internal/store/schema.sql:1001`, `internal/store/schema.sql:1026`) |
| `notifications` | per-tenant notification rows | `push_attempted_at` is the compare-and-set that makes "push once" survive restarts (`internal/store/schema.sql:1384`) |

Two store behaviours matter for the runtime:

- **Wake on append.** On the SQLite core, each append to a tenant file's `events` table fires the
  liustack cdc trigger in the same transaction; the store's per-tenant watcher follows the queue
  (`cdc.Watch("events")` + `queue.Follow`, `internal/store/cdc_watch.go:446`), and routes each
  change by `(tenant_id, session_id, seq)` into a capacity-1 coalescing wake per session.
  `cdc.ErrChangesLost` / `queue.ErrGap` wake the whole tenant coarsely; subscribers re-read the
  log after their cursor (`internal/store/cdc_watch.go:25`, `internal/store/cdc_watch.go:26`). The fallback scan is 30s on SQLite
  (`internal/httpapi/server.go:1301`) and the heartbeat 15s (`internal/httpapi/server.go:1292`).
  A crashed process's orphaned watches are cleaned at `Store.Open` under the
  `<tenant-file>.cdc.lock` sidecar flock (`internal/store/cdc_orphan.go:33`,
  `internal/store/sqlite_open.go:75`). Identity SSE uses a per-tenant `PRAGMA data_version`
  probe (`internal/store/tenant_watch.go:7`) instead. A PostgreSQL `AFTER INSERT` trigger
  (`pg_notify`, `internal/store/schema.sql:503`) and the hub LISTEN path exist for a PostgreSQL
  store; production serving binds only SQLite and the hub refuses the LISTEN listener there
  (`internal/httpapi/hub.go:216`).
- **Readiness is schema-deep and split from liveness.** `GET /v1/ready` pings the core mount
  (the SQLite control file) *and* checks the running schema (kernel
  migrations 0001/0003/0004/0005 columns, external session marks, handoff tables); the ping and
  one merged catalog query run concurrently, so the cost is the slowest probe rather than their
  sum (`internal/store/ready.go:303`). An old database missing any of them answers 503 instead of
  pretending to be ready (`docs/RUNBOOK.md`). `GET /v1/live` is the liveness probe: it answers
  200 without touching the store, so a slow or unavailable database cannot make a container
  restart. A successful readiness result is reused for 1.5s and a failure for at most 0.2s,
  with one in-flight probe shared by concurrent requests (`internal/httpapi/ready.go:44`).

### Bounded memory for decades-long sessions

When a usable anchored checkpoint exists, a run does not grow with the total event-log size: it
reads only that checkpoint summary plus the `kept_from_seq..` tail, streamed page by page
(`internal/agent/stream.go:5`, `internal/agent/stream.go:379`). The run never materialises the raw
event log as a `[]store.Event`; raw pages are released after decoding (`internal/agent/stream.go:444`).
Decoded messages remain resident as the model context: the kept tail with a checkpoint, or — when
the checkpoint is missing, corrupt or unread-unsafe, failing closed to `fromSeq = 1` — the whole
decoded transcript (`internal/agent/stream.go:372`).

| Mechanism | What is bounded | Anchor |
|---|---|---|
| `streamModelView` run path | loads the newest anchored checkpoint, validates it with indexed probes, then decodes the `kept_from_seq..` tail page by page; raw pages released, no `[]store.Event` for the full log (`TestRunPathDoesNotLoadFullLog`). Without a usable checkpoint it streams page by page from seq 1 and decoded messages accumulate as the model context | `internal/agent/stream.go:379`, `internal/agent/streaming_memory_test.go:307` |
| `kernel.BoundedReader` | single-row lookups, indexed existence/count probes and narrow fact queries (`LatestEventSeq`, `EventAt`, `LastEventOfKind`, `CountEventsOfKindAfter`, `EventsOfKindAfter`, `ExistsEventKindBetween`, `LatestAssistantAnswerSeq`, `CompactionForRequest`) answer from the `(tenant, session, seq)` or partial-kind index instead of a full log slice (`internal/kernel/bounded.go:47`). `UnreadInputs` and `LatestSelection` are narrow queries but not strictly bounded-memory: `UnreadInputs` walks all `user.message` rows into a slice and pages assistant facts up to 200 pages then fails closed (`ErrUnreadInputScanTruncated`); `LatestSelection` pages backwards 100 candidates at a time | `internal/kernel/bounded.go:47`, `internal/kernel/sqlite_bounded.go:264` |
| Streaming provider request body | incremental JSON encoder writes into an `io.Pipe` chunked body (OpenAI/Anthropic), one message resident at a time | `internal/provider/requeststream.go:295` |
| Streaming HTTP event list | `streamingEventList` writes the session events list one page at a time (the first page ≤200 events is loaded before headers so 404/400 still map; each next page is loaded, written and released); `writeJSONStream` encodes maps/slices node by node | `internal/httpapi/streamjson.go:226`, `internal/httpapi/streamjson.go:52` |
| Durable streaming drafts | `assistant_drafts`: ≤64KiB chunks (`draftChunkCut`, UTF-8 rune-safe), 4MiB per session (`PruneDrafts`); cleared on commit/attempt start, never read back into context/transcript/checkpoint/SSE | `internal/agent/drafts.go:31`, `internal/kernel/drafts.go:54` |
| Memory gate | `TestRunAttemptHeapBoundedByCheckpointTail`: 2,200 turns / ~190MiB log with an anchored checkpoint; retained growth ~1.2–1.4 MiB, peak growth ~1.9 MiB (ceiling 32 MiB) | `internal/agent/streaming_memory_test.go:169` |

`writeJSON` still encodes into a buffer and holds one full encoded copy before writing the status
line; several of its callers can still be large (`externalList`, `getTenantUsage`,
`pendingInputs`, `media/chat raw`) and are not a streaming path (`internal/httpapi/server.go:1906`).
Only the session event list streams through `streamingEventList`.

`TestRangeHundredKEventMemoryBounded` (the test name names the original 100k target; the fixture
is 20,000 turns × 3 events + 1 `task.created` bookkeeping row = **60,001 events**, ~6.2 MiB of
log content) pages backwards over 5 pages, emitting 1,500 events; its assertion compares the
post-GC `HeapAlloc` delta before and after the scan (no peak sampler), with a < 8 MB gate
(`internal/kernel/range_test.go:399`). The range reader is a bounded keyset scan that emits each
page through a callback (`internal/kernel/range.go:22`), which is why it does not materialise
the log.

## 2. Blobs: 64KiB chunks in the database, overflow in a CAS

The storage decision was measured on PostgreSQL 18, not assumed (`docs/ARCHITECTURE.md`):

| Option | Result | Verdict |
|---|---|---|
| single-row whole-image `bytea` | 98.6 TPS (c16), whole image materialised | rejected — memory and throughput both fail at 1000 streams |
| **64KiB chunked `bytea`** (PK `(tenant_id, image_id, seq)`) | **1603 TPS (c16) / 1122 TPS (c32)** | adopted |
| Large Objects (`lo_*`) | one connection + transaction per stream | rejected — 1000 concurrent connections is not viable |
| local NVMe files | 3–10× faster than large PG blobs | adopted for large originals/overflow |

The rule in the uploader (`internal/blob/upload.go:40`, `:58`):

- **≤1MiB** — spooled to a temporary file (so memory stays constant), hashed with SHA-256, then
  written as 64KiB chunk rows into the SQLite core mount.
- **>1MiB** — moved into the local **content-addressed store** (`CASPath`, two-level `sha256`
  directories, `internal/blob/upload.go:25`); the database keeps only the metadata
  (`storage_kind` = `pg_chunked` | `local_cas`).
- Uploads are deduplicated per tenant by `sha256`; `ref_count` is maintained through `blob_refs`,
  which is keyed by the owning event so a double-increment is impossible; unreferenced blobs get a
  TTL via `expires_at`.

**Reading is streamed in both directions.** The base64 reader
(`internal/blob/stream.go:116`) walks the blob by chunk sequence, base64-encodes whole blocks
(4 base64 chars ≡ 3 source bytes, which is exactly what makes any wire offset resumable), and
writes with `io.Copy`. A whole image never enters memory; the read batch size is a
`BufferPool`-backed 64KiB×batch.

**Range resume** is client-driven: the client reports the wire offset it received
(`Range: bytes=<off>-`, must be a multiple of 4), the server maps it back to a source offset
(`srcOff = off/4*3`), answers `206 + Content-Range`, and `totalWire = 4*⌈n/3⌉` comes from metadata.
The base64 output carries no line breaks, or the 4:3 relationship would break
(`docs/BACKPRESSURE.md:102`).

### Lifecycle: TTL reaping, orphan scan, thumbnails

Reclamation is a database-first pipeline (`docs/BLOB-LIFECYCLE.md:99`):

- **Candidates** are rows with `ref_count = 0`, `complete = true`, an `expires_at` in the past,
  no parent blob naming them as `thumb_blob_id`, and no `resource_blobs` identity reference
  (Bot avatar / Project logo); the select uses `FOR UPDATE SKIP LOCKED`, so several workers can
  sweep at once (`docs/BLOB-LIFECYCLE.md:115`).
- **Delete order is strict**: `blob_refs` → `blobs` → `blob_chunks` in one transaction, commit,
  then unlink the CAS file outside it after a cross-tenant `CASBlobExists` recheck — the same
  sha256 may be shared by another tenant (`docs/BLOB-LIFECYCLE.md:123`). Repeating a sweep is
  idempotent (`internal/blob/gc.go:86`).
- **Orphans are retried, not guessed**: `SweepOrphanCAS(grace)` walks only the two-level hex layout,
  ignores fresh files, and deletes a file only when no `blobs` row (`storage_kind = 2`) names its
  sha256; the `layerfs/` subtree is out of scope by construction (`docs/BLOB-LIFECYCLE.md:140`,
  `internal/blob/gc.go:142`). Defaults: TTL sweep every `1m`, orphan scan every `30m` with a fixed
  1h grace (`docs/BLOB-LIFECYCLE.md:154`, `docs/BLOB-LIFECYCLE.md:155`).
- **Thumbnails are their own blobs**: a re-encoded `image/png` row (`complete`, `ref_count = 0`,
  longest edge 320px) tracked by `thumb_status` (`pending` → `ready`/`failed`); the parent row is
  never rewritten (`docs/BLOB-LIFECYCLE.md:170`). `GET /v1/files/{id}/thumbnail` answers `200`,
  `202` (pending), `404` (none) or `409` (failed) (`docs/BLOB-LIFECYCLE.md:190`).

The file tree is a projection too: `file_manifest` maps path → hash, `session_snapshot` records the
layerfs tree hash at an event seq, and `MaterializeSnapshot` rebuilds a directory from that tree
(`internal/fileplugin/service.go:873`). A write commits the `fs.write` event before the manifest
moves, so the ledger stays the truth (`internal/fileplugin/service.go:377`). The HTTP surface for
upload, download, ranges and thumbnails is on [Files](/core/files).

**No dedicated storage engine.** The research conclusion is explicit: Haystack/SeaweedFS/LMDB/bbolt/
Badger all have RSS ≈ data size or a 4MB buffer per read, with no benefit at 1GbE; local CAS + page
cache + database metadata is the ceiling (`docs/ARCHITECTURE.md`). The full trade-off study is
`docs/BLOB-STORAGE-RESEARCH.md`.

## 3. Admission: pools, not queues

Requests are pooled by size class — Small <256KiB, Medium <2MiB, Large ≥2MiB — with soft
reservations (640/300/60) and hard caps (900/400/80). Admission requires the class to be under its
hard cap *and* the reservation arithmetic for the other classes to still fit. Queue capacity is 256;
overflow answers `429 + Retry-After` immediately and the client retries with jitter
(`docs/BACKPRESSURE.md:57`).

The HTTP server configuration that makes SSE and JSON coexist in one process
(`docs/BACKPRESSURE.md:76`):

| Field | Value | Reason |
|---|---|---|
| `ReadHeaderTimeout` | 5s | slowloris |
| `ReadTimeout` | 0 | SSE would be cut in half; JSON routes set their own read deadline (30s) |
| `WriteTimeout` | 0 | it is an absolute deadline for the whole response — SSE cannot survive it; write deadlines are per-write instead |
| `IdleTimeout` | 75s | keep-alive |
| `MaxHeaderBytes` | 16KiB | |
| kernel sndbuf | `SetWriteBuffer(64KiB)` | 1000 connections → ~128MB of kernel memory instead of the multi-MB autotune default |

Slow-client detection is two-level: a single write may block at most 4s, and a 15-second window
with under 180KB of progress (12KB/s) for two consecutive windows marks the client slow; total
duration is only a backstop (`docs/BACKPRESSURE.md:90`). After a deadline the connection is
aborted (`panic(http.ErrAbortHandler)`) rather than writing an error page into a half-written
chunked frame.

## 4. The resource budget

Per-stream memory, with 1000 streams (`docs/BACKPRESSURE.md:108`):

| Item | Bytes |
|---|---|
| read batch (batch=2×64KiB) | 131,072 |
| pgx row decode (transient) | 65,536 |
| base64 output block | 87,384 |
| net/http bufw | 2,048 |
| goroutine stack | 8,192 |
| handler/header/timer | ~4,096 |
| TLS record buffer | ~17,408 |
| **per plaintext stream** | **~227KiB** |
| **per TLS stream** | **~245KiB** |

1000 live streams ≈ **227–245MB userspace + 128–160MB kernel** ≈ **~390MB** — and `GOMEMLIMIT`
does not cover kernel socket buffers, so the two must be accounted separately. The runtime flags
that shape the budget (`cmd/runtime/main.go:45`):

```bash
GOMEMLIMIT=1610612736 ./keel-runtime \
  -addr 127.0.0.1:13740 -cas /tmp/keel-cas \
  -streams 2200 -chunk-batch 1 -admit-rate 1200 -runs 64
```

- `-streams` — total concurrent stream cap (1000 SSE sessions plus image streams need 1600–2200).
- `-chunk-batch` — chunks per database query: `1` ≈150KB/stream, `2` is the 1Gbps mode (halves query count).
- `-bandwidth` — global outbound bytes/s (0 = unlimited; production sets it to 85–90% of the link).
- `-runs` — concurrent agent runs; `-no-worker` serves the API only.

**PostgreSQL tuning for the 2GB profile** (measured stable; applies to an external `postgres`
mount, not the default SQLite deployment): `shared_buffers=384MB`,
`max_connections=60`, `work_mem=4MB`, `maintenance_work_mem=64MB`, `wal_buffers=16MB`,
`max_wal_size=1GB`, and `pgxpool` with 24–32 connections (`docs/ARCHITECTURE.md`). The pool
settings are part of the design: `MaxConns=24` (the naive default `max(4,GOMAXPROCS)` is too small,
while c32 measured 30% *worse*), `MinConns=8`, `MaxConnLifetime=30m`, `MaxConnIdleTime=5m`,
`HealthCheckPeriod=30s`, plus `statement_timeout=5s` and `idle_in_transaction_session_timeout=3s`
on connect (`docs/BACKPRESSURE.md:154`). Acquiring a connection has a 300ms context timeout →
`503 + Retry-After`, so network backpressure never leaks into a slow-query cascade.

## 5. Measured results

The 2GB / 1000-session baseline, as reported in `README.md:167` and `docs/RUNBOOK.md:911`
(2026-11-06 and the 2026-11-08 final round; different load mixes, so both are listed):

| Metric | 2026-11-06 baseline | 2026-11-08 final round |
|---|---|---|
| Concurrent sessions (SSE) | 1000, 0 hard errors | 1000, 0 hard errors |
| Images | 800×1MiB completed (1.12GB base64 out; 200 returned 429 by pool and were retried) | 998/1000 completed (1853 × 429 retried) |
| Throughput | 18.6 MB/s (client-limited) | 23.2 MB/s |
| Latency | p50 28.9s / p95 31.4s (= 1.4MB ÷ 50KB/s, server adds ≈0) | — |
| 2GB cgroup peak | 544MB | **640MB (29.8%)**, gate ≤1.5GB |
| Double-process handoff peak | — | 656MB (32.0%) |

`429` responses are expected backpressure from the size-class pools, not stream errors; the load
tool retries per `Retry-After`. `docs/MATURITY.md:23` defines the GA-scale condition (2GB cgroup,
1000 SSE, 64 concurrent runs, periodic 1MiB images, RSS peak < 1.8GB, 0 OOM).

The stateless E2E suite is **8/8**: `requestId` idempotency across restart, SSE cursor across
restart, blob wire-offset resume across restart, agent reply, retry append, `SIGKILL` during a model
call, `SIGKILL` during tool execution, and 100 concurrent sessions × 2000 events with no gap
(`cmd/e2e/main.go:97`, `docs/LOADOUT.md:183`).

## 6. Operating the runtime

| Surface | Where |
|---|---|
| liveness | `GET /v1/health` (always 200; use for k8s liveness) |
| readiness | `GET /v1/ready` (core mount + schema; 503 while draining; use for k8s readiness) |
| metrics | `GET /metrics` (Prometheus text 0.0.4) and `GET /v1/metrics` (JSON) |
| drain / takeover | `POST /v1/runtime/drain`, `GET /v1/runtime/status` (cmd/runtime only; `keel serve` answers 503) |
| graceful stop | SIGTERM: stop claiming, 503 new API requests, flush SSE, send `event: drain`, close at a bounded rate; SIGINT cancels immediately |

Metric families are fixed-cardinality on purpose — **never** label by tenant/session/run
(`docs/RUNBOOK.md:1097`): `keel_runs_started_total`, `keel_runs_finished_total{status}`,
`keel_run_attempts_total{outcome}`, `keel_run_attempt_duration_seconds`,
`keel_runs_pending`, `keel_streams_active`, `keel_draining`, `keel_leases_expired_total`,
`keel_compactions_total`, plus Go runtime and `pgxpool` gauges. A zombie attempt (lease taken over
or terminal state already committed) is refused by the `status='running'` + `attempts` guard on
finish (`ErrStaleRun`), counted as `abandoned`, and does **not** write a terminal state.

`/metrics`, `/v1/health` and `/v1/ready` are **unauthenticated**: bind them to loopback or restrict
them at the proxy. The full runbook (test suites, load tests, chaos, the 2GB cgroup replay, the
image and compose flows) is `docs/RUNBOOK.md`.
