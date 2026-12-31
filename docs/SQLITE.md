# SQLite storage engine (default)

Status: liustack/SQLite (`github.com/liustack/sqlite`, Keel's embedded private SQLite
data engine) is the **only** storage engine in the single `keel` release (issue #749).
`keel serve --project` assembles the core session/event log, identity, placement,
board and superagent from the layered project document with a SQLite mount; no
PostgreSQL DSN, engine or process exists anywhere in the product: `engine = "postgres"`
is rejected with typed `storageengine.ErrUnknownEngine`, `go.mod` has no pgx, and
`store.Open` accepts only `sqlite` (`store.ErrBackendUnsupported` otherwise).
See `docs/STORAGE-MOUNTS.md` for the engine → mount → binding model, namespaces
and migration matrix.

The release binary is one `keel` per platform (see
`site/docs/harness/release.md`). It embeds the web client, the platform native
client where supported, the SQLite store, the board SQLite adapter and the
SQLite kernel/placement graph. The build is tag-free: SQLite and board SQLite
are compiled into the single binary unconditionally, so `go build ./cmd/keel`
is the release build. There is no `keel-lite` variant, no storage build tag and
no `keel-pg-*` runtime asset. `keel start` creates the local SQLite mount under
`$KEEL_HOME/data/keel.db`; `keel serve --project` serves one project and
`keel daemon` supervises isolated projects with the same daemon-owned listener
handoff (Unix descriptor passing, Windows bounded rebind).

Per-module storage comes from the same mount document: core is
`storage.core_mount`; `board` and `superagent` are namespaces that default to the
core mount and may be bound to another declared mount
(`keel storage bind board <mount>` / `keel storage bind superagent <mount>`;
the binding is persisted in the core store's `storage_bindings` table and takes
effect on the next restart). `[storage.mounts.namespaces]` overrides a
namespace location when adopting an old SQLite file. A
disabled module opens no storage; an enabled module whose namespace is
unavailable fails that project's startup with a typed error. `keel serve`/
`cmd/runtime` always build the SQLite kernel (`kernel.NewSQLite`), placement
wiring is SQLite-only, and every legacy PG seam (`kernel/pg.go`,
`placement/pg.go`, `pgadapter`, `pluginstorage/postgres.go`, `pgx_escape.go`)
has been deleted (issue #749). `storageengine.Builtins()` registers only
`SQLiteEngine`; `engine = "postgres"` fails validation with
`storageengine.ErrUnknownEngine` naming `sqlite` as the supported engine, and the
removed PG mount keys (`dsn_env`/`schema`/`profile`/`max_conns`/`disable_rls`)
are refused by name at config load. The board adapter and plugin namespaces are
SQLite only. The kernel/placement/oauth/approval/notify/tasklog/handoff APIs are
named for SQLite (`SQLiteProjection`, `SQLiteStore`, `SessionQuery`/
`SessionLister`, `NewSQLiteProjection`, ...).

The handoff registry, notifications, approvals, durable bash jobs, submissions
and session binding run on SQLite (they take `Store.ControlDB()` or the
tenant-file boundary; `handoff.NewRegistry(ctx, db, true)` runs no DDL because the
adapter-owned control schema carries `runtime_instances`/`handoffs`). The kernel
log store takes `kernel.NewSQLite(*store.Store)`. The desktop product seams are
implemented on the tenant file: transcript search/export, command
invocation/execution, subagent-link and external-session projections, the
trigger catch-up cursor, supervisor event-JSON counters and checkpoint pruning.
Their capability bits and the decision table below record the truth. The plugin
inventory/audit and the MCP app audit trail (`mcp_app_audit`, control schema v5)
are control-file tables; stored model settings, encrypted tenant secrets, MCP
OAuth credentials/pending steps and MCP app contexts are tenant tables (tenant
schema v13 for those).

## File layout

SQLite is multi-file by owner decision (2026-11-29):

- **Control DB**: the file named by `Config.DSN` (`sqlite:<path>`). It contains
  `tenants`, the `tenant_databases` routing catalog (`cell`, `database_file`,
  `initialized`), the handoff audit (`runtime_instances`, `handoffs`), the
  plugin inventory/audit (`plugins`, `plugin_audit`), and the
  `schema_migrations` ledger.
- **Tenant DBs**: one file per tenant/cell under `SQLiteTenantDir` (default
  `<control-db-path>.tenants`, so two control DBs in one directory never share tenant
  files). A tenant file contains `tenant_meta`, `sessions`, `events`, `checkpoints`,
  `checkpoint_requests`, `submissions`, `task_cards`, `runs`, `blobs`, `blob_chunks`,
  `blob_refs`, `resource_blobs` (tenant v30), `bash_jobs` (tenant v12), `tenant_usage`, `tasks`, `task_events`,
  `plugin_state`, `plugin_config`, `plugin_dependency`, `model_settings`,
  `model_settings_history`, `tenant_secrets`, `mcp_oauth_credentials`,
  `mcp_oauth_pending`, `mcp_app_contexts` (tenant v13), plus the identity,
  placement, file-manifest, approval and notification tables. Every transaction
  for one tenant runs in that file; nothing spans files. The control DB also
  carries `tenants.config`/`config_revision` (control v3) for the tenant document
  the board switch and settings readers use.

Only the control DB opens at boot. Tenant files open lazily and are kept in a
reference-counted LRU (`SQLiteMaxOpenTenants`, default 16; `SQLiteTenantIdleTimeout`,
default 5m). A busy handle is never evicted; the pool may temporarily exceed the cap
rather than close a file in use. Each tenant file is bounded to 2 connections
(`SQLiteTenantConns`, clamped 1–2) and ~2 MiB page cache per connection
(`PRAGMA cache_size=-2000`). In the suite, six tenant files with cap 1 and 2 connections
added 6 file descriptors over the control-only baseline; page cache is measured by the
adapter pragma test.

Readiness (`Store.CheckReady`) probes only the control DB and its schema version. It
does not open tenant files or wait for MCP/skill/plugin discovery or sidecars. This is
intentional for the SQLite default: every enabled module namespace is opened and
validated during startup before the listener binds, so a project whose board or
superagent namespace cannot open never reaches readiness (startup fails typed). The
readiness probe therefore stays a cheap control-schema check and does not re-open
module files on every scrape.

## Tenant-scoped transactions

`Store.TenantScoped(ctx, tenantID, fn)` has the same signature and callback on both
backends. On PostgreSQL it kept the RLS path unchanged: a transaction on the tenant
pool with `app.tenant_id` set. On SQLite it resolves exactly one tenant file through the
control catalog and runs `fn` inside one `BEGIN IMMEDIATE` transaction on that file:

- The file is the boundary instead of a policy. SQLite has no RLS and no session
  setting, so the transaction is physically one file and never spans files. The adapter
  denies `ATTACH`/`DETACH` on every connection, so callback SQL cannot open another
  tenant's file. The caller still writes its own `tenant_id` predicate in every statement,
  exactly as intended; the file is the second line of defense.
- SQLite has no RLS, but the file carries database-enforced guard triggers on every
  tenant-owned table (see "Tenant guard" below): INSERT/UPDATE compare `NEW.tenant_id`
  and DELETE compares `OLD.tenant_id` with the file's `tenant_meta`, so a callback that
  writes another tenant's id aborts. Use `tx.TenantID` (or the store method's tenant
  parameter) all the same; the guard is the enforcement, not a trusted-callback
  disclaimer.
- Reads on the `TenantTx` handle see the transaction's own uncommitted writes. Commit
  persists (WAL recovery, including close/reopen); a caller error or a statement error
  rolls the whole transaction back and returns the caller error unchanged. A panic is
  not recovered: the deferred rollback releases the file transaction and the LRU
  reference, and the panic propagates.
- A nil tenant is `ErrNoTenantScope`. An unknown or uncatalogued tenant fails closed
  with `ErrNoTenant` before `fn` runs and without creating a file. A tenant provisioned
  by `CreateTenantReport` but whose file was never opened works on first use: first use
  opens and initializes the file before `fn`; a failing `fn` does not remove it.
- `Store.TenantQuery` (the non-transactional read half used by placement) has the same
  cold-open side effect: its first call for a catalogued tenant opens the file, runs the
  adapter migration, pins `tenant_meta` and flips the catalog's `initialized` mark. A
  read is therefore not a pure lookup for a never-opened tenant, and a read never creates
  a file for an uncatalogued one.
- Concurrent writers queue in the Go coordinator keyed to the tenant file and then
  serialize on SQLite's writer lock (`BEGIN IMMEDIATE` is taken at `Begin`), so a
  read-then-write inside `fn` cannot lose an update. Writers on different tenant files
  do not contend. Do not re-enter a `Store` method for the same tenant inside `fn`: it
  queues behind that transaction's write slot and blocks until its context is canceled,
  and it would not see the transaction's uncommitted writes. Only the `TenantTx`
  handle may be used.
- `OperatorScoped` stays `ErrUnsupported`: it is the RLS-bypass escape hatch and has no
  SQLite equivalent. Tenant scoping is not a capability the adapter claims to police;
  `RowLevelSecurity` remains false.

## Write coordination

SQLite permits one writer per database file. Because the database is embedded in the
Keel process, every Store write call queues in a Go FIFO keyed to the file it will
write, before its first statement, instead of waiting inside SQLite's busy handler:

- Tenant writes take that tenant file's slot. The covered set is every supported
  tenant write API: `TenantScoped`, `BeginTenantTransaction`/`TenantTransaction`
  (and therefore the kernel's `SessionTxn`, checkpoint and lease verbs), event
  append, `CreateSession`, task cards/submissions/events and projection rebuilds,
  durable tasks, the Store-level run queue (`EnqueueRun`/`ClaimRun`/`RenewLease`/
  `FinishRun`/`RequeueRun`/`CancelQueuedRun`/`ParkRun`), the kernel lease paths,
  blob/chunk/byte-usage writes, plugin state/config/dependency, file manifest and
  session snapshot, notifications, approval provenance, model settings/history,
  tenant secrets, MCP OAuth credentials/pending steps and MCP app contexts. The
  internal helpers are `withTenantWrite` (one or more statements on the resolved
  file) and `withTenantWriteTx` (one `BEGIN IMMEDIATE` transaction). The slot is
  released on every return path, including panic; `TenantScoped` releases it when
  the callback returns or panics, and the `TenantTransaction` handle releases it from
  Commit/Rollback/Close.
- Control writes take one queue keyed to the control database file, not a tenant:
  `CreateTenantReport`/`CreateTenant` (tenant row + routing catalog in one
  transaction), `Migrate`, the first-open `initialized = 1` catalog update, and every
  `Exec`/`Begin` made through `Store.ControlDB()`. The control handle wraps those two
  operations, so control-level callers (the handoff audit, the superagent store) queue
  without changing their code. Control reads and the catalog lookup remain plain
  reads. `ControlDB().Query`, `ControlDB().QueryRow` and `ControlDB().Acquire` are not
  coordinated and must not be used to write. A `ControlDB().Begin` transaction holds
  the control slot until Commit/Rollback, so callers must defer Rollback; an abandoned
  handle blocks the control queue.
- Slot order is fixed: an operation holds one tenant slot or the control slot, never
  both, with one exception: the first open of a tenant file holds that tenant's slot
  while the pool marks the catalog row initialized, so it briefly takes the control
  slot too. A control writer never waits on a tenant queue; an already-open tenant
  writer never waits on control. A first open does queue behind a held control
  transaction, so a stuck control transaction blocks first use of a new tenant (never
  an already-open tenant). No control-slot holder ever needs a tenant slot, so the
  order cannot invert. No transaction spans files.
- Waiters are granted in arrival order. A caller canceled while queued returns
  `ctx.Err` without opening a transaction and without leaving a slot or queue entry
  behind. Different tenant files have independent queues and never contend. Closing
  the backend wakes queued callers with a typed error.
- Reads (`TenantRead`, `Load`/`List`, the control catalog reads) never take a slot;
  they stay WAL reads that do not enter SQLite's writer lock.
- The queue does not change SQLite's single-writer rule, WAL read concurrency or
  durability. It only precedes SQLite's writer lock; a second process attached to the
  same files is outside the supported profile and still contends inside SQLite.

Intentional exceptions are limited to row-writing statements that happen before a
file is published, plus the WAL checkpoint on eviction/close:

- The adapter's schema migration at file open (`sqliteadapter.Open` → `Migrate`) runs
  while the control or tenant file is being created, before the store coordinator for
  that file exists. `Store.Migrate` after open is queued.
- The tenant file's `tenant_meta` identity pin runs while the tenant is unpublished:
  the pool's per-tenant open gate serializes the cold open and no coordinated writer
  can reach the handle until the pin and schema migration finish. Taking the tenant
  slot there would deadlock the caller that already holds it.
- The WAL governor's check runs after the write slot is released, outside the
  coordinator; it never writes rows or reorders commits. A shutdown/eviction
  `PRAGMA wal_checkpoint(TRUNCATE)` requires `refs == 0` under the pool mutex (eviction)
  or a stopped backend (close), so it is exclusive. The governor itself uses a dedicated
  checkpoint connection and only measures/checkpoints already-durable frames.
- Tests and operator SQL that open the files directly are not Store write paths.

## Session-event wakeups via liustack cdc/queue

SQLite is embedded in the Keel process, not a database service. Session SSE wakeups
use liustack/sqlite's own change capture (`github.com/liustack/sqlite/cdc` +
`github.com/liustack/sqlite/queue`), not a self-built commit bus:

- Each per-tenant watcher (`internal/store/cdc_watch.go`) opens a dedicated no-authorizer
  CDC handle (`sqliteadapter.OpenCDC`, `LimitAttached=0`, same DSN pragmas; it never
  executes Store SQL and is never handed to a Store callback) and calls
  `cdc.Watch(ctx, db, "events")`. The cdc triggers write one queue message per row
  change in the same transaction as the append; a rolled-back transaction leaves no
  change message.
- Every process follows the queue with `queue.Follow` from `queue.Last` (not
  `queue.Consume`): `Consume` fans a change out to exactly one subscriber/process, while
  SSE requires **every** serve process to receive every change for its own browsers.
  Follow reads every retained message in commit order. Same-process commits wake the
  follower through the driver's per-file write signal; another process's commits arrive
  via the driver's ~0.1s cross-process poller.
- The change carries the `events` primary key `(tenant_id, session_id, seq)`; each
  message wakes only that session's subscribers (capacity-1 coalescing channels).
  `cdc.ErrChangesLost` (triggers were dropped/rebuilt after a migration) and
  `queue.ErrGap` (reader fell behind Retain or a restored file) wake every subscriber of
  the tenant; each handler re-reads the durable event ledger. The watcher start and every
  recovery also publish one coarse wake covering the startup/outage window.
- Watchers are reference-counted per tenant: the first `SubscribeSessionEvents` starts
  one, the last cancel stops it, and `Store.Close` stops every watcher before closing
  tenant pools. The watcher holds a tenant-pool LRU reference while it runs. The graceful
  path (`cdc.Unwatch`) removes the triggers and `_liustack_queue` rows; a process killed
  by `SIGKILL` cannot run it, so every live watcher holds a shared flock on the
  `<tenant-file>.cdc.lock` sidecar for its lifetime, and `Store.Open` takes an exclusive
  non-blocking flock, then `cdc.List` + `cdc.Unwatch` any watch whose owner is gone
  (`internal/store/cdc_orphan.go`). The sidecar lock file is intentionally never deleted.
- The 30s SSE timer remains only a missed-notification safety scan, not the delivery
  mechanism. `storage.Capabilities.ListenNotify` stays false for SQLite (no database-level
  pub/sub).

Identity invalidation (`GET /v1/identity/events`) is a coarse "any identity row in this
tenant changed" signal across many tables. Since issue #749 it uses its own liustack
cdc/queue watcher too (`internal/store/tenant_watch.go`, table set `identityCDCTables`
in `cdc_watch.go`: accounts, api keys, auth_sessions, roles, profiles, permission
groups/members/grants/policies, bots, bot keys/sandboxes, team_bots,
resource_relations, sessions, checkpoint policies, projects/members/sessions/pins,
project/session sandboxes). The set is the projections the client re-reads on `all`; devices,
model_settings, notification_devices, plugin_state/config, mcp_app_contexts, auth_events and
blobs are not watched across processes (design.md §3.1 of keel-liustack-sqlite-only).
`cdc.Watch` installs triggers on each identity table; the
watcher's `queue.Follow` delivers every committed change to every process; each
message wakes the tenant's identity subscribers with the coarse `all` fact (the client
re-reads the projections it already loaded). A rolled-back identity write leaves no
change message and no wake. The watcher is reference-counted per tenant and decoupled
from session SSE (its own `queue.Follow` pass over `events`); the old PRAGMA
`data_version` probe (and `sqliteadapter.WatchDataVersion`) is deleted. A missed wakeup
cannot lose data: the client re-reads durable rows and the SSE handler keeps a 15s
heartbeat plus the store's re-read on reconnect. `Store.SubscribeIdentityEvents` keeps
its signature; the store's exported `CDCWatchActiveForTest()` reports live session watcher
goroutines and the backend's in-package `identityCDCActiveWatches()` reports identity
watchers (tests only; neither is production behavior).

