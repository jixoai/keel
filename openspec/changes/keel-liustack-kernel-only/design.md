# Design: keel-liustack-kernel-only

## 1. Core storage invariant

`storage.core_mount` MUST be an `engine = "sqlite"` mount. `storageengine.ValidateMounts`
is the single config-level authority: after resolving `core_mount` it checks the
declared engine and returns `ErrPostgresCoreMount` for a postgres core. The loader
wraps it in `deploymentconfig.Error` with key `storage.core_mount`, so `keel serve`,
`keel start`, `keel daemon`, `keel admin` and `keel storage` fail at config load
before any file/schema/connection is touched. `storagemount.Open` and
`storagemount.StoreConfig` also refuse a postgres core with the same sentinel
(defense in depth for programmatic callers). The old PG core schema bootstrap
(`ensureCoreSchema`) is deleted; non-core PG mounts still use the external mount
provider path (`probePostgres`, `pluginstorage.NewPostgres`, board PG adapter).

## 2. Kernel boot: SQLite only

- `cmd/keel/serve.go` has no backend branch: it always constructs
  `newSQLiteKernel` (`kernel.NewSQLite`). After the store opens it verifies
  `st.Backend() == store.BackendSQLite` and returns a typed error otherwise; the
  legacy `serveOptions.DSN` path is retained only for embedding/tests and can only
  open SQLite.
- `cmd/runtime` becomes a SQLite (liustack/sqlite) runtime:
  `-dsn`/`KEEL_DSN` accepts `sqlite:<path>`; an empty value defaults to
  `$KEEL_HOME/data/runtime.db` (or `-cas` adjacent `runtime.db`); a PostgreSQL DSN
  is refused with `store.ErrBackendUnsupported` before any pool is opened. It uses
  `kernel.NewSQLite` + `kernel.WithSQLitePlacementAdmission`, and
  `placementwiring` selects `placement.NewSQLiteStore`.
- `Dockerfile` keeps the static `CGO_ENABLED=0` build of `./cmd/runtime` but the
  image is now a self-contained SQLite runtime: `KEEL_DSN` defaults to
  `sqlite:/data/runtime.db`, `/data` is a writable volume (distroless nonroot), and
  no PostgreSQL client/service is required. `docker-compose.yml` drops the
  `postgres` service and sets the SQLite DSN.
- `internal/kernel/pg.go`: `NewPG` is renamed `NewPGTestOnly` and documented as a
  legacy test-only seam (PostgreSQL integration tests still pass `KEEL_TEST_DSN`).
  production code from calling it without failing the architecture gate
  (`TestProductionKernelBootUsesOnlySQLite`). `internal/placement/wiring` refuses a
  non-SQLite store with the typed `store.ErrBackendUnsupported` sentinel, so the PG
  placement store is no longer reachable from boot.
- `cmd/keel/daemon.go` drops its direct `pgxpool` DSN parse; core config validation
  already rejects PG cores at load time.

## 3. Session-event wakeup via liustack cdc/queue

### Why cdc + queue.Follow (and not Consume)

`cdc.Watch(ctx, db, "events")` installs AFTER INSERT/UPDATE/DELETE triggers on the
tenant file's `events` table in the same transaction as each row write. The trigger
writes one queue message per change; a rolled-back transaction leaves no trigger row
and no message. `queue.Consume` with a named subscription delivers each change to
exactly one process/subscriber; SSE requires the opposite: **every** serve process
must receive every change so it can push to its own connected browsers. That is
exactly `queue.Follow` semantics (each process reads every retained message in
commit order; local writes wake immediately via the driver's per-file signal,
other-process writes arrive in ~0.1s via the driver's built-in PRAGMA
data_version poller). `cdc`'s queue retains changes 10 minutes, so `Follow` can
also return `queue.ErrGap` when a reader falls behind or the file is restored;
we reset to `Last` and emit a coarse wake (SSE handlers re-read the event ledger,
never the queue message payload).

### Connection / authorizer

The runtime tenant pool has an authorizer (tenant guard) and a queue needs a
plain connection (the driver refuses an authorizer for queue SQL and the tenant
guard denies DDL for queue tables/triggers). Each per-tenant watcher therefore
opens its own dedicated `*sql.DB` over the tenant file via
`sqliteadapter.OpenCDC` (connector with `LimitAttached=0` and the same DSN
pragmas — WAL, busy timeout, foreign keys, synchronous — but **no authorizer** and
no `WithDefensive`, so `cdc.Watch` can create its `_liustack_*` queue tables and
the `_liustack_cdc_*` triggers). This handle is library-internal: it is never
handed to a Store callback, never executes Store SQL, and only `cdc`/`queue`
statements run on it. The watcher also holds the tenant-pool reference for its
lifetime so the LRU cannot evict/close the file underneath it.

Trigger names/options are identical in every process (same `cdc.Watch` call with no
options: all ops, primary key columns `tenant_id, session_id, seq`), which the
driver requires because the last `Watch` wins. Existing tenant guard triggers are
untouched (`refreshGuardTriggers` only drops `keel_guard_*`/`keel_tenant_meta_*`),
and `verifyTables` treats extra `_liustack_*` tables as allowed.