Reads already use WAL and do not take the writer lock. Writes take the per-tenant Go
queue described above before entering SQLite.

## Durability and WAL

- `journal_mode=WAL`, `foreign_keys=1`, `BEGIN IMMEDIATE` for write transactions,
  `synchronous=NORMAL` by default (process-restart durability). Use `FULL` for
  power-loss durability. `synchronous=OFF` is refused because it would falsify the
  adapter's `Durable=true` capability.
- `busy_timeout` is bounded; sub-millisecond values round up to 1 ms. A timeout surfaces
  as `ErrTransient`; the event append path retries it a bounded 4 times, other
  operations return it to the caller.
- Close checkpoints the WAL (`PRAGMA wal_checkpoint(TRUNCATE)`) before closing and records
  checkpoint/close failures in `Store.CloseError()`; a busy checkpoint is not silently
  discarded. TRUNCATE is the shutdown semantic: a stopped process leaves no committed
  frames in the WAL.
- A committed event survives an abrupt process exit (WAL recovery); the test suite
  kills a child process after `AppendEvent` and reopens the files. Power-loss durability
  requires `FULL`.

### WAL governance (`wal_limit`)

SQLite has one writer per file; without write-side checkpoints a long-lived tenant file
can let its WAL grow with no governance. The adapter runs a governor after each write
slot is released (`store.Config.SQLiteWALLimit` → `sqliteadapter.Config.WALLimit`):