### Routing and lifecycle

- One watcher per tenant, reference-counted by session subscribers. On the first
  subscriber: open the CDC handle, `cdc.Watch("events")`, `q.Last`, launch
  `q.Follow`. On ready, publish one coarse wake to every subscriber of the tenant
  (closes the window between subscription registration and `Last`; a commit in
  that window is either in the handler's initial read or covered by this wake).
- Each `Follow` callback decodes each message (`cdc.Decode`) and reads the event
  primary key from `New` (or `Old`); `tenant_id`/`session_id` route the wake to that
  session's capacity-1 coalescing channels. `cdc.ErrChangesLost` (migration dropped
  and recreated the table, triggers repaired) and `queue.ErrGap` wake all of the
  tenant's subscribers. `queue.ErrStopped`/other errors stop the follower; the
  watcher retries `Watch` with bounded backoff (and signals coarse wakes on
  recovery).
- Removing the session in-process bus (`event_bus.go`, `PublishSessionEvent`) means
  every wakeup — same-process and cross-process, Store API, kernel Commit, raw SQL,
  other `sqlite3` writers — travels through the same cdc trigger + Follow path.
  Same-process latency is the driver's write signal (tens of microseconds after
  commit plus handler read), cross-process latency is the driver's ~0.1s poller.
- `Store.Close` stops every watcher before closing tenant pools (cancel context,
  wait for Follow to return, close CDC handle, release pool ref).

### Why identity SSE keeps the data_version probe

Identity invalidation (`GET /v1/identity/events`) is a coarse `all` fact emitted
when any of many identity tables (accounts/roles/profiles/bots/team_bots/grants/
permissions/auth sessions/plugins) changes. Watching every table with `cdc.Watch`
would add triggers and a queue message to every identity row write (and plugin
inventory lives in the control file, another watcher), while the stream only needs
"this tenant changed". The existing single `PRAGMA data_version` probe per tenant
file (200ms poll, reference-counted with session subscribers previously) is a
coarse file-change detector that fits this surface; it stays in
`internal/store/tenant_watch.go` for `SubscribeIdentityEvents` only (decoupled
from session SSE). This is the documented deliberate exception; session SSE — the
per-row, latency-sensitive surface — is cdc/queue.

## 4. SQLite kernel completeness

- `internal/kernel/sqlite.go` header comments claim placement admission/promotion
  and compaction tasks return `ErrUnsupported`; they do not: claim-time placement
  admission lives in `sqlite_leases.go` (`WithSQLitePlacementAdmission`,
  `store.AdmitPendingRunAtClaimTx(..., sqlite=true, ...)`), placement promotion in
  `placement.SQLiteStore` (`sqlitePromoteQueuedTx`, `PromoteQueued`, `ReleaseRun`),
  and all six compaction-task methods are implemented in `sqlite.go`
  (`Save/Load/List/Delete/PruneCompactionTasks`, tenant schema v18) with tests.
  Comments are corrected; no ErrUnsupported remains reachable for these surfaces.
- The real missing LogStore seam is `ExternalStore` (external-session marks). Add
  `SQLiteStore` implementations in `sqlite_external.go` delegating to
  `store.Store`'s SQLite-backed external methods, mapping `store.ErrExternalConflict`
  to `kernel.ErrExternalConflict`; compile-time assertions in `pin.go` include
  `*SQLiteStore`.
- `cmd/runtime` records provider token usage through `usage.Recorder` →
  `Store.AppendUsage`. SQLite has no usage ledger yet. Add tenant schema **v34**
  `usage_ledger` (same columns as PostgreSQL: tenant/session/request PK,
  provider/model/tokens/status/created_at as INTEGER microseconds) and implement
  `AppendUsage`/`SumUsage` SQLite branches with the same `settled` upgrade-only-
  from-`unaccounted` semantics. This closes the last runtime SQLite store gap.

## 5. Residuals / trade-offs

- `PGStore`/`NewPGTestOnly`, `placement.PGStore`, and the PostgreSQL `internal/store`
  backend remain compiled for the existing PG integration test suite (`KEEL_TEST_DSN`)
  and are not reachable from any production boot path (architecture gate enforces).
  Removing them entirely is a follow-up once PG integration tests are ported to the
  external mount provider fixtures.
- `cmd/runtime` with SQLite is single-process per file for the supported profile;
  the handoff coordinator's position/marker JSON logic on SQLite inherits that
  limitation (documented in docs/SQLITE.md). The two-process handoff test now uses
  one SQLite tenant directory through separate OS processes (which is supported by
  SQLite WAL for row visibility; kernel leases remain file-level serialized by
  SQLite's writer lock; existing DDL writer constraints documented).
- `cdc.Watch` adds one queue message write per event row inserted (write
  amplification). `events` is append-heavy; accepted because Owner mandated
  liustack advanced capabilities over self-built probes, and cdc docs measure the
  cost (~44% fewer rows/s at 64 writers). Can be narrowed later (e.g. watched
  session-change table) without changing the subscription contract.
- Site citations whose target lines moved in touched Go files must be repointed
  (and the citation lock updated only after each anchor is confirmed).