- `wal_limit` (default `64MiB`) bounds the WAL **while readers allow
  checkpointing**. `0` disables the size-triggered checkpoint; close still truncates.
  Accepted values: plain bytes, `KiB`, `MiB`, `GiB` (binary) and `KB`, `MB`, `GB`
  (decimal).
- The governor costs one `stat` of `<path>-wal` per write release and runs a PASSIVE
  measurement (`log_frames * page_size`) only when that file size is at or above the
  limit. Above the limit it attempts `PRAGMA wal_checkpoint(RESTART)` with a 100ms
  reader budget. RESTART resets the log so later writes reuse the file; it does not
  shrink the file's high-water mark (TRUNCATE does that at close). The stat is a sound
  upper bound: a WAL file with n frames is `32 + n*(page_size+24)` bytes while PASSIVE
  reports at most `n*page_size` active bytes, and neither a RESTART nor a later write
  leaves the file below its live log. A stat error or a missing `-wal` file falls back
  to the PASSIVE path, so an unreadable size is never read as "under limit".
- A reader holding an old WAL snapshot prevents RESTART from resetting the log. In that
  case the WAL can exceed the limit for the reader's lifetime: the governor backs off
  by a quarter of the limit and reports `busy`/`timeout`; the adapter does not claim an
  absolute bound independent of readers.
- The check runs outside the write slot and on a dedicated one-connection pool, so a
  slow reader cannot stall writers or consume a tenant's 1–2 main connections. At most
  one check is in flight per file. Checks that end with the WAL still above the limit
  (busy RESTART, an unreached retry threshold) are throttled to one per 250ms per file,
  so a held reader cannot turn every write release into a query plus a 100ms reader
  wait; a first crossing of the limit is not delayed.
- A busy/timed-out checkpoint backs off until the WAL has grown by another quarter of
  the limit (`limit/4`); it never retries in a tight loop. A failed measurement has no
  byte count to compare, so it uses a short bounded time backoff and the next write
  release does not issue another PASSIVE measurement until it expires. A checkpoint-path
  I/O error also feeds the file's sync-failure latch (see below) and always sets a
  backoff, so a persistent error cannot turn every write release into a retry.
- `sqlite_wal_bytes` is the last PASSIVE measurement, not a file-size estimate: a file
  that never crosses the limit reports no sample, because the fast path does not
  measure it.
- Commits are never reordered or lost: the governor only checkpoints frames that are
  already durable.

### Sync/I-O failure is fail-closed

The adapter detects SQLite's I/O error family (`SQLITE_IOERR`, primary result code 10,
including extended codes) on WAL/main-database write or sync. With
`fail_closed_on_sync_error = true` (default on a SQLite mount), the affected `*DB` latches:
every later Query/QueryRow/Exec/Begin/Ping returns a typed error satisfying both
`errors.Is(err, sqliteadapter.ErrSyncFailed)` and `errors.Is(err, storage.ErrTransient)`.

- A tenant file is discarded when its last LRU reference is released; the next access
  reopens, re-migrates and re-pins it. Rows committed before the failure are untouched:
  SQLite only reports a commit error when the commit did not succeed.
- The control file has no transparent rebuild: every call fails closed until the process
  restarts. `sqlite_sync_failures_total` is incremented at detection;
  `Store.CloseError()` and the `keel serve` shutdown log (`close sqlite store`) carry
  the close-time fact. The metrics endpoint may already be stopped when the log line is
  written, so the log is the operator signal for shutdown failures.
- Setting the option to `false` returns the original error and still increments the
  metric; it is an explicit operator escape hatch, not a silent continue path.
- Detection boundary: if a platform error is wrapped without `SQLITE_IOERR`, the adapter
  cannot classify it. That limitation is documented rather than papered over.

### Engine

SQLite runs on `github.com/liustack/sqlite v0.8.0` (pure Go, no cgo). Rows, WAL
behavior and error taxonomy were verified against the previous driver by
`internal/store/sqlite_placeholder_parity_test.go` and the adapter suites before
the cutover. The v0.6.1 → v0.8.0 upgrade kept the root package API
byte-identical and the embedded engine at SQLite 3.54.1, so it required no
schema or DB-format migration (tenant v24 / control v4); a v24 file written by
v0.6.1 reopens on v0.8.0 with `CheckReady`, readable old rows, writable new
rows and `PRAGMA integrity_check = ok`.

Replacing the engine again requires an explicit evaluation of: exported authorizer
support (the archived `sqlite-tenant-guard` MUSTs), DSN compatibility, error-code
semantics (unique/foreign-key and busy/locked), driver-name registration,
per-connection memory and FD cost (including the Windows commit path), and Go
version coupling. The 2026-12-03 evaluation of `liustack/sqlite v0.4.1`
(`openspec/changes/keel-sqlite-parity-hardening/design.md`) failed the authorizer,
DSN, error-code and driver-name gates; v0.6.1 passes them through a per-connector
authorizer (`WithAuthorizer`, `WithLimit`, `WithDefensive`), which is why the
cutover change (`keel-liustack-cutover`) could drop the previous driver entirely.

### Connection authorization is per connector

The engine has no process-wide connection hook. Every opener installs its own
policy:

| Opener | Policy |
|---|---|
| tenant runtime pool | tenant guard + `LimitAttached=0` + defensive |
| migration / control / checkpoint / watch pools | attach-deny + `LimitAttached=0` |
| `internal/pluginstorage` namespace pools | attach-deny + `LimitAttached=0` (`sqlite_attach_test.go`) |
| `internal/storagemount` snapshot | intentionally unguarded: `VACUUM INTO` needs ATTACH |
| `keel-board` `sqliteadapter/db` | unguarded; documented residual gap (below) |

A new SQLite opener MUST install its own connector and policy; a bare
`sql.Open("sqlite", ...)` is not covered by anything. A guarded pool refuses
`ATTACH`, `DETACH` and `VACUUM INTO` with SQLite's `AUTH` result code (23), not
with a generic failure: the code is what `sqlite_attach_test.go` asserts.

The controls differ per statement, because `DETACH` has no "success" control:

- literal and bound `ATTACH`, and `VACUUM INTO`, succeed on a bare connector —
  the control proves those statements are valid, so the guarded pool's 23 is
  the policy.
- `DETACH` of a name that was never attached fails on a bare connector with
  `ERROR` (1, "no such database") — it does not succeed. The guarded pool
  returns 23 for the same statement, so the contrast is the code, and the
  authorizer is shown to run before SQLite's name check.
- a connector with `LimitAttached=0` and no authorizer fails `ATTACH` with
  `ERROR` (1, "too many attached databases"), which is what proves the 23 can
  only come from the authorizer rather than the limit.

The board's adapter builds its own connector (`sqlite.NewConnector(dsn)`) and
exposes the raw handle through `db.DB.SQL()`. Its API has no connector or
authorizer injection point, and Keel never calls `SQL()`. Board SQL contains no
`ATTACH`, `DETACH` or `VACUUM INTO`, and its file paths are operator
configuration. The residual gap is therefore "board SQL is not attach-denied by
an engine policy", not "Keel SQL can reach another file"; closing it needs an
upstream keel-board option.

### Metrics

The SQLite adapter reports fixed-cardinality metrics through the existing registry:
`sqlite_wal_bytes{db_kind}`, `sqlite_checkpoint_total{db_kind,result}` and
`sqlite_sync_failures_total`. `db_kind` is one of `control`, `tenant`, `board` or
`plugin`; tenant ids, session ids and paths are never label values. The board adapter
lives in the external `keel-board` module, so it does not emit these series in this
change; the core control/tenant files do.

## Benchmarks

Hot-path baselines (events, loads, checkpoints, tasks, blobs, WAL pressure) and the measurement environment live in [SQLITE-BENCHMARKS.md](SQLITE-BENCHMARKS.md).

## Backup and restore

Stop the writer (the `keel` process) before a filesystem-level backup, or use SQLite's
online backup on each file:

```sh
# Per file, while the process is stopped or the file is not being written.
# Default local layout: $KEEL_HOME/data/keel.db, keel.db.tenants/, keel.board.db,
# keel.superagent.db; a mount may override the paths.
sqlite3 keel.db "PRAGMA wal_checkpoint(TRUNCATE);"
sqlite3 keel.db ".backup 'backup/keel.db'"
for f in keel.db.tenants/*.db; do
  sqlite3 "$f" "PRAGMA wal_checkpoint(TRUNCATE);"
  sqlite3 "$f" ".backup 'backup/tenants/$(basename "$f")'"
done
for f in keel.board.db keel.superagent.db; do
  [ -f "$f" ] || continue
  sqlite3 "$f" "PRAGMA wal_checkpoint(TRUNCATE);"
  sqlite3 "$f" ".backup 'backup/$(basename "$f")'"
done
```

Do not copy only the main `.db` file while WAL files may contain committed frames; copy
the control DB and all tenant/module files as a set. A tenant file is refused if its catalog row
says `initialized=1` but the file is missing, empty, or its `tenant_meta` does not match
the requested tenant. Restoring only some tenant files leaves those tenants failing
closed rather than serving an empty ledger. Move `storage-identity.json` together with
the core files; a database copied to a new path while the anchor still records the old
location hash is refused by the identity check (a fresh path with no anchor at all is
instead adopted from the database's own `deployment_id`; see `docs/STORAGE-MOUNTS.md`).

## Migrations

Each control and tenant schema carries a distinct `PRAGMA application_id`; opening one as
the other is refused. `schema_migrations` stores the version and SHA-256 checksum of the
embedded migration text. On every open the adapter verifies `user_version`, the
`schema_migrations` row, and the checksum; an edited, missing, newer or foreign schema is
`ErrIncompatibleSchema` before any DDL runs. Migrations run in one `BEGIN IMMEDIATE`
transaction, so concurrent starts agree. Control schema v2 appends the handoff audit
(`runtime_instances`, `handoffs`); tenant schema v2-v5 append the run queue, blobs/tasks,
plugin platform state and file manifest/snapshots; v6 adds approval provenance and
notifications; v7 adds the kernel session-row reads (`external_status`, `owner`,
`owner_epoch`, `lease_until`) and the partial `events_assistant_scan` index; v8 adds
`runs.read_watermark`; v9 adds the run-loadout pin columns
(`loadout_id`/`loadout_revision`/`loadout_generation`/`loadout_owner_epoch`); v10 adds
the placement model: `groups`, `session_placement`, `placement_sequence`,
`run_duration_samples`, `trigger_state`, and the `runs.group_id`/`runs.memory_bytes`
columns with their active/queued indexes; v11-v12 add the identity/auth tables and
durable bash jobs; v13 adds the stored model-settings override/history, encrypted
tenant secrets, MCP OAuth credentials/pending browser steps and MCP app contexts;
v14 adds account-level service API keys; v15 adds durable plugin action tasks.
Control schema v4 adds the tenant-scoped plugin inventory (`plugins`) and lifecycle
audit (`plugin_audit`). Control schema v5 adds `mcp_app_audit` (nullable
`tenant_id`/`session_id` for process-global catalogue/document rows, monotonic
`audit_id` cursor, tenant/app indexes) so the MCP app audit trail is exercised on
the SQLite-only kernel; the product reader keeps the reference semantics
(`tenant_id = ?` or `tenant_id IS NULL`, keyset `audit_id` cursor, bounded
`detail`). The number is branch-local: integration renumbers a migration if
another change claims the same version.

## CI

- SQLite is always compiled, so the default suite covers it:
  `go test ./internal/store/... ./internal/kernel ./cmd/keel`,
  `go build ./...`.
- There is no PostgreSQL test suite, no `pgtest` build tag and no
  `KEEL_TEST_DSN`: every store/kernel/placement/handoff/notify/approval/tasklog
  test runs on temporary liustack/sqlite files (issue #749 deleted the 53
  `*_pg_test.go` files and the PG seams; the architecture gate
  `internal/architecture/kernel_sqlite_only_test.go` fails if pgx is imported
  anywhere or the removed PG definition files reappear).
- Release builds are tag-free and ship the single `keel` archive; there is no
  PostgreSQL-only release artifact to keep under a separate size gate.
  `scripts/binary-size.sh` gates growth of `cmd/keel` and `cmd/runtime` per
  dependency change. `cmd/runtime` and the Docker image are SQLite runtimes now
  (no PostgreSQL service; a PostgreSQL DSN is refused).
- `cmd/runtime` is a SQLite runtime too (`-dsn sqlite:<path>` or default
  `$KEEL_HOME/data/runtime.db`; a PostgreSQL DSN is refused with
  `store.ErrBackendUnsupported`), and the Dockerfile/compose run it self-contained on
  a `/data` SQLite volume (`KEEL_DSN=sqlite:/data/runtime.db`), with no PostgreSQL
  service. `keel serve --project` serves the SQLite-mounted product graph, and
  `keel admin ... --project <dir>` opens the same project's SQLite control/tenant
  files (bootstrap, reset, tenant and quota commands). SQLite now carries the
  `usage_ledger` (tenant schema v36) so `cmd/runtime` and `keel admin usage` work on
  SQLite. The kernel's external-session seam (`kernel.ExternalStore`) is implemented
  by `SQLiteStore` (`internal/kernel/sqlite_external.go`), and the stale header claims
  that SQLite lacked placement admission/promotion or compaction tasks are corrected:
  claim-time admission lives in `sqlite_leases.go`, promotion in
  `internal/placement/sqlite.go`, and all compaction-task methods in `sqlite.go`.

## Runs, queue and leases

Tenant-local run rows live in the tenant file (`runs`). The schema stores
`tenant_id`, `session_id`, `status` (`queued|pending|running|done|failed`), `lease_until`,
`owner`/`owner_epoch`, `attempts`, `cursor_seq`, `pending_input`, `last_error`,
`queue_seq`, and the microsecond timestamps, with the claim, lease, pending-depth,
supervisor-keyset, and queued-FIFO indexes. `maxAttempts` is passed per `FinishRun` call
and is not persisted.

`EnqueueRun`, `RenewLease`, `FinishRun`/`FinishRunAfter`, `GetRun`, `RequeueRun`,
`CancelQueuedRun`, and `ParkRun` resolve exactly one tenant file. Each claim/lease
transition is one `BEGIN IMMEDIATE` transaction in that file: the authoritative
status/lease re-check and the `attempts+1` update are serialized by SQLite's writer lock,
so there is no `FOR UPDATE SKIP LOCKED` emulation and no unsafe read-then-write. A
takeover after lease expiry reports `Reclaimed`, increments attempts, and fences the old
attempt (`ErrStaleRun`); `FinishRunAfter` keeps the retryable-failure,
read-through, cursor and attempt-budget semantics.

`ClaimRun`, `CountPendingRuns`, and `ListSupervisorRuns` are global operator readers. In
the multi-file layout they explicitly scan the control catalog's
initialized tenant files: each file is read on its own and a claim is still one
single-file transaction; no transaction spans files. Global claim fairness merges each
file's oldest candidate by `(updated_at, tenant_id, session_id)`; the supervisor list
merges per-file pages and sorts/truncates, preserving the global top-N and keyset order.
Cost is one file read per initialized tenant per call (a SQLite multi-file limit). A missing
initialized tenant file fails the scan rather than being treated as an empty queue.

The kernel's fenced session-lease authority has an SQLite implementation
(`kernel.NewSQLite`); the supervisor event-JSON counters are implemented over
`json_extract` on the tenant event ledger. The kernel binds only SQLite: the legacy
control-database `PGStore`/`NewPGTestOnly` and `placement.PGStore`/`pgRunAdapter` are
deleted (issue #749), and placement is SQLite over the tenant files
(`internal/placement.SQLiteStore`, see "Placement" below). `keel serve` and
`cmd/runtime` wire only the SQLite implementations and report the capability
truthfully.

## Placement

`internal/placement.SQLiteStore` implements the `Store`/queue contract over the tenant
files (the legacy `placement.PGStore` is deleted): an admission, promotion, claim or duration write is one
`BEGIN IMMEDIATE` transaction through `Store.TenantTransaction`, so the tenant file's
writer lock (and the in-process per-file FIFO coordinator) serializes read-count-write
sequences. There is no advisory lock or `FOR UPDATE`. The tables are tenant schema v10:

- `groups` and `session_placement` (per-tenant unique group name,
  active/draining/retired status, monotonic `epoch`, `lease_until`, composite
  tenant/group FK).
- `runs.group_id` / `runs.memory_bytes` make the runs row the one active-run account:
  pending+running rows occupy a group slot, a queued row holds none, and the tenant
  quota sums across groups. A nullable `group_id` is an ungrouped legacy wake row.
- `placement_sequence` is the per-tenant FIFO key allocator.
  `run_duration_samples` feeds the ETA average (newest per-group window, then the tenant
  window); `trigger_state` is the scheduled-trigger catch-up cursor.
- `runs.group_id` has no composite FK: SQLite cannot add a single-column reference to a
  composite parent key. Every admission/claim re-checks the group row, groups are only
  retired (never deleted), so this is not blocking. A follow-up table-rebuild migration
  will add the FK.

The kernel's `user.message` wake is placement-aware without implementing placement: in
the same append transaction it turns a terminal (`done`/`failed`) run with a non-null
`group_id` into `queued` with a fresh `placement_sequence` key, exactly like
the sequence allocator. That prevents the wake from creating an active row
outside the gate (which could oversell the tenant quota). An executing or already-queued
run keeps its state; an ungrouped terminal run keeps the ungated `pending` wake.

`placement_sequence` is shared by the kernel wake and the placement store, so arrival
order is one fact per tenant file. The FIFO guard is the same as before: only the
guarded `queued -> pending` promotion makes a queued row claimable, and promotion runs
on release, settlement and the recovery sweep.

`Store.TenantQuery` is the read half (a WAL read with no writer slot); its first call
for a catalogued tenant cold-opens that tenant file and may create/migrate it, exactly
like `TenantTransaction`. `Store.QueuedTenants` uses the control catalog's initialized
tenant list, so the crash-recovery sweep only opens files that already exist.

## Blobs, byte usage and durable tasks

The tenant file carries the four blob tables (`blobs`, `blob_chunks`, `blob_refs`,
`resource_blobs`), the byte-usage ledger (`tenant_usage`), the durable task state machine (`tasks`) and the
task-event projection (`task_events`). UUIDs and JSON are TEXT; `sha256` and chunk bytes
are BLOB; every timestamp is INTEGER Unix microseconds; `tenant_id` leads every composite
primary/unique key and tenant-scoped index. `tenant_usage` is an append-only ledger with
an autoincrement row id instead of a tenant-led primary key, but every query still filters
`tenant_id`.

`resource_blobs` (tenant schema v30) pins identity-document image references
(`projects.logo`, `bots.avatar`) to blob rows and backfills existing documents;
the TTL sweeper excludes any blob named there even when `expires_at` is past.
`events_task_seq` (tenant schema v29) is a partial index over the six `task.*` ledger
kinds. It serves the task-projection staleness probe (`TaskLedgerSeq`), which compares the
projection's own newest sequence with the ledger's newest task sequence; both sides are
index lookups, so a read or write gate pays a bounded probe and a session rebuild runs
only when the projection is actually behind (jixoai/keel#137).

Blob admission preserves the reference rules: content dedupe is `(tenant_id, sha256)`;
`AddRef` inserts one row per `(blob, session, event_seq)` from a same-tenant *complete*
blob, so a replayed event cannot increment `ref_count` twice. The reference insert and the
counter update share `AddRef`'s own tenant transaction, serialized by `BEGIN IMMEDIATE`.
`AddRefTx` (the caller's-transaction form) runs in a tenant `SAVEPOINT`, so the kernel's
event append and its reference projection commit or roll back as one fact; a rejected
admission rolls back to the savepoint and leaves the outer transaction healthy.
The FK/KEY SHARE race cannot occur, and the composite FK still cascades on
delete. `CompleteBlob` marks the row and records `storage_bytes` (and
`image_bytes` for `image/*`) with the blob id as the dedupe key, exactly once. Thumbnail
state is `none -> pending -> ready|failed`, with `pending` rows listed in upload order and
conditional transitions so a late generator cannot overwrite a terminal state.

`ReleaseExpired`, `CASBlobExists` and `PendingThumbnails` are operator paths whose
the original SQL has no tenant predicate. In the multi-file layout they scan the catalog's
initialized tenant files one at a time; every per-file query still carries `tenant_id`,
and no transaction spans files. `ReleaseExpired` merges each file's oldest candidates,
cuts the global LIMIT, then re-verifies and deletes each tenant's share inside that file's
`BEGIN IMMEDIATE` transaction (refs -> metadata -> chunks), resolving shared thumbnails
as before. A crash therefore leaves each file internally consistent, but one sweep
is not atomic across tenants; a repeat sweep finishes the remainder.

Durable tasks keep the reference shape: plain TEXT `status` (no CHECK), the same five live
statuses, nullable owner/timestamps, and `state` as the legacy checkpoint envelope.
`CreateTask`/`SaveTask`/`ListTasks` and the task-event reads/writes are tenant-local;
`ReplaceTaskSessionProjection` deletes and rewrites one session's cards/events in one
transaction and refuses a row tagged with another tenant/session (the file holds exactly
one tenant's ledger). `ListChildTaskCardRows` is the tenant-local parent/child join with
the same `(updated_at, task_id)` keyset order.

`AddRefTx` is the caller's-transaction form of `AddRef`: the adapter's `Begin` is a
`SAVEPOINT`, and a rejected reference (an incomplete, foreign or already-swept blob)
rolls back to that savepoint and reports success with zero refs, leaving the
caller's tenant transaction healthy. `GetTenantQuota` / `SetTenantQuota`
(control-database quota rows) are not ported yet.

## Plugin platform state

Tenant schema v4 (appended; v1-v3 unchanged) adds `plugin_state`, `plugin_config` and
`plugin_dependency` to each tenant file. Their columns: `value` is TEXT,
`document` and `requires` are JSON TEXT, `state` is the assembly vocabulary, and every
`updated_at` is INTEGER Unix microseconds. `plugin_state` is keyed by
`(tenant_id, plugin_id, key)`, `plugin_config` and `plugin_dependency` by
`(tenant_id, plugin_id)`; `plugin_dependency_state` leads with `tenant_id`. Every query in
`internal/store/sqlite_plugin_platform.go` carries a `tenant_id` predicate and resolves one
tenant file; no plugin write spans files.

The serving graph builds the plugin platform over the core `*store.Store`:
`internal/pluginstore/storeadapter` implements `pluginstore.Store` over it (no pgx pool
exists), so the input rules (empty id/key, dependency vocabulary, `{}` default
document) live in one place. The memory adapter is unchanged. Conformance covers
memory and the adapter on a SQLite tenant file.

The plugin inventory (`plugins`) and lifecycle audit (`plugin_audit`) are control
schema v4: tenant-scoped rows in the control file, so a lifecycle write never opens a
tenant file and the manager's boot read does not initialize one. `Store.UpsertPlugin`/
`GetPlugin`/`ListPlugins`/`DeletePlugin`/`AppendPluginAudit`/`ListPluginAudit` are the
same API, and `keel serve` passes `harnessext.PluginPersistence(st)`
unconditionally. `TestLiteServePluginLifecycleSQLiteE2E` drives the product routes
(GET inventory, disable a bundled plugin, GET the durable audit row), stops and
restarts the process on the same project, and re-reads the disabled state and audit
row.

### Durable plugin action tasks (tenant schema v15)

Tenant schema v15 (appended; v1-v14 untouched) adds `plugin_action_tasks`: the
durable envelope for one mutating static-process-plugin call. The columns mirror
the reference table one-for-one — TEXT UUIDs/JSON, INTEGER Unix microseconds, and
the unique `(tenant_id, plugin_id, method, idempotency_key)` that makes enqueue
idempotent. A different payload under the same key stores both fingerprints and
is refused with the typed conflict; the row is never overwritten. The claim
index leads with `(tenant_id, state, created_at, id)`; the lease index covers
expired `running` rows for the startup reclaimer.

The single-winner claim is one `BEGIN IMMEDIATE` transaction on the owning
tenant file: SQLite's writer lock serializes claims across processes, and the
in-process per-file write coordinator serializes them inside this process. A
lost race returns no task; a task is never handed to a second owner. Lease
renewal, settlement and the `unknown` transitions use the same write slot, so a
stale owner's settle is refused by the `state`/`lease_owner`/`lease_expires_at`
predicate. The dispatcher and reclaimer live in `internal/pluginaction`; the
store adapter is `internal/pluginaction/storeadapter`. There is no in-memory
fallback: a build without the SQLite adapter cannot open the backend, and the
product graph never wires a process-local queue.

Expired `running` rows become `unknown` (never directly `pending`) and retain
`previous_owner` for audit. `Resolve` consults the plugin-owned idempotency
record on the *same task id key the dispatcher used*: a stored outcome settles
the row; no record returns a retry-safe task to `pending` only while the attempt
budget allows, otherwise the row fails with `attempts_exhausted` or
`outcome_unknown`. The reference SQL uses `FOR UPDATE SKIP LOCKED` for the same
transitions. `docs/PLUGINS.md` is the operator contract.

## Handoff audit

Control schema v2 (appended; v1 unchanged) adds `runtime_instances` and `handoffs` to
the control DB. They mirror the removed PostgreSQL `internal/handoff/schema/0001-runtime-handoff.sql`
(removed with PostgreSQL in issue #749): TEXT
UUIDs, INTEGER Unix-microsecond timestamps, the same primary keys, and the
`runtime_instances_by_status`, `handoffs_by_session` (partial, `session_id IS NOT NULL`)
and `handoffs_by_runtime` indexes. A handoff row carries `tenant_id` but is a
control-level audit row, not a tenant-file table: writing one never opens a tenant file
and no handoff transaction spans files.

`internal/handoff.NewRegistry(ctx, db, migrate)` runs on `storage.DB` over the
control file. The adapter-owned control schema v2 carries `runtime_instances`/
`handoffs`, so the registry runs no DDL itself and every query uses SQLite SQL with
explicit `int64` microsecond binding. `cmd/runtime` and `keel serve` build it from
`Store.ControlDB()`; no handoff path reaches a driver pool. Conformance covers memory
and SQLite, including restart durability, tenant-filter isolation and the upsert
lifecycle rules.

## File manifest and snapshots

Tenant schema v5 (appended; v1-v4 unchanged) adds `file_manifest` and
`session_snapshot` to each tenant file. Their columns are: `hash` and
`tree_hash` are the bare sha256 hex digest in TEXT, `path`/`session_id` are TEXT, `mode`
and `size` keep the original numbering, `updated_seq`/`seq` are INTEGER, and
`updated_at`/`created_at` are INTEGER Unix microseconds. `file_manifest` is keyed by
`(tenant_id, session_id, path)` and `session_snapshot` by `(tenant_id, session_id, seq)`;
`file_manifest_by_hash` leads with `tenant_id`. Every query in
`internal/store/sqlite_file_manifest.go` carries a `tenant_id` predicate and resolves the
owning tenant file; no manifest operation spans files.

The file plugin never holds a driver pool. `internal/fileplugin.NewStoreManifest`
implements the unchanged `fileplugin.Manifest` over the core `*store.Store`, and
`cmd/keel/serve.go` wires it (plus fork snapshots). The SQL preserves the contract:
the `updated_seq <=` upsert guard,
`ON CONFLICT DO NOTHING` snapshots, `updated_seq < maxSeq` stale cutoff,
`ORDER BY seq DESC LIMIT 1` reads and one transaction per upsert batch (batched in
chunks of 500). List order is pinned to byte order (SQLite `COLLATE BINARY`), matching the memory
adapter. The upsert statement loops inside one tenant `BEGIN IMMEDIATE`
transaction, rebuilds the stale sweep's `IN` list in chunks of 1000 and
keeps the strict cutoff. A malformed entry (empty path or invalid hash) is refused by the
adapter with the same `invalid_arguments` sentinel and leaves the projection untouched.
SQLite resolves the catalog row first: an unknown tenant fails closed with
`ErrNoTenant` (provision it with `CreateTenant`).

The shared conformance suite (`internal/fileplugin/conformance`) runs against the memory
manifest and the store adapter on a SQLite tenant file: eight groups including
byte-order listing and a mixed
valid+malformed batch that writes nothing. The SQLite tests add tenant-file isolation,
restart durability and concurrent writers; the adapter tests cover the v4 → v5 upgrade
and an ad-hoc v5 table refusal.

## Approval provenance and notifications

Tenant schema v6 (appended; v1-v5 unchanged) adds `approval_provenance` and
`notifications` to each tenant file, mirroring the reference table shapes.
UUIDs and JSON are TEXT, `validated`/`escape` are INTEGER 0/1, and every timestamp is
INTEGER Unix microseconds (nullable except `updated_at`). `approval_provenance` is keyed
by `(tenant_id, session_id, decision_id)` with `approval_provenance_by_session` leading
with `tenant_id`; `notifications` is keyed by `(tenant_id, notification_id)` with
`notifications_by_session` and the partial `notifications_due` index both leading with
`tenant_id`. The status CHECKs are the same closed sets as before.
`escape` is a reserved SQLite keyword, so the column keeps its name but is
written as a quoted identifier.

The packages' `Store` interfaces (`internal/approval.Store`, `internal/notify.Store`) and
their constructors are unchanged. `approval.NewSQLiteStore` and
`notify.NewSQLiteStore` are thin adapters over the core `*store.Store`; they hold no
pool and serve the SQLite tenant file. The SQL lives in
`internal/store/approval_provenance.go` and `internal/store/notification.go`, with local
row types and SQLite implementations in `sqlite_approval_provenance.go` and
`sqlite_notifications.go`.

SQLite keeps the exact previous semantics: `ON CONFLICT DO NOTHING` on the decision
and notification keys (first writer wins), `updated_at DESC, decision_id DESC` and
`created_at DESC, notification_id DESC` listing, the `deadline <= now` / claimed-but-
unrecorded due selection ordered by `deadline`, the ClaimPush compare-and-set, the
20/100 list-limit clamp, and the normalized JSON (`context` empty → `{}`, nil consumers
→ JSON `null`, nil push → SQL NULL). SQLite binds the same values as TEXT/INTEGER and
applies the same ordering and cutoff; a malformed stored consumer array fails the read,
while a malformed `context`/`push` degrades to empty (the previous scanners did
the same).

Two reads are global and cannot become one tenant-file query: `GetAny` (a
capability URL supplies only the notification id) and `ListDue` (the sweeper sees every
tenant). Their SQLite implementations scan the catalog's initialized tenant files one at
a time; every per-file statement still filters `tenant_id`, and no transaction spans
files. `ListDue` merges candidates by `deadline` and re-applies the global limit;
`GetAny` returns the first catalog-order match and has no deadline merge or limit.
An unprovisioned tenant fails closed with `ErrNoTenant`, like the other tenant-local
slices. Notification ids are UUIDs, so a cross-tenant duplicate is not a supported
state.

The shared conformance suite (`internal/approval/conformance_test.go` and
`internal/notify/conformance_test.go`) runs against the memory stores, the store adapters
on a SQLite tenant file. It pins
round trips, first-writer-wins Create, Save/unknown sentinels, tenant isolation, list
order/session filters/limits, status transitions (approval service) and due
selection/claim/reconciliation (notifications). The SQLite tests add two-tenant file
isolation, close/reopen durability and malformed-JSON reads; the adapter tests cover the
v5 → v6 upgrade and an ad-hoc v6 table refusal; `cmd/keel` adds a wiring test that
both services work with the SQLite backend.

## Kernel core session log and fenced leases

Tenant schema v7 (appended; v1-v6 unchanged) adds the kernel's session-row
reads: `external_status` (`''` for a native session), the fencing authority
columns `owner` / `owner_epoch` / `lease_until`, and the partial
`events_assistant_scan` index (`tenant_id, session_id, seq DESC` where
`kind = 'assistant.message'`, the SQLite counterpart of the kernel
migration 0002). Tenant schema v8 (appended; v1-v7 unchanged) adds
`runs.read_watermark INTEGER NOT NULL DEFAULT 0`, the attempt's proven read
point, kept separate from `runs.cursor_seq` exactly as the kernel keeps
`cursor_seq` and `read_watermark`. Tenant schema v9 (appended; v1-v8 unchanged)
adds the run-loadout pin: `loadout_id TEXT NOT NULL DEFAULT ''`,
`loadout_revision`, `loadout_generation` and `loadout_owner_epoch` (all
`INTEGER NOT NULL DEFAULT 0`), matching the kernel contract
0005 after their historical NULL normalization. Existing rows upgrade in place
and read as an unpinned run. The run fields the lease authority needs (`status`,
`attempts`, `cursor_seq`, `pending_input`, `last_error`,
`owner`/`owner_epoch`/`lease_until`) already exist from the tenant-local run
slice (tenant schema v2). The columns are now read *and written* by the lease
verbs under the same tenant-file writer lock.

Every build exposes `kernel.NewSQLite(*store.Store) (*SQLiteStore, error)`.
It implements the core `LogStore` seam: `BeginSession` (one live tenant-file
transaction; `Lease` and `ExternalState` answer from the session row that
transaction already read), `SessionTxn` `Append`/`AddBlobRefs`/`Dedupe`/
`FindToolCall`/`Commit`/`Rollback`, `LoadEvents`, `SaveCheckpoint`/
`LoadCheckpoint`/`CheckpointByRequest`, `FindDedupe`, `SessionExists`, the six
fenced lease verbs `ClaimLease`/`ClaimScope`/`RenewLease`/`FinishLease`/
`ReleaseLease`/`FindLease` (`internal/kernel/sqlite_leases.go`) and the
`RunPinStore` verbs `PinRunLoadout`/`ReadRunPin`/`RecordRead`
(`internal/kernel/sqlite_pins.go`).

Every supported call resolves exactly one tenant file. `BeginSession` opens a
`store.BeginTenantTransaction` handle: one `BEGIN IMMEDIATE` transaction with
`Query`/`QueryRow`/`Exec` and explicit `Commit`/`Rollback`/`Close`. The handle
holds the tenant-pool reference until it ends (released exactly once), and a
nil tenant is `ErrNoTenantScope` while an unknown tenant fails closed with
`ErrNoTenant` before a file is created. SQLite's writer lock is the
cross-process serialization point that a `SELECT ... FOR UPDATE` would provide
provides: two `BeginSession` calls on one session serialize before either reads
`next_seq`, so sequence allocation cannot duplicate and a rollback leaves no
gap. The read paths (`LoadEvents`, `FindDedupe`, `SessionExists`,
`LoadCheckpoint`, `CheckpointByRequest`, `FindLease`, `ReadRunPin`) use
`store.TenantRead`, a non-transactional WAL read, so the Lookup path stays
read-only and does not take the writer lock (matching PGStore's
non-transactional reads).

The lease state machine is PGStore's, including the error vocabulary
(`ErrLeaseLost`/`ErrLeaseExpired`/`ErrStaleEpoch`/`ErrLeaseHeld`/`ErrNoRunnable`/
`ErrNotFound`): the session row is the authority, the runs columns are a mirror
written only under the same transaction, a claim increments the session epoch
and the run attempt count, and lease expiry is strict (`lease_until < now`).
`FinishLease` applies the same outcome policy (`done` / requeue to `pending` /
`failed` after the attempt budget or a cancel), validates the owner+epoch token
first, and writes `cursor_seq = MAX(cursor_seq, req.Cursor)` and
`read_watermark = <proven read-through>` as independent monotonic columns (the
cursor is never folded into the watermark). A claim delivers
`Lease.ReadWatermark` from that column, so the successor can present unread
input last. `ReleaseLease` returns the run to `pending` while preserving unread
input and the read point. `FinishLease` also records the loadout identity the
attempt settled under in the same transaction as the settle
(`COALESCE(NULLIF(id, ''), loadout_id)` and the same zero-preserving rule for
revision/generation; `loadout_owner_epoch` is always refreshed), exactly
the reference `recordRunLoadoutLocked`. `PinRunLoadout` writes the claim's
snapshot id/revision under the session lock; a new claim clears the previous
owner's pin, generation and epoch. `RecordRead` writes the attempt's proven read
point monotonically (`MAX(read_watermark, watermark)`), so a killed attempt
leaves its read point for the successor and a delayed lower write cannot rewind
it. A session whose session authority says "expired" but whose run mirror still
says "running with a live lease" is refused (`ErrLeaseHeld`), and an external
session is never claimable. The `Found` predicate mirrors the reference:
`owner IS NOT NULL AND lease_until IS NOT NULL`.

A committed `user.message` wakes the session's run row in the SAME tenant
transaction as the append, so a crash between an append and any HTTP-layer
bookkeeping cannot strand the input. A run that already exists and is executing
stays `running` (its finish probe decides whether the input needs another
turn), a placement-queued run stays `queued`, and `pending_input` is set. A
terminal (`done`/`failed`) run with a non-null `group_id` is re-queued with a
fresh `placement_sequence` key exactly like the old `nextval` branch; the
kernel pre-reads the run row because SQLite cannot call a sequence from an
`ON CONFLICT` CASE. Anything else (including a terminal run outside a group)
becomes `pending`. An external session is never woken.

`AddBlobRefs` runs inside the same tenant transaction as the event. The
INSERT ... SELECT admits only a complete blob of this tenant, the
`(tenant_id, blob_id, session_id, event_seq)` primary key makes a replay or a
duplicated id a no-op, and `ref_count` moves only when the INSERT created the
row. SQLite's writer lock already serializes the transaction against the TTL
sweeper, so the savepoint/KEY SHARE race cannot occur; a deleted or
foreign blob simply selects nothing and the event still commits.

`ClaimLease` is the one global verb. SQLite is multi-file, so it fans out over
the control catalog's initialized tenant files
(`Store.ListInitializedTenantIDs`), reads each file's oldest claimable run under
one `now`, merges the candidates by `(updated_at, tenant_id, session_id)` and
claims the globally oldest inside that one file's `BEGIN IMMEDIATE`
transaction. There is no cross-file transaction: the candidate read is a hint
and the claim re-validates the full predicate (run state, session lease,
external mark) under the writer lock. Each attempt tries only its globally
oldest candidate; a candidate that lost its race makes the next attempt re-scan
(bounded, like PGStore's `claimScanAttempts`) instead of trying a staler entry
from an obsolete snapshot. The cost is one read per initialized tenant per
claim, the documented SQLite multi-file limit.

Unsupported, typed `storage.ErrUnsupported`: the engine facts SQLite does not
have (operator-scoped/RLS-bypass transactions, `LISTEN/NOTIFY`, cross-process
leases) plus any method not listed in the capability matrix. This is a
kernel-seam boundary, not a SQLite-serve claim:
`keel serve --project`, `keel admin --project` and `cmd/runtime` all run on the
SQLite core (a PostgreSQL DSN is refused with typed `store.ErrBackendUnsupported`).

Tests in `internal/kernel/sqlite_test.go`, `sqlite_leases_test.go`,
`sqlite_edge_wake_test.go`, `sqlite_pins_test.go` and
`sqlite_blobrefs_test.go` (default suite) cover begin/append/commit/load,
rollback without a sequence gap, dedupe replay through `Kernel.Commit`/
`Lookup`, newest-match tool-call lookup (JSON-escaped ids and a malformed row),
checkpoint upsert and request-ledger semantics, tenant isolation and unknown
sessions/tenants, close/reopen durability, concurrent appends serialized by
`BEGIN IMMEDIATE`, claim scope/find, renew and real/forced expiry, stale-token
rejection, expiry-takeover (`Reclaimed`, epoch and attempt accounting), the
finish outcome policy (`done`/requeue/failed/cancelled), the `inputSeqs`
read-through probe, the read-watermark/requeue regression (cursor 3 vs
watermark 1), cursor monotonicity, release, the global cross-tenant fan-out
(order, one claim per call, no double claim, external skip, expired-run reclaim,
lost-candidate rescan, missing initialized-file refusal), concurrent
single-winner claims, restart durability and cross-tenant lease isolation. The
edge-wake tests pin "append alone queues the run" (and the wake shares the
append transaction: rollback leaves no run), running/queued/external outcomes,
terminal grouped runs re-queueing with a fresh `placement_sequence` key
(`done`/`failed`), ungrouped terminal runs staying `pending`, mid-flight
re-queue and concurrent commits producing one run row. The placement suite
(`internal/placement/sqlite_test.go`, `wiring_sqlite_test.go`) covers claim
CAS, admission/promotion, group memory/slot and tenant quota limits, ETA
windows, restart durability, cross-tenant isolation and the deterministic
concurrency races (single-winner claims, each queue head promoted once under
concurrent release/promotion, two-group quota no-oversell). The wiring test
also drives the GatedCommitter through a real `kernel.SQLiteStore`. The pin tests
cover fenced `PinRunLoadout`/`RecordRead`, monotonic read records, kernel
fencing errors, restart durability, cross-tenant isolation and the settle
loadout (`FinishLease` id/revision/generation/owner epoch, zero values
preserving the pin, a new claim clearing it). The blob-ref tests cover
user/assistant/tool references, dedupe and duplicate-id no-ops, incomplete and
cross-tenant ignores, rollback, and TTL sweeper protection for a referenced
blob.
`internal/store/sqlite_tenant_transaction_test.go` covers the handle's
commit/rollback/close, use-after-close typing, refcounting across reopen and the
no-writer-lock read path; `sqlite_store_test.go` covers the initialized-tenant
catalog the global claim reads; `sqliteadapter/schema_v8_test.go` and
`schema_v9_test.go` pin the v7 → v8 and v8 → v9 upgrades. The deleted PostgreSQL
kernel suite was the full-contract reference; its SQLite-only tests now cover the
same contract (issue #749).

## Settings, secrets, MCP OAuth and app contexts (tenant schema v13)

Tenant schema v13 (appended; v1-v12 untouched) adds five tenant-local tables
whose original SQL lived in the catalog schema (removed with #749):

- `model_settings` (one row per tenant: `revision`, `document` TEXT JSON,
  `updated_at`) and `model_settings_history` (append-only; `document` is NULL
  for a reset, `source` is `stored`/`deployment`). The store API
  (`GetModelSettings`/`SetModelSettings`/`DeleteModelSettings`) is the
  one verbatim: the revision is derived over both tables so it never decreases
  across a reset, `expectedRevision` mismatch is the typed
  `*ModelSettingsConflictError`, and a reset with no override is
  `ErrNoModelSettings`. SQLite has no advisory lock; the read-derive-write runs
  inside one `BEGIN IMMEDIATE` tenant transaction (with the tenant's write slot
  held), so concurrent writers cannot both claim a revision. Reading an
  unprovisioned tenant answers found=false; writing one fails
  `ErrNoTenant`.
- `tenant_secrets`: `ciphertext` is BLOB AES-256-GCM ciphertext from the same
  `store.SecretBox`/`KEEL_SECRET_KEY`, bound to `(tenant, name)` as
  AAD; `preview` is the write-time mask. No plaintext column, response, log or
  error exists, and a deployment without a key (`nil` box) fails closed with
  `ErrSecretKeyMissing`. The CRUD API and the `/v1/settings/secrets` routes are
  shared across the surface; the route is enabled only when `KEEL_SECRET_KEY` is
  configured.
- `mcp_oauth_credentials` (AES-256-GCM `payload`, plaintext `scopes`/`expires_at`
  for operators, `version`) and `mcp_oauth_pending` (PKCE verifier, redirect and
  authorization URLs, expiry, consumed mark). The partial unique index
  `mcp_oauth_pending_one_active` keeps at most one active browser step per
  server, and a second start supersedes the first in the same tenant transaction.
  `FindMCPOAuthPendingByState` (the callback capability) and
  `PruneMCPOAuthPending` are global reads; on SQLite they scan the
  catalog's initialized tenant files one at a time, and no transaction spans
  files.
- `mcp_app_contexts`: one overwrite-only row per `(tenant, session, app)`, the
  same 64 KiB-per-document bound and JSON validation as before. The
  `mcp.apps.context` capability is mounted whenever the MCP app registry exists.

The MCP OAuth refresh lock is the one deliberate semantic difference: the old
PostgreSQL path used a session advisory lock across processes. SQLite's supported
profile is a single process, so `WithMCPOAuthRefreshLock` takes an in-process
FIFO keyed by `(tenant, server)`; it serializes concurrent refreshes in this
process and makes no cross-process claim (`CrossProcessLeases` stays false). The
`keel serve` sign-in endpoints are mounted only when `KEEL_SECRET_KEY`, an https
`KEEL_MCP_OAUTH_CALLBACK_URL` and `KEEL_ADMIN_KEY` are configured; otherwise the
shared routes answer their existing truthful 503. The `cmd/runtime` sign-in
surface runs on the same SQLite runtime; a PostgreSQL DSN is refused at startup
with `store.ErrBackendUnsupported` before any pool is opened.

Plugin inventory and lifecycle audit are control schema v4 (`plugins`,
`plugin_audit`), and `mcp_app_audit` joins them at control schema v5: every row
carries `tenant_id` (nullable for a process-global catalogue row), a lifecycle
or audit write never opens a tenant file, and a boot read does not initialize
one. The manager is wired with
the store persistence on both dialects, so install/enable/disable/uninstall/update
state and the audit trail survive a restart. The `/v1/plugins` lifecycle is
covered end-to-end by a serve-level SQLite test (disable a bundled plugin, read
the durable audit row, restart and re-read the disabled state).

## Supported / unsupported matrix

SQLite (liustack/sqlite) is the only engine; every surface below is implemented on it
and verified by `TestSQLiteSurfaceConformance`:

| Surface | SQLite |
|---|---|
| control DB / tenant catalog / readiness | yes |
| tenants + quota rows | yes (`tenants`, control v1; quota rows control v3) |
| sessions / events / checkpoints / submissions / task cards | yes (tenant file) |
| session fork fact + per-session checkpoint policy | yes (tenant sessions columns + `session_checkpoint_policies`, v19) |
| run queue and fenced kernel leases | yes (tenant file; `kernel.NewSQLite`) |
| blobs/chunks/refs, byte usage, durable tasks | yes (tenant file; `AddRefTx` uses a tenant SAVEPOINT) |
| placement admission/promotion | yes (`placement.SQLiteStore`) |
| handoff audit, notifications, approvals | yes (control/tenant files) |
| identity/accounts/bots/roles/grants/auth sessions | yes (tenant file) |
| Bot default thinking level + avatar fact | yes (tenant file v20: `bots.default_reasoning`, `bots.avatar`) |
| Bot media model facts | yes (tenant file v21, `media_models` TEXT default `'{}'`) |
| plugin platform state/config/dependency | yes (tenant file v4) |
| durable plugin action tasks | yes (tenant file v15; `BEGIN IMMEDIATE` claim) |
| plugin inventory + lifecycle audit | yes (control file v4) |
| MCP app audit trail (`mcp_app_audit`) | yes (control file v5; explicit tenant predicate + NULL-tenant global rows) |
| stored model settings + history | yes (tenant file v13) |
| encrypted tenant secrets | yes (tenant file v13; `KEEL_SECRET_KEY`) |
| MCP OAuth credentials/pending + refresh lock | credentials/pending yes (v13); lock in-process only, no cross-process claim |
| MCP app contexts | yes (tenant file v13) |
| command invocations (`commands.execute`) | yes (tenant file v17; requestId state machine; builtins run through the same seams) |
| transcript search/export | yes (tenant file; keyset page + `events_transcript_created`) |
| trigger catch-up cursor | yes (tenant file v10) |
| subagent-link / external-session projections | yes (tenant sessions columns, v17) |
| supervisor event-JSON counters | yes (`json_extract` over the tenant event ledger) |
| checkpoint pruning | yes (tenant file; projections only, events never deleted) |
| in-flight compaction task ledger | yes (tenant file v18; closed CHECK vocabularies) |

### Surface decisions (SQLite is the only engine)

Every surface has an explicit decision. The same table lives in
`internal/store/sqlite_capability_matrix.go` and is asserted by
`TestSQLiteSurfaceConformance` and `TestSQLiteSurfaceDecisionTableMatchesDocs`
(surface set plus status/reason/review date). `accepted-capability` means there
is no request route to refuse: the capability bit is false and startup logs the
reason. Review date: 2026-12-06. After the parity slice (change
keel-storage-mounts tasks 4.2-4.5) the default desktop flow has no
`accepted-501` product row: the engine facts SQLite lacks stay
`not-applicable`, and no PostgreSQL-only surface remains (issue #749 removed
PostgreSQL and the pgx dependency entirely; SSE wakes use liustack cdc/queue
Follow).

| Surface | SQLite decision | Reason | Review |
|---|---|---|---|
| transcript search/export | `implemented` | the serve graph wires SessionSearch/SessionExport; the SQLite form is a bounded keyset page over the tenant file (session_query_sqlite.go), with the transcript partial index and an explicit LIMIT on every read | 2026-12-06 |
| command invocation state machine | `implemented` | tenant table command_invocations (tenant schema v17); the requestId claim is one BEGIN IMMEDIATE read-or-upsert with an expired-lease CAS, and the lease is a row deadline renewed by the live executor, not a cross-process primitive | 2026-12-06 |
| command execution | `implemented` | the serve graph wires CommandInvocationStore on both backends; /v1/capabilities reports commands.execute=true and the route executes compact/skill/plugin commands through the same seams | 2026-12-06 |
| trigger catch-up cursor | `implemented` | tenant table trigger_state (tenant schema v10) with the monotonic upsert; the serve graph wires TriggerState so /v1/capabilities reports triggers.catchup=true and a restart replays the missed window | 2026-12-06 |
| subagent-link projection | `implemented` | the spawn-link columns live on the tenant sessions row (tenant schema v17) with the same idempotent write and re-point refusal | 2026-12-06 |
| external-session projection | `implemented` | the external marks are tenant sessions columns (tenant schema v17); GetSessionInfo reads that row and the projection/enqueue rules are the same closed vocabulary | 2026-12-06 |
| supervisor event-JSON counters | `implemented` | the counters evaluate the same resume.attempt/supervision.escalated predicates through json_extract on the tenant event ledger; no second table is introduced | 2026-12-06 |
| checkpoint pruning | `implemented` | the tenant-file DELETE reproduces the retention policy (count bound, TTL bound, newest anchor kept); events are never deleted | 2026-12-06 |
| in-transaction blob references (AddRefTx) | `implemented` | AddRefTx runs in a SAVEPOINT on the caller's tenant transaction; a rejected reference rolls back to the savepoint and leaves the outer transaction healthy, exactly like the savepoint contract | 2026-12-06 |
| operator-scoped (RLS bypass) transactions | `not-applicable` | SQLite has no RLS; the tenant file itself is the boundary, so there is no bypass escape hatch | 2026-12-06 |
| cross-process leases | `not-applicable` | the supported SQLite profile is one process; the in-process write coordinator plus SQLite's writer lock is the boundary (read-side cross-process wakes use cdc/queue Follow) | 2026-12-06 |
| Store.ControlDB() (control-level handle) | `implemented` | the control file is opened at boot and its Exec/Begin writes queue on the control FIFO | 2026-12-06 |

## Unsupported in this slice

The default desktop product flow no longer has an unsupported surface: the
transcript reads, command invocation state machine and execution, trigger
catch-up cursor, subagent-link and external-session projections, supervisor
event-JSON counters, checkpoint pruning, the in-flight compaction-task ledger
and `AddRefTx` are all tenant-file implementations (tenant schemas v10/v17/v18/v19/v20/v21
and the store's `sqlite_capability_matrix.go`). What remains is deliberate:

- **Engine facts SQLite does not have.** Operator-scoped (RLS bypass)
  transactions, `LISTEN/NOTIFY` and cross-process leases stay `not-applicable`;
  `Store.OperatorScoped` and `ListenNotifications()` keep their typed
  `ErrUnsupported` and the SQLite profile is explicitly one process (the in-process
  write coordinator plus SQLite's writer lock is the concurrency boundary).
- **Everything not listed in `internal/store/sqlite_backend.go`,
  `internal/store/sqlite_jobs.go`, `internal/store/sqlite_product_io.go`,
  the `sqlite_*.go` tenant-file implementers or `internal/kernel/sqlite.go`.**
  Those methods return `ErrUnsupported`; none runs raw SQL outside the SQLite
  adapter.

The SQLite product graph (`keel serve --project`, SQLite storage) is the default
deployment, `keel admin ... --project` opens the same SQLite files for
bootstrap/reset/tenant/quota, and `cmd/runtime` runs the same SQLite kernel
(`kernel.NewSQLite`, SQLite placement, SQLite handoff, usage_ledger v36). A
`-dsn postgres://...` is refused at startup with `store.ErrBackendUnsupported`
before any pool is opened, not a request-time 500. The legacy `keel admin` path
without `--project` resolves the global mount document the same way.

The decision table above is authoritative: a surface not listed there is
`ErrUnsupported` by default, and the conformance test fails if a listed status
and its observable behavior diverge. Engine-level failures are fail-closed:
a sync/I-O failure latches the file (see "Sync/I-O failure is fail-closed"),
and a WAL over the configured limit triggers a bounded RESTART checkpoint.

## Attribution

github.com/liustack/sqlite is MIT; the SQLite engine itself is public domain. License
texts: `third_party/liustack-sqlite-LICENSE` and `third_party/sqlite-PUBLIC-DOMAIN`.
