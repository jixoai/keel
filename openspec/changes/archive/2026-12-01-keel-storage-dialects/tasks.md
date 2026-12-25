# Tasks: keel-storage-dialects

> **Reconciliation 2026-12-01 (after `keel-runtime-architecture`):** 3.1/3.2/
> 3.4/3.5/3.6 are implemented in the archived runtime change. Evidence:
> tenant v12/control v3 migrations, the SQLite Store surface and typed
> `ErrUnsupported` matrix in `docs/SQLITE.md`; `TestLiteServeFullGraphSQLite`
> (combined tags); released lite RSS 44,416 KB; daemon idle restart 0.195s.
> The remaining real work is 4.1-4.4 below.

## 1. Contract extraction (Phase 0, PG only)

- [x] 1.1 Add the low-level storage contract: `DB`, `Tx`, `Conn`, `Rows`,
      `Row`, `Result`, capabilities and normalized errors.
      Evidence: `internal/store/storage/storage.go` (no driver import) defines
      the interfaces, `Capabilities`/`Require` and `ErrNotFound`/`ErrConflict`/
      `ErrTransient`/`ErrUnsupported`; `internal/store/contract.go` re-exports
      the sentinels so existing `store.ErrNotFound`/`ErrConflict` callers keep
      working.
- [x] 1.2 Implement the PostgreSQL adapter over `pgxpool`; move pgx error
      classification into the adapter.
      Evidence: `internal/store/pgadapter/pgadapter.go` wraps
      `*pgxpool.Pool`, `*pgxpool.Conn` and `pgx.Tx`; `Classify` maps
      `pgx.ErrNoRows`→`ErrNotFound`, `23505`→`ErrConflict`,
      `40001`/`40P01`/`55P03`→`ErrTransient` and preserves the driver cause in
      the chain. Capabilities declare durable/migrations/RLS/leases/notify.
- [x] 1.3 Refactor `internal/store` fields and helpers to the contract; replace
      `pgx.ErrNoRows`/exported `pgx.Tx`/`pgx.Row` where the contract carries
      them. Keep `Pool()` as an explicit PostgreSQL-only escape hatch for now.
      Evidence: `Store.pool`/`lockPool`/`tenantPool` are `storage.DB`; all 66
      `pgx.ErrNoRows` comparisons now use `ErrNotFound`; `TenantTx`,
      `AddRefTx`, the scan helpers, `taskCardQuerier`/`ownershipQuerier`, the
      model-settings/bootstrap/bot lock helpers, `execRetry` and
      `adoptLegacyPluginRowsTx` take contract types. Remaining pgx use is the
      PostgreSQL-only boot/migration/RLS code plus the narrow escape hatches in
      `internal/store/pgx_escape.go` (`Pool()`, `Acquire()`, `lockPoolPG`,
      `pgxTx`, `pgxConn`), `tasks.go` `SendBatch`, `mcp_oauth.go` advisory locks,
      and the real-PG kernel adapter (`pgadapter.WrapTx` in
      `internal/kernel/pg.go`). `Pool()`/`Acquire()` fail closed with
      `ErrUnsupported` when no pgx pool exists; the MCP OAuth lock requires the
      `CrossProcessLeases` capability.
- [x] 1.4 Add tests for error normalization, transaction rollback/commit and
      capability refusal.
      Evidence: `internal/store/storage/storage_test.go`
      (`TestCapabilitiesRequire*`, `TestNormalizedErrorsAreDistinct`);
      `internal/store/pgadapter/pgadapter_test.go` (`TestClassify`,
      `TestClassifyPreservesCause`, `TestPostgresCapabilities`,
      `TestTxCommitAndRollback`, `TestTxSavepointRollback`,
      `TestQueryRowNormalization`); `internal/store/contract_test.go`
      (`TestMCPOAuthRefreshLockRefusesNonLeaseBackend`,
      `TestAcquireRefusesNonPostgresBackend`). Run:
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable go test -count=1 ./internal/store/...`
      → store 24.918s, pgadapter 0.481s, storage 0.330s, exit 0.
- [x] 1.5 Run the full existing PG suite unchanged: `go test -p 1 ./...`,
      real-PG `cmd/keel`/`harnessapi`/`boardintegration`, placement, toolauth.
      Evidence (all exit 0):
      - `go test -count=1 ./internal/store` → ok 0.260s (no DSN; PG tests skip)
      - `KEEL_TEST_DSN=… go test -count=1 -p 1 ./internal/store ./cmd/keel
        ./internal/harnessapi ./internal/placement ./internal/toolauth` →
        store 23.000s, cmd/keel 32.420s, harnessapi 39.922s, placement 7.620s,
        toolauth 13.305s
      - `KEEL_TEST_DSN=… go test -count=1 -p 1 ./internal/store/...
        ./internal/boardintegration ./internal/kernel ./internal/superagentstore
        ./internal/notify ./internal/approval ./internal/handoff
        ./internal/httpapi` → boardintegration 36.513s, kernel 29.001s,
        handoff 15.418s, httpapi 15.788s, others ok
      - `go test -count=1 ./...` → exit 0 (full non-PG tree green)
      - Pre-existing flake observed twice in `internal/gateway`
        `TestRequestTimeoutCancelsAndReturnsDeterministicError`
        ("initialize (1) timed out after 50ms"). `git diff --name-only
        b690a260 -- internal/gateway` is empty; isolated 100× on unmodified
        origin/main b690a260 passes, but 6 parallel stress workers reproduce the
        identical failure on b690a260 (worker 5: 200 runs, same message). Not a
        refactor regression.
- [x] 1.6 Evidence: exact commands/exit codes, PG-only; no SQLite claim.
      Evidence: gates above are all PostgreSQL; no SQLite driver, schema,
      migration or adapter was added. `gofmt -l ./internal/store` empty;
      `go vet ./internal/store ./cmd/keel` exit 0. No SQL text or schema
      changed in this slice (`schema.sql` untouched).

## 2. Board SQLite adapter (Phase 1)

- [x] 2.1 Implement `sqliteadapter` for board `store`/`syncstore`/`audit`/
      `automation`/`log` with adapter-owned migrations, WAL, busy timeout,
      foreign keys and `BEGIN IMMEDIATE` writes.
      Evidence: delivered by `github.com/jixoai/keel-board v0.2.0`
      (commit `7813e4da67234920fb710f60fec76b5221513d7a`); packages
      `sqliteadapter`, `sqliteadapter/logstore`, `sqliteadapter/schema`,
      `sqliteadapter/db`. Board repo `docs/SQLITE-EVIDENCE.md` records
      `go test -count=1 ./...` (SQLite-only and PG) and `-race` exit 0.
- [x] 2.2 Declare capabilities truthfully (`Durable`, `Migrations`,
      `CrossProcessLeases=false` unless implemented, `ListenNotify=false`).
      Evidence: `sqliteadapter/capabilities.go` and
      `sqliteadapter/logstore/capabilities.go` declare
      `{Durable:true, Migrations:true, CrossProcessLeases:false,
      ListenNotify:false}` and expose `DeclaredCapabilities()` for a pre-open
      gate; `pgadapter` declares `CrossProcessLeases:true`.
- [x] 2.3 Run `conformance.RunStorage` against memory, PG and SQLite; add
      cross-tenant and concurrent-writer tests.
      Evidence: board repo `conformance.RunStorage`, `pgadapter` and
      `sqliteadapter` conformance tests, and `docs/SQLITE-EVIDENCE.md` command
      `go test -count=1 -run 'TestStorageSQLite|TestSQLiteBoundary' -v
      ./sqliteadapter/` exit 0 (`TestStorageSQLite` PASS).
- [x] 2.4 Wire explicit adapter selection in `cmd/board` and the Keel board
      mount; unsupported required capabilities fail with `ErrUnsupported`.
      Evidence: board `cmd/board` has `--store auto|postgres|sqlite` and
      `--profile cluster|single` with a pre-open `DeclaredCapabilities` gate.
      Keel: `internal/boardintegration/storage.go` resolves
      `Backend`/`Profile`, refuses unknown or mixed configuration, and checks
      `DeclaredCapabilities` before opening; an empty backend is never defaulted
      to PostgreSQL (only scheme/keyword-DSN/path inference, otherwise typed
      `ErrNotConfigured` and a disabled mount). `cmd/keel/board.go` exposes
      `KEEL_BOARD_BACKEND`, `KEEL_BOARD_PROFILE`, `KEEL_BOARD_DSN`,
      `KEEL_BOARD_SQLITE_PATH` and `KEEL_BOARD_SQLITE_BUSY_TIMEOUT`; it does not
      inherit `KEEL_DSN`. Libpq keyword DSNs are PostgreSQL; plain SQLite paths
      with `=`/whitespace/`?`/`#` are refused.
      Cluster/SQLite is refused before file creation with
      `storage.ErrUnsupported: cross_process_leases`.
- [x] 2.5 Board SQLite smoke: start, write/read, restart, durability; PG suite
      remains green.
      Evidence: board repo `board serve --store sqlite --profile single` smoke
      (post, shutdown, `board rebuild`) is recorded in
      `docs/SQLITE-EVIDENCE.md`. Keel mount:
      `TestSQLiteBoardStorageMountAndRestart` opens all four stores on one
      file, checks 0600 and tenant isolation, restarts, and re-reads the task;
      `TestSQLiteBoardMountServesTaskAndRestarts` mounts the full Surface over
      HTTP (Keel identity on PG), creates/reads a task, restarts on the same
      file, re-reads it, and proves cross-tenant isolation plus the SQLite
      owner-reconciler repair. Untagged and `-tags keel_board_sqlite` PG
      regressions are in `evidence/phase-1-keel-board-mount.md`.
- [x] 2.6 Evidence in the board repo and Keel board-mount tests.
      Evidence: board `docs/SQLITE-EVIDENCE.md`; Keel
      `openspec/changes/keel-storage-dialects/evidence/phase-1-keel-board-mount.md`
      with exact commands/results.
- [x] 2.7 Keel board mount consumes the storage contract, not concrete
      adapters: `internal/boardintegration` exposes narrow `LogStorage`,
      `SyncStorage`, `AuditStorage` and `AutomationStorage` interfaces (all
      satisfied by both dialects); `Surface`, `syncManager` and
      `ChannelOwners` no longer name `*pgadapter.*` or `*pgstore.LogStore` in
      their fields/signatures. The superagent path still receives only
      `boardplugin.Service`; the architecture test forbids direct
      pgadapter/sqliteadapter imports from `internal/superagentplugin`.
      The SQLite backend is board-only: Keel's identity, `superagentstore`,
      sync-entry configuration and RLS remain PostgreSQL (`pluginstore` is
      superseded by the 3.3 both-dialect slice below).
      The board SQLite file is opened only by `sqliteadapter` (0600, WAL,
      tenant predicates) and never by keel's pgx path or pool. The default
      binary stays PostgreSQL-only; SQLite is compiled with
      `-tags keel_board_sqlite` to respect the binary-size budget.

> Scope note: this change now wires the **board** mount. It does not claim core
> SQLite session/event/plugin storage; section 3 (Phase 2) remains the owner of
> that claim and is untouched.

## 3. Core SQLite minimal runtime (Phase 2)

- [x] 3.1 SQLite schema/migrations for tenant, session, event, checkpoint, run,
      blob and task paths; adapter-owned, idempotent.
      **Progress (core subset, feat/storage-sqlite-core):** adapter-owned v1
      migrations (`internal/store/sqliteadapter/schema.go`) implement the
      required multi-file layout. Control DB: `schema_migrations`, `tenants` +
      `tenant_databases` (cell, database_file, initialized). Per-tenant/cell DB:
      `schema_migrations`, `tenant_meta`, `sessions`, `events`, `checkpoints`,
      `checkpoint_requests`, `submissions`, `task_cards`. Sessions/events/
      checkpoints/tasks/submissions for one tenant share that tenant file, so
      every supported transaction is atomic; no transaction spans files. The
      two schemas carry distinct `PRAGMA application_id` values and refuse
      cross-opening. UUID/JSON are TEXT; every `*_at` is INTEGER Unix
      microseconds; tenant_id leads primary keys and supported indexes.
      `user_version` migrates forward only; `BEGIN IMMEDIATE` serializes
      concurrent migration; `schema_migrations` stores a SHA-256 checksum of the
      embedded migration text and is verified on every open (missing/edited
      ledger is `ErrIncompatibleSchema`). Restart is idempotent.
      `tenant_databases.initialized=1` plus per-file `tenant_meta` refuse a
      missing/empty or mis-cataloged initialized tenant file instead of
      creating a fresh one. The default tenant directory is control-specific
      (`<control-db-path>.tenants`); tenant connections are capped at 2 and use
      ~2 MiB page cache per connection.
      **Progress (runs/queue/lease subset, feat/storage-sqlite-runs):** tenant
      schema v2 (appended, v1 untouched) adds `sessions.state_owner` (default
      `'keel'`) and the `runs` table used by `internal/store/runs.go`,
      `resume.go`, `ready.go` and `supervision.go`: `tenant_id`, `session_id`,
      `status`, `lease_until`, `owner`/`owner_epoch`, `attempts`, `cursor_seq`,
      `pending_input`, `last_error`, `queue_seq`, `created_at`, `updated_at`;
      PK `(tenant_id, session_id)`, no status CHECK (mirrors PG's TEXT status),
      INTEGER Unix-microsecond times, TEXT UUIDs. Indexes: `runs_claim`
      (tenant,status,updated_at), `runs_lease_reclaim`
      (tenant,status,lease_until), partial `runs_pending_depth`
      (tenant,status where pending), `runs_supervisor`
      (tenant,updated_at,session_id), partial `runs_queued_fifo`
      (tenant,queue_seq where queued). `maxAttempts` is deliberately not a
      column: PG passes it per FinishRun call and never persists it.
      `queue_seq` is reserved for placement admission/promotion (not in this
      slice); the methods only order claims by updated_at. v1→v2 upgrade is
      covered by `TestTenantSchemaUpgradesFromV1` (old sessions become
      `state_owner='keel'`, `runs` exists, `user_version=2`, and the v2
      `schema_migrations` checksum row is recorded).
      **Progress (blobs/tasks subset, feat/storage-sqlite-blobs-tasks):** tenant
      schema v3 (appended, v1/v2 untouched) adds the PostgreSQL-shaped `blobs`,
      `blob_chunks`, `blob_refs`, `tenant_usage`, `tasks` and `task_events`
      tables. Blob rows keep the `(tenant, sha256)` dedupe key, storage/lane
      classes, ref-count, completeness, expiry and thumbnail lifecycle; chunks
      are 64 KiB rows keyed `(tenant, blob, seq)`; refs are unique per
      `(blob, session, event seq)` with a composite FK to blobs. `tenant_usage`
      carries the two byte facts with the partial dedupe index; `tasks` mirrors
      the durable state machine (plain TEXT status, nullable timestamps,
      `state` for shape parity) and `task_events` is the task projection keyed
      `(tenant, session, seq)`. All times are INTEGER Unix microseconds and
      every composite key/index leads with `tenant_id`; `tenant_usage` uses an
      append-only row id but every query still filters `tenant_id`. v2→v3 is
      covered by `TestTenantSchemaUpgradesFromV2`; an ad-hoc v3 table is refused
      by `TestTenantSchemaRefusesAdHocV3Table`. The `cell` column is still
      `'default'` (per-cell routing remains for 3.3-3.5).
      Evidence: `go test -count=1 -tags sqlite ./internal/store/...` → store
      3.316s, pgadapter 0.359s, sqliteadapter 0.814s, storage 0.293s; new
      adapter migration/refusal tests plus the existing no-duplicate-object
      restart test in `sqliteadapter_test.go`.
      Evidence (all exit 0): `go test -count=1 ./internal/store/sqliteadapter/...`
      → ok; restart, foreign-file, newer-version, checksum-mismatch,
      missing-ledger, v1→v2 upgrade, control-vs-tenant identity, WAL,
      foreign_keys, busy_timeout→ErrTransient, sub-ms busy rounding,
      synchronous=NORMAL/FULL/OFF-refusal, connection/cache bounds,
      concurrent-migration, savepoint and no-PostgreSQL-constructs tests are in
      `sqliteadapter_test.go`.
- [x] 3.2 Implement the corresponding `Store` methods with explicit tenant
      predicates; unsupported operations return `ErrUnsupported`.
      **Progress (core subset, feat/storage-sqlite-core):** control-only
      methods: `CreateTenant`/`CreateTenantReport`/`GetTenant`/`TenantExists`
      (tenant + catalog written in one control transaction). Tenant-file
      methods (all SQLite-specific SQL; every query carries tenant_id):
      `CreateSession`/`GetSessionOwnership`; `AppendEvent`/`AppendEventDedup`/
      `LoadEvents`/`LatestEventSeq`; `SaveCheckpoint`/`LoadCheckpoint`/
      `CheckpointByRequest`; `UpsertTaskCardRow`/`GetTaskCardRow`/
      `GetTaskCardRowByID`/`ListTaskCardRows`/
      `ListTaskCardRowsInCreationOrder`; `CreateSubmission`/
      `GetSubmissionByRequest`/`ListSubmissions`. Only the control file opens
      at boot; tenant files open lazily through a reference-counted LRU
      (default max 16 open, 5m idle) and unknown tenants fail with
      `ErrNoTenant` without creating a file. SQLite `CheckReady` probes the
      control DB/version only, so readiness never waits for tenant, MCP, skill,
      plugin or sidecar discovery. Everything else reaches a failClosedDB and
      returns `ErrUnsupported` (never PostgreSQL SQL on SQLite). `ApplyRLS`,
      `TenantScoped`/`OperatorScoped`, `Pool()` and `Acquire()` fail closed;
      capabilities are Durable/Migrations=true, RLS/leases/notify=false. PG SQL
      is untouched; `LatestEventSeq` is new and implemented on both backends.
      Plugin execution is not implemented; durable plugin tasks can use the
      existing tenant-file DB-task pattern, so the store does not require one
      shared SQLite file. The implementation is behind `-tags sqlite` because
      modernc exceeds the 4 MiB PG binary gate; the default artifact grows
      ≤64 KiB and the size gate is green.
      Evidence (all exit 0 unless noted; final runs used
      `GOCACHE=/tmp/keel-gocache-final` because the shared cache was corrupted
      mid-run with standard-package read errors, unrelated to this tree):
      `go test -count=1 -tags sqlite ./internal/store/...` → store 2.058s,
      pgadapter 0.470s, sqliteadapter 0.788s, storage 0.448s;
      `go test -count=10 -tags sqlite ./internal/store -run TestSQLite` → ok
      2.766s; `go test -race -count=1 -tags sqlite ./internal/store -run
      TestSQLite` → ok 8.770s; real PG `KEEL_TEST_DSN=postgres://… go test
      -count=1 ./internal/store/...` → store 24.352s (includes
      `TestPostgresCoreSubsetRegression`), and the same with `-tags sqlite` →
      store 12.918s; `go vet ./internal/store/...` and `go vet
      -tags sqlite ./internal/store/...` → exit 0; `gofmt -l internal/store`
      empty; `go build ./...` and `go build -tags sqlite ./...` → exit 0; full
      default suite `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0 (an
      earlier run hit the pre-existing `internal/servicehost
      TestApplyModelsKeepsTheWorkerClaiming` flake once; it passes isolated and
      reproduces on base 29241a3b with `-count=5`, so it is not this change);
      `./scripts/binary-size.sh --base 29241a3b --budget-kb 4096` → OK (keel
      linux/amd64 +24 KiB, arm64 +0; runtime +24/+64 KiB). Multi-file
      evidence: control has no session/event/task tables, each tenant file has
      no tenant registry, `tenant_meta` matches the catalog, LRU caps open
      files and the idle janitor closes them, and a missing initialized tenant
      file is refused while control-only readiness still passes. A SQLite
      serve graph is intentionally still absent (3.4): the subset is not enough
      for the full serve graph, and the eventual selection is config-based
      rather than `--store`.
      **Review fixes (P1/P2, same branch):** first-use tenant_meta pinning is
      idempotent (`INSERT ... ON CONFLICT(id) DO NOTHING` then compare) and
      refuses an initialized file with no tenant_meta; `TestSQLiteConcurrent
      ColdAcquire` (12 tenants × 8 workers) passes 20/20 on the fix and fails
      on 148f1a4b with `UNIQUE constraint failed: tenant_meta.id`. `cmd/runtime`,
      `keel serve` and `keel admin` select `BackendPostgres` and call
      `Store.RequirePostgres`; SQLite DSNs fail typed, not panic (command tests).
      Also: control-specific default tenant dir, colon-scheme rejection, LRU
      sweep on release, 2 tenant connections/2 MiB cache, busy handles never
      evicted, `Store.CloseError` records close/checkpoint failures, SQLite
      observer notify, bounded transient append retry, `synchronous=OFF`
      refusal, migration checksum ledger, CI tagged steps, kill/WAL recovery,
      initialized-file/empty/mis-catalog refusals, cross-tenant submission read,
      and a measured 6-FD delta for 6 tenants at cap 1. Evidence (all exit 0):
      adapter ok 0.992s; tagged store suite ok (store 2.058s, pgadapter 0.470s,
      sqliteadapter 0.788s, storage 0.448s); command guards ok 0.488s/0.883s;
      targeted cold/LRU/WAL/retry `-count=10` ok 12.085s; full default suite
      and real PG suites pass; `go vet` and `go build` in both modes pass;
      docs/SQLITE.md, ARCHITECTURE update and NOTICE modernc added.
      **Progress (runs/queue/lease subset, feat/storage-sqlite-runs):**
      implemented the run methods used by the kernel/worker/supervisor store
      paths, preserving the PG state machine and error strings:
      `EnqueueRun`, `ClaimRun`, `RenewLease`, `FinishRun`, `FinishRunAfter`,
      `GetRun`, `RequeueRun`, `CancelQueuedRun`, `ParkRun`,
      `CountPendingRuns`, `ListSupervisorRuns`.
      Tenant-scoped methods (`EnqueueRun`/`RenewLease`/`FinishRunAfter`/
      `GetRun`/`RequeueRun`/`CancelQueuedRun`/`ParkRun`) resolve exactly one
      tenant file and carry `tenant_id` in every statement. Enqueue keeps the
      PG upsert policy (running stays running, queued stays queued, other rows
      become pending) and refuses missing (`ErrNoSession`) and external
      (`ErrExternalSession`) sessions; claim excludes external sessions.
      Claim/renew/finish/requeue/cancel/park are each one `BEGIN IMMEDIATE`
      transaction on one tenant file; the claim's authoritative status+lease
      re-check and `attempts+1` update share that transaction, so no
      `FOR UPDATE SKIP LOCKED` emulation is used. Lease expiry is strict
      `< now`; a takeover reports `Reclaimed` and increments attempts; a stale
      `expectedAttempts` returns `ErrStaleRun` with the PG error text.
      `FinishRunAfter` keeps retryable-failure, maxAttempts, cursor
      `MAX(cursor_seq,cursor)` and readThrough semantics (and makes the probe
      atomic with the guarded update). `RequeueRun` preserves no_run/pending/
      running/queued/done/failed outcomes, resets attempts on an explicit
      resume, sets `pending_input`, and never reopens done. `CancelQueuedRun`
      only cancels queued/pending; `ParkRun` never touches a live lease.
      `ClaimRun`/`CountPendingRuns`/`ListSupervisorRuns` are explicit global
      operator scans over the control catalog's initialized tenant files (one
      file read/claim transaction per tenant; no cross-file transaction).
      Claim fairness merges each file's oldest candidate by
      `(updated_at,tenant_id,session_id)`; supervisor pages are merged per file
      and sorted/truncated to preserve the global top-N and keyset order.
      A missing initialized tenant file fails the operator scan (data loss),
      never counts as an empty queue. Still `ErrUnsupported`: kernel fenced
      session leases, placement admission/promotion (queue_seq assignment and
      group fairness), supervisor event-JSON counters
      (`ResumeAttemptCount`/`AutoResumeCount`/`EscalationCount`/
      `LatestSelection`), blobs/task_events (superseded by the blobs/tasks
      slice above).
      Evidence (post-rebase onto main 312bbe57, all exit 0 unless noted;
      `GOCACHE=/tmp/keel-gocache-runs`):
      `go test -count=1 -tags sqlite ./internal/store/...` → store 2.182s,
      pgadapter 0.143s, sqliteadapter 0.449s, storage 0.086s;
      `go test -count=1 ./internal/store/...` (no DSN) → store 0.380s;
      `go test -race -count=1 -tags sqlite ./internal/store/...` → store
      10.980s, pgadapter 1.394s, sqliteadapter 2.543s, storage 1.323s;
      `go test -count=10 -tags sqlite ./internal/store -run
      'TestSQLite(Run|EnqueueRun|Claim|FinishRun|Requeue|Cancel|Park|
      CountPending|ListSupervisor)'` → ok 4.704s;
      `go test -count=20 ./internal/store/sqliteadapter/...` → ok 7.641s;
      real PG `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable`
      `go test -count=1 ./internal/store/...` → store 14.055s, and the same with
      `-tags sqlite` → store 18.404s;
      `go test -count=1 ./internal/store -run
      TestPostgresRunMethodsRegression` (isolated database) → PASS 0.99s;
      `go test -count=1 ./internal/supervisor` with the same DSN → ok 2.586s;
      command guards `go test -tags sqlite ./cmd/runtime ./cmd/keel -run
      'SQLite|RequirePostgres'` → ok 0.459s / 0.724s;
      `openspec validate --strict keel-storage-dialects` → "Change
      'keel-storage-dialects' is valid";
      `go vet` and `go build` in both tag modes → OK; `gofmt -l internal/store`
      empty; `git diff --check` clean; full default suite
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0;
      `./scripts/binary-size.sh --base 312bbe57 --budget-kb 4096` → OK
      (keel linux/amd64/arm64 +0, runtime +0/+0; the default build is
      byte-identical to main). Rebase resolution kept main's P1 operating files
      (`backend.go`, `sqlite_open.go`, `store.go`, `sqlite_tenant_pool.go`,
      `sqliteadapter.go`, CI) byte-identical and merged the runs additions into
      `schema.go`, `sqlite_subset.go`, `sqlite_backend.go` and the tests; the
      only textual conflict was this tasks file, resolved by keeping main's
      operating/Phase2 narrative and appending the runs slice shown here. `docs/SQLITE.md` now includes `runs` in the tenant-file layout
      and has a runs/queue/lease section, and `docs/ARCHITECTURE.md` notes the
      store-level run queue while keeping the kernel/placement PG-only warning.
      SQLite tests cover enqueue/claim/renew/expired lease/takeover, two-worker
      single winner, attempt exhaustion, new-input and readThrough, requeue
      outcomes, cancel, park, pending depth across tenants, supervisor
      ordering/keyset/ties, tenant isolation, external-session refusal/skip,
      and restart durability (pending + running + expired takeover). The v1→v2
      tenant migration is covered by `TestTenantSchemaUpgradesFromV1`; the
      checksum ledger, idempotent tenant_meta pinning, tenant dir and
      RequirePostgres command guards from the P1 slice remain in force because
      the rebase keeps main's versions of those shared files.
      **Progress (blobs/tasks subset, feat/storage-sqlite-blobs-tasks):**
      implemented the blob, byte-usage and durable-task paths on the tenant
      file. Tenant-scoped: `CreateBlob` (content dedupe), `AppendChunk`,
      `CompleteBlob` (storage/image byte usage in one transaction),
      `BlobMetaOf`, `ReadChunkBatch`, `ReadChunkAt`, `AddRef` (complete-blob
      admission, replayed event no-op, counter update), `SetBlobExpiry`,
      `MarkThumbPending`, `SetThumbReady`, `SetThumbFailed`,
      `AppendByteUsage`, `SumByteUsage`, `TenantStoredBytes`, `CreateTask`,
      `GetTask`, `SaveTask`, `ListTasks`, `InsertTaskEventRow`,
      `ListSessionTaskEventRows`, `ListSessionTaskAttachmentEventRows`,
      `ListTaskEventRows`, `ListChildTaskCardRows`,
      `ReplaceTaskSessionProjection` and `CountTaskEvents`. Explicit operator
      scans over initialized tenant files (one file at a time, no cross-file
      transaction, every per-file query tenant-scoped): `CASBlobExists`,
      `PendingThumbnails`, `ReleaseExpired`; each per-tenant deletion is
      re-verified inside that file's `BEGIN IMMEDIATE` transaction.
      `AddRefTx` stays `ErrUnsupported` because SQLite has no caller-facing
      store transaction; `AddRef` records the reference in its own tenant
      transaction. No PG SQL was edited.
      Evidence (all exit 0): `go test -count=1 -tags sqlite
      ./internal/store/...` → store 3.316s, pgadapter 0.359s, sqliteadapter
      0.814s, storage 0.293s; `go test -race -count=1 -tags sqlite
      ./internal/store -run 'TestSQLite(Blob|DurableTask|TaskEvents|ListChild|
      TaskProjection|Thumbnail)'` → ok 8.477s; `-count=10` same selection → ok
      6.202s. Tests cover blob roundtrip/chunking/usage, refs/expiry sweep,
      thumbnail sharing, tenant isolation/refusals, concurrent refs/dedupe,
      durable task lifecycle, projection rebuild, child-card keyset and
      concurrent projection writers.
- [x] 3.3 Replace external `*pgxpool.Pool` callers in dependency order
      (placement, kernel PG log, superagentstore, pluginstore, fileplugin,
      handoff, boardintegration) with contract ports or SQLite-capable
      implementations.
      **Progress (runs/queue/lease subset, feat/storage-sqlite-runs):** not
      started. This slice keeps the change inside `internal/store`: the store's
      run API now has a SQLite implementation, but the kernel's fenced lease
      authority (`internal/kernel/pg.go` over `*pgxpool.Pool`), placement
      admission/promotion, and the supervisor's event-JSON counters still
      require PostgreSQL. Those external callers remain the dependency order
      listed above; no `*pgxpool.Pool` signature was changed and no PG SQL was
      edited.
      **Progress (pluginstore subset, feat/storage-sqlite-pluginstore):** the
      plugin platform is off `*pgxpool.Pool`. Store-level plugin persistence now
      has both backends: `GetPluginState`/`PutPluginState`/`DeletePluginState`/
      `ListPluginState`, `GetPluginConfig`/`PutPluginConfig` and
      `PutPluginDependency`/`ListPluginDependencies` in
      `internal/store/plugin_platform.go` (store-local row types). PostgreSQL
      keeps its exact SQL semantics and timestamps (jsonb casts, `now()`,
      `ON CONFLICT DO UPDATE`, `ORDER BY key`/`plugin_id`); SQLite tenant schema
      v4 (appended, v1-v3 untouched) adds `plugin_state`, `plugin_config` and
      `plugin_dependency` to the tenant file with TEXT JSON, INTEGER Unix
      microseconds and a `tenant_id` predicate in every query
      (`internal/store/sqlite_plugin_platform.go`). The new
      `internal/pluginstore/storeadapter` implements the unchanged
      `pluginstore.Store` contract over `*store.Store`, owns the empty-id/
      dependency-vocabulary/`{}`-document rules, and is what `cmd/keel/serve.go`
      wires; `internal/pluginstore/pg` is deleted (alpha: no compatibility
      layer). Conformance covers `Memory`, the adapter on a SQLite tenant file
      and the adapter on real PostgreSQL; SQLite adds a two-tenant
      file-isolation + restart test and a concurrent-writer test
      (`internal/pluginstore/storeadapter/store_sqlite_test.go`), and
      PostgreSQL adds a jsonb/timestamp/conflict regression
      (`store_test.go`). Evidence (all exit 0 unless stated):
      `gofmt -l cmd internal` → empty;
      `go vet ./cmd/keel ./internal/store/... ./internal/pluginstore/...
      ./internal/pluginruntime/...` and the same with `-tags sqlite` → clean;
      `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/store/... ./internal/pluginstore/... ./internal/pluginruntime/...`
      → store 3.575s, pgadapter 0.334s, sqliteadapter 1.161s, storage 0.267s,
      pluginstore 0.263s, storeadapter 0.969s, pluginruntime 0.237s; the same
      without the tag → store 0.193s, pgadapter 0.167s, sqliteadapter 0.619s,
      storage 0.096s, pluginstore 0.296s, storeadapter 0.169s, pluginruntime
      0.117s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 ./internal/pluginstore/... ./internal/pluginruntime/...`
      → pluginstore 0.097s, storeadapter 0.298s, pluginruntime 0.096s (all four
      conformance groups plus the PG regression);
      `go test -race -count=1 -tags sqlite ./internal/pluginstore/storeadapter
      ./internal/store/sqliteadapter -run 'TestSQLite(Conformance|PluginPlatform)|
      TestTenantSchemaUpgradesFrom'` → 2.743s / 1.613s;
      `go test -count=10 -tags sqlite ./internal/pluginstore/storeadapter -run
      'TestSQLite(Conformance|PluginPlatform)'` → 2.278s;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 1 on the first run
      because `internal/fileplugin` `TestCaptureOneHundredThousandFilesIsOneEvent`
      hit `no space left on device` (host volume 100% full); after removing
      stale temp dirs whose owning pids were gone (no code or repo change), the
      package alone passed (55.674s) and the full rerun exited 0 (91 ok
      packages); `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0; `./scripts/binary-size.sh --base a5f0800d
      --budget-kb 4096` → keel +64/+128 KiB, runtime +12/+0 KiB, OK. The shared
      conformance now also pins byte-order key listing with a mixed-case key;
      malformed config JSON is refused in the adapter on both backends; the v4
      migration refuses an ad-hoc `plugin_state` table; the SQLite restart test
      re-reads config as well as state/dependencies. Remaining
      3.3 callers untouched: placement, kernel PG log, superagentstore,
      fileplugin, handoff, boardintegration. This slice adds no PG SQL changes
      beyond the three new plugin-platform statements.
      **Progress (file-manifest subset, feat/storage-file-manifest):** the file
      plugin is off `*pgxpool.Pool`. Store-level file-manifest methods now have
      both backends with store-local row types (`internal/store/file_manifest.go`):
      `GetFileManifestEntry`, `ListFileManifestEntries`,
      `UpsertFileManifestEntries`, `DeleteFileManifestEntry`,
      `DeleteStaleFileManifestEntries`, `PutSessionSnapshot`,
      `GetSessionSnapshot`, `GetSessionSnapshotAtOrBefore` (rows
      `FileManifestRow`/`SessionSnapshotRow`). PostgreSQL preserves the previous
      semantics (the one deliberate change is byte-ordered listing):
      `updated_seq <= EXCLUDED.updated_seq` upsert
      guard inside one transaction (SendBatch, chunks of 500, via the existing
      `pgxTx` escape), `updated_seq < maxSeq` stale cutoff in `ANY($3)` chunks of
      1000, `ON CONFLICT DO NOTHING` snapshots, `ORDER BY path COLLATE "C"` and
      `ORDER BY seq DESC LIMIT 1`, `now()` timestamps, `COALESCE(last_task_id,
      '')`. SQLite tenant schema v5 (appended, v1-v4 untouched) adds
      `file_manifest` (TEXT tenant/session/path/hash, INTEGER mode/size/seq,
      `file_manifest_by_hash` leading with tenant_id) and `session_snapshot`
      (TEXT tree_hash, INTEGER seq/created_at) to the tenant file; every query
      is tenant-scoped and resolves exactly one tenant file. The SQLite upsert
      loops the same statement inside one `BEGIN IMMEDIATE` tenant transaction
      (no pgx.Batch), DeleteStale rebuilds the `IN` list in chunks of 1000 with
      the strict cutoff, and the at-or-before read is the same ordered range
      scan. `internal/fileplugin.NewStoreManifest` implements the unchanged
      `Manifest` contract over `*store.Store` and owns entry validation
      (empty path/invalid hash → the same `invalid_arguments` "is malformed"
      sentinel, prevalidated before any write); `internal/fileplugin`'s
      `PostgresManifest`/`SchemaDDL` are deleted (alpha: no compatibility
      adapter) and `MemoryManifest` stays for tests. `cmd/keel/serve.go`'s
      `newFileService` wires `NewStoreManifest(st)`, so no `st.Pool()` reaches
      fileplugin; the jobqueue PG capture test uses the same adapter. Tests:
      shared conformance (`internal/fileplugin/conformance`) runs against
      memory, the adapter on real PostgreSQL (`KEEL_TEST_DSN`) and the adapter
      on a SQLite tenant file — get/list fields and order, equal/newer/older
      upsert ordering (including per-statement batch order), monotonic skip,
      delete, delete-stale strict cutoff including a 1205-path chunk crossing,
      exact/at-or-before/duplicate snapshots, unknown sentinels, malformed
      entries and tenant/session isolation; the shared suite also pins byte-order
      listing with mixed-case paths and refuses a mixed batch containing one
      malformed entry without writing the valid prefix (MemoryManifest now
      prevalidates the batch like the durable adapter); SQLite adds two-tenant file
      isolation + close/reopen durability and 8 concurrent writers (highest
      updated_seq wins); the adapter adds v4→v5 upgrade (old rows survive, new
      tables writable) and an ad-hoc v5 `file_manifest` refusal; `cmd/keel` adds
      a `-tags sqlite` wiring test that `newFileService` works with a nil
      `Pool()`. Evidence (all exit 0):
      `gofmt -l cmd internal` → empty; `go vet ./internal/fileplugin/...
      ./internal/store/... ./cmd/keel ./internal/jobqueue` and the same with
      `-tags sqlite` → clean; `go build ./...` and `go build -tags sqlite
      ./...` → OK; `env -u KEEL_TEST_DSN go test -count=1 ./internal/store/...
      ./internal/fileplugin/... ./internal/jobqueue ./cmd/keel` → store 0.627s,
      pgadapter 0.515s, sqliteadapter 1.251s, storage 0.511s, fileplugin
      49.774s, jobqueue 0.644s, cmd/keel 4.062s; the same with `-tags sqlite`
      → store 3.198s, pgadapter 0.195s, sqliteadapter 1.286s, storage 0.116s,
      fileplugin 49.189s, jobqueue 0.511s, cmd/keel 3.328s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 -p 1 ./internal/fileplugin -run
      'TestPostgresManifestConformance|TestPostgresFileManifestColumns'` →
      0.521s (all eight conformance groups plus the column regression), and the
      same with `-race` → 2.057s, `-count=10` → 2.262s; the jobqueue PG
      capture test with the new adapter → 0.445s;
      `go test -race -count=1 -tags sqlite ./internal/fileplugin
      ./internal/store/sqliteadapter -run 'TestSQLiteManifest|TestTenantSchemaUpgradesFromV4|TestTenantSchemaRefusesAdHocV5Table'`
      → 5.149s / 2.081s; `go test -count=10 -tags sqlite
      ./internal/fileplugin -run 'TestSQLiteManifest(Conformance|TenantIsolationAndRestart|ConcurrentWriters)'`
      → 1.989s; `go test -race -count=1 -tags sqlite
      ./cmd/keel -run TestNewFileServiceWiresSQLiteManifest` → 2.032s;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → 92 ok packages, 0 FAIL;
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0; `./scripts/binary-size.sh --base 6e8d1bae
      --budget-kb 4096` → keel +12/+0 KiB, runtime +0/+0 KiB, OK. Remaining
      3.3 callers untouched: placement, kernel PG log, superagentstore,
      handoff, boardintegration.
      **Progress (handoff registry, feat/storage-handoff-port):** the handoff
      audit is off `*pgxpool.Pool`. `Store` gained `ControlDB() storage.DB` (the
      PostgreSQL pool adapter, or the SQLite control-file adapter; never a
      tenant-file handle) and `Backend()`; `Pool()`/`Acquire()` are unchanged.
      `internal/handoff/registry_db.go` replaces `PGRegistry`/`PGPool` with
      `DBRegistry`/`NewRegistry(ctx, db storage.DB, Dialect, migrate bool)` over
      the contract. PostgreSQL keeps the embedded `schema/*.sql`, `SET LOCAL
      statement_timeout/lock_timeout` and `pg_advisory_xact_lock(714322)`; the
      retry loop now classifies through `storage.ErrTransient`. SQLite skips
      that DDL (the adapter owns the schema) and uses SQLite SQL only: no
      `::uuid` cast (`$1 IS NULL` filter variant), explicit INTEGER Unix-
      microsecond binding and `sql.NullInt64`/`NullString` reads. All upsert,
      `COALESCE`, `ORDER BY started_at DESC, id` and tenant-filter semantics are
      preserved. `cmd/keel/serve.go` (via `openHandoffRegistry`) and
      `cmd/runtime/main.go` now call `NewRegistry(ctx, st.ControlDB(),
      handoff.Dialect(st.Backend()), true)`; no `st.Pool()` reaches handoff.
      SQLite control schema v2 (appended; v1 untouched) adds
      `runtime_instances` and `handoffs` to the control file with the same
      columns/keys/indexes as the PostgreSQL schema, TEXT UUIDs and INTEGER
      microsecond times; the statements are plain `CREATE TABLE` so an ad-hoc
      table is refused. `controlSpec.version` is 2 and `requiredTables` includes
      both.
      Tests: `registry_conformance_test.go` runs the same contract against
      memory and PostgreSQL (`KEEL_TEST_DSN`), and
      `registry_sqlite_test.go` (`-tags sqlite`) against a SQLite control DB:
      SaveRuntime/Runtime/Runtimes, SaveHandoff/FinishHandoff/Handoff,
      ListHandoffs tenant/session/from/to filters, order/limit, unknown
      sentinels, restart durability, tenant isolation, and the PostgreSQL upsert
      lifecycle rules. `TestSQLiteControlDBIsTheControlFile` pins the
      control-vs-tenant handle split (`ControlDB()` serves tenants/catalog and
      the handoff audit, never `sessions`), and
      `cmd/keel/serve_sqlite_test.go` proves
      `openHandoffRegistry` works with `Pool() == nil`. Adapter tests cover the
      v1→v2 control upgrade and ad-hoc `runtime_instances`/`handoffs` refusal.
      Evidence (all exit 0 unless noted; `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable`):
      `gofmt -l cmd internal` empty; `go vet ./...` and `go vet -tags sqlite
      ./...`; `go build ./...` and `go build -tags sqlite ./...`; affected
      packages without a DSN, default tag → handoff 0.506s, store 0.374s,
      pgadapter 0.360s, sqliteadapter 0.836s, storage 0.294s, cmd/keel 2.899s,
      cmd/runtime 0.143s; with `-tags sqlite` → handoff 0.611s, store 3.373s,
      pgadapter 0.353s, sqliteadapter 1.075s, storage 0.307s, cmd/keel 2.982s,
      cmd/runtime 0.437s; real PG with `-p 1` (the shared database's legacy-
      schema fixture tests conflict when store and handoff packages migrate
      concurrently) → handoff 9.048s, store 9.535s, pgadapter 0.223s,
      sqliteadapter 0.514s, storage 0.081s, and with `-tags sqlite` → handoff
      14.693s, store 12.075s, pgadapter 0.181s, sqliteadapter 0.613s, storage
      0.066s; `go test -race -count=1 -tags sqlite ./internal/handoff -run
      'Test(SQLiteRegistry|RegistryConformanceMemory)'` → 1.684s, real PG race
      `-run 'TestRegistryConformancePostgres|TestPostgresRegistryDurabilityAndUpsert'`
      → 1.661s; `-count=10` same selections → 0.791s and 4.844s; full default
      suite first run hit the pre-existing
      `internal/servicehost TestApplyModelsKeepsTheWorkerClaiming` flake
      (10.44s; the same test fails on a clean `6e8d1bae` snapshot with
      `-count=3`, so it is not this change); the final run
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0 (92 ok packages);
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base 6e8d1bae --budget-kb 4096` → OK (keel
      linux/amd64 +4 KiB, arm64 +0; runtime +0/+0). Remaining 3.3 callers:
      placement, kernel PG log, superagentstore, fileplugin, boardintegration.
      3.3 stays unchecked until those land.
      **Progress (lite startup guards, feat/storage-lite-guards):** `httpapi.Hub.Run`
      no longer acquires the pgx pool when the store backend is not PostgreSQL
      (SQLite has `ListenNotify=false`; the existing 5s SSE polling fallback is
      the delivery path). `metrics.BindPoolStats` treats a nil pool as a
      zero-valued series set, and `cmd/runtime` passes nil on SQLite instead of
      calling `st.Pool().Stat()`. Tests: `metrics.TestBindPoolStatsNilPoolReportsZero`,
      `httpapi.TestHubRunSkipsSQLiteListener` (`-tags sqlite`).
      **Progress (kernel PG log/lease port, feat/kernel-storage-port):** the
      kernel log/lease authority is off `*pgxpool.Pool`. `internal/kernel/pg.go`
      and `external_pg.go` consume the storage contract: `PGPool`, `queryer` and
      the pgx/`pgconn`/`pgadapter` imports are deleted,
      `NewPG(ctx, db storage.DB, opts...)` takes `store.Store.ControlDB()` (never
      a tenant-file handle), and every `pgx.Tx`/`Rows`/`Row`/`CommandTag` became
      `storage.Tx`/`Rows`/`Row`/`Result`. `Row.Scan`/`Rows.Err` not-found checks
      use `errors.Is(err, storage.ErrNotFound)`; `pgFail`/`retryTx`/`Migrate`
      classify replayable failures through `storage.ErrTransient` (the adapter's
      40001/40P01/55P03 mapping); `pgTxn.Rollback` keeps its idempotent
      after-Commit behavior via an explicit `done` flag. Every SQL statement,
      `SET LOCAL`, `pg_advisory_xact_lock`, timeout, retry budget, savepoint and
      the sessions→runs state machine are byte-identical; no schema change and no
      SQLite SQL. `AddBlobRefs` hands its `storage.Tx` straight to
      `Store.AddRefTx` (the `pgadapter.WrapTx` seam is gone). PGStore is exported
      without any pgx-typed field/method; `Migrate` stays exported. The
      constructor requires the `CrossProcessLeases` capability, so a SQLite
      control handle fails closed with `storage.ErrUnsupported` before DDL —
      SQLite is still not a kernel backend in this slice.
      Call sites: `cmd/keel/serve.go:463` and `cmd/runtime/main.go:130` (with
      `WithBlobRefs(st)`), plus 46 test constructions (45 updated harnesses and
      one new negative gate test) across cmd/keel,
      cmd/runtime, agent, handoff, harnessapi, harnessext, httpapi, jobqueue,
      kernel, placement, store, supervisor, tasklog and toolauth now pass
      `st.ControlDB()` (47 total including the two production sites); no
      non-kernel production caller changed otherwise.
      Kernel tests: the PG harness uses `NewPG(ctx, st.ControlDB())`; the
      SQLSTATE classification test now feeds `pgadapter.Classify` results through
      `pgFail` (pinning the contract seam) and a new
      `TestNewPGRequiresCrossProcessLeases` pins the fail-closed capability gate.
      Raw `st.Pool()` fixture SQL in tests is unchanged (test-only, not kernel
      API). Remaining `pgx` references in `internal/kernel` are test imports only
      (`pgconn` fixture codes plus raw `st.Pool()` transaction helpers).
      Docs: `docs/ARCHITECTURE.md`, `docs/SQLITE.md` and
      `internal/kernel/README.md` now state the kernel consumes the control-DB
      contract while remaining PostgreSQL-only/capability-gated.
      Evidence (all exit 0 unless noted; base `bd5a8949`):
      `gofmt -l cmd internal` → empty; `go vet ./internal/kernel ./cmd/...` and
      `go vet -tags sqlite ./internal/kernel ./cmd/...` → clean;
      `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 ./internal/kernel` → ok 1.607s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 -p 1 ./internal/kernel ./cmd/keel ./cmd/runtime` → kernel
      20.507s, cmd/keel 14.970s, cmd/runtime 0.378s;
      `env -u KEEL_TEST_DSN go test -race -count=1 ./internal/kernel` → ok
      2.603s, and the same with the DSN `-p 1` → ok 21.599s;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0 (92 ok packages);
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base bd5a8949 --budget-kb 4096` → OK (keel
      linux/amd64 -8 KiB, arm64 +0; runtime amd64 -4 KiB, arm64 +0).
      Remaining 3.3 callers: placement, superagentstore, fileplugin,
      boardintegration. 3.3 stays unchecked until those land.
      **Progress (placement port, feat/placement-storage-port):** the placement
      store is off `*pgxpool.Pool`. `internal/placement/pg.go` now holds a
      `storage.DB` (the operator control handle) and `NewPGStore(db
      storage.DB)` replaces `NewPGStore(*pgxpool.Pool)`; every transaction,
      row, rows and command-tag value is the storage contract
      (`storage.Tx`/`Row`/`Rows`/`Result`). Error decisions go through the
      normalized taxonomy only: `ErrNotFound` replaces `pgx.ErrNoRows`,
      `ErrConflict` replaces the 23505 check in CreateGroup/Claim/Adopt, and
      `inTx` retries `ErrTransient` (the adapter maps 40001/40P01/55P03) plus
      the internal promotion-contention sentinel. Every SQL statement,
      advisory lock, `SET LOCAL lock_timeout`, timeout, transaction, ordering,
      interval/`queue_seq` expression and state transition is unchanged; no
      schema change and no SQLite SQL was added. `wiring.New` passes
      `cfg.Store.ControlDB()` (no `st.Pool()` reaches placement) and refuses a
      control handle that does not declare `Durable` + `CrossProcessLeases`
      (SQLite declares Durable/Migrations but not CrossProcessLeases) with
      `storage.ErrUnsupported` before building
      the store; the shipped commands still gate with `RequirePostgres`.
      Placement remains PostgreSQL-only: its SQL, advisory locks and
      `groups`/`session_placement`/`run_duration_samples` rows are untouched,
      so there is no SQLite placement implementation. Tests keep real-PG
      coverage and use `ControlDB()` for harness SQL and service construction;
      the kernel's still-PG `NewPG` call is centralized in `pgKernelLog`
      (kernel PG log is a remaining 3.3 caller), and a new `-tags sqlite`
      wiring test pins the fail-closed refusal. Evidence (all exit 0):
      `gofmt -l cmd internal` → empty; `go vet ./...` and `go vet -tags sqlite
      ./...` → clean; `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 ./internal/placement
      ./internal/placement/... ./cmd/keel` → placement 0.215s, wiring 0.682s,
      cmd/keel 5.570s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 -p 1 ./internal/placement ./internal/placement/...
      ./cmd/keel` → placement 10.602s, wiring 0.164s, cmd/keel 16.800s;
      `go test -race -count=1 -p 1 ./internal/placement
      ./internal/placement/...` (same DSN) → 30.310s / 1.447s;
      `go test -tags sqlite -count=1 ./internal/placement/wiring -run
      TestNewRejectsSQLite` → 0.479s; `env -u KEEL_TEST_DSN go test -count=1
      ./...` → 92 ok packages, 0 FAIL; `openspec validate
      keel-storage-dialects --strict` → valid; `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base ab1ccbdb` (128 KiB budget) → keel
      linux/amd64 +0, arm64 +0; runtime linux/amd64 -4 KiB, arm64 +0; OK.
      Remaining 3.3 callers: kernel PG log, superagentstore,
      boardintegration. 3.3 stays unchecked until those land.
      **Progress (approval/notification subset, feat/storage-approval-notify):**
      the approval-provenance and notification stores are off `*pgxpool.Pool`.
      Store-level methods now have both backends with store-local row types:
      `CreateApprovalProvenance`/`GetApprovalProvenance`/
      `ListApprovalProvenance`/`SaveApprovalProvenance`
      (`internal/store/approval_provenance.go`) and
      `CreateNotification`/`GetNotification`/`GetNotificationAny`/
      `ListNotifications`/`ListDueNotifications`/`SaveNotification`/
      `ClaimNotificationPush` (`internal/store/notification.go`). PostgreSQL
      keeps the exact previous SQL semantics: `ON CONFLICT DO NOTHING` on the
      decision/notification keys, `updated_at DESC, decision_id DESC` and
      `created_at DESC, notification_id DESC` ordering, `deadline <= now` plus
      claimed-but-unrecorded due selection ordered by deadline, the
      ClaimPush compare-and-set, the 20/100 list clamps, `now()`/timestamptz and
      the normalized jsonb (`context` empty → `{}`, nil consumers → `null`,
      nil push → SQL NULL). SQLite tenant schema v6 (appended, v1-v5 untouched)
      adds `approval_provenance` and `notifications` to the tenant file with
      TEXT UUID/JSON, INTEGER Unix-microsecond timestamps, tenant-leading
      primary keys/indexes and the same status CHECK sets;
      `internal/store/sqlite_approval_provenance.go` and
      `sqlite_notifications.go` resolve exactly one tenant file and every
      per-file statement filters tenant_id (`escape` is quoted because ESCAPE
      is a reserved SQLite keyword). `GetAny` and `ListDue` stay global in
      PostgreSQL; on SQLite they scan the control catalog's initialized tenant
      files one at a time. `ListDue` merges by deadline before applying the
      global limit; `GetAny` returns the first catalog-order match (no deadline
      merge or limit). No cross-file transaction. `internal/approval` and
      `internal/notify` keep their unchanged `Store` interfaces and
      constructors: `NewPostgresStore` is now a thin adapter over
      `*store.Store` (no pool, both dialects), and `cmd/keel/serve.go` wiring
      is unchanged. Tests: shared conformance in
      `internal/approval/conformance_test.go` and
      `internal/notify/conformance_test.go` runs against memory, the adapter on
      real PostgreSQL (`KEEL_TEST_DSN`) and the adapter on a SQLite tenant file
      — round trip/idempotent first-writer-wins Create, Save/unknown
      `ErrNotFound`, tenant isolation, list order/session filter/limits,
      approval service status transitions and conflict/closed sentinels,
      notification due selection/limit order/claim CAS/reconciliation;
      SQLite adds two-tenant file isolation + close/reopen durability and
      malformed-JSON reads (bad consumers fail the read, bad context/push
      degrade to empty); the adapter adds the v5 → v6 upgrade (v5 rows survive,
      new tables writable) and an ad-hoc v6 `notifications` refusal;
      `cmd/keel` adds a `-tags sqlite` constructor test that both services work
      with a nil `Pool()`. Evidence (all exit 0 unless stated):
      `gofmt -l cmd internal` → empty;
      `go vet ./internal/approval ./internal/notify ./internal/store/...
      ./cmd/keel` and the same with `-tags sqlite` → clean;
      `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 ./internal/store/...
      ./internal/approval ./internal/notify ./cmd/keel` → store 0.403s,
      pgadapter 0.382s, sqliteadapter 0.995s, storage 0.321s, approval 0.172s,
      notify 0.173s, cmd/keel 3.105s; the same with `-tags sqlite` → store
      3.029s, pgadapter 0.421s, sqliteadapter 1.012s, storage 0.330s,
      approval 0.594s, notify 0.372s, cmd/keel 3.057s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 -p 1 ./internal/approval ./internal/notify` → 0.345s /
      0.367s (both original PG tests, the four/five conformance groups and the
      malformed-JSON regressions);
      `go test -race -count=1 -tags sqlite ./internal/approval ./internal/notify
      ./internal/store/sqliteadapter ./cmd/keel -run 'TestSQLiteProvenance|
      TestProvenanceMemory|TestSQLiteNotification|TestNotificationMemory|
      TestTenantSchemaUpgradesFromV5|TestTenantSchemaRefusesAdHocV6|
      TestApprovalNotifyConstructors'` → 3.235s / 3.674s / 2.018s / 2.138s;
      `go test -count=10 -tags sqlite ./internal/approval ./internal/notify`
      → 1.551s / 1.704s; `… -count=10 -p 1 -run TestPostgres` → 1.624s /
      1.926s;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0, 92 ok packages,
      0 FAIL;
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0; `./scripts/binary-size.sh --base c85a9f78
      --budget-kb 4096` → keel +24/+0 KiB, runtime +4/+0 KiB, OK. Remaining
      3.3 callers untouched: placement, kernel PG log, superagentstore,
      handoff, boardintegration.
      **Progress (superagent domain port, feat/superagent-storage-port):** the
      superagent plugin's domain store is off `*pgxpool.Pool`.
      `internal/superagentstore` consumes the storage contract now:
      `New(db storage.DB) (*Store, error)` takes `store.Store.ControlDB()`
      (never a tenant-file handle), `Store.db` is the only handle, and the
      exported `Pool() *pgxpool.Pool` method is deleted. `pgx.Rows`/`pgx.Row`
      and `pgconn.CommandTag` results became `storage.Rows`/`storage.Row`/
      `storage.Result` (the store had no explicit transaction), every
      `pgx.ErrNoRows` check became `errors.Is(err, storage.ErrNotFound)`,
      `Put`'s SQLSTATE 23505 check and `PutBoardLink`'s `pgconn.PgError` 23505
      check became `storage.ErrConflict`. Every SQL statement, JSONB
      cast/argument, `text[] ANY`, `ON CONFLICT`/`RETURNING`, `now()`
      timestamp, ordering and upsert is byte-identical; no schema change and no
      SQLite SQL. `AcquireWriterLease` keeps the same
      `pg_try_advisory_lock`/`pg_advisory_unlock` state machine on a
      `storage.Conn`; `Healthy` keeps `SELECT 1`; a failed unlock still
      destroys the connection instead of pooling a possible lock holder, through
      the existing PostgreSQL `pgadapter.UnwrapConn` escape hatch (no pgx type
      crosses the package API). `New` requires the `CrossProcessLeases`
      capability, so a SQLite or otherwise incapable handle fails closed with
      `storage.ErrUnsupported` before the lock SQL; a new
      `TestNewRequiresCrossProcessLeases` pins the gate. The public domain
      methods/types are unchanged; the package remains PostgreSQL-only and its
      doc says so.
      Call sites: `cmd/keel/serve.go` (one construction → `st.ControlDB()`)
      plus `internal/superagentstore` tests, `internal/superagent` (3 PG test
      files), `internal/superagentplugin/e2e_pg_test.go` (3 constructions) and
      the archived acceptance seed now pass `ControlDB()`; the RLS catalog test
      keeps raw `st.Pool()` test-only SQL. `internal/servicehost` constructs no
      superagent store and is covered by the focused suite.
      Evidence (all exit 0 unless noted; base `979db888`):
      `gofmt -l cmd internal` → empty; `go vet ./...` and `go vet -tags sqlite
      ./...` → clean; `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 ./internal/superagentstore
      ./internal/superagent ./internal/servicehost ./cmd/keel
      ./internal/superagentplugin` → superagentstore 0.209s, superagent
      0.342s, servicehost 5.389s, cmd/keel 3.466s, superagentplugin 0.381s;
      with `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable`
      `go test -count=1 -p 1` → superagentstore 0.648s, superagent 2.347s,
      servicehost 6.882s, cmd/keel 31.248s, superagentplugin 0.416s;
      `go test -race -count=1 -p 1 ./internal/superagentstore
      ./internal/superagent` with the DSN → 2.393s / 3.288s;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0 (92 ok packages);
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base 979db888 --budget-kb 4096` → OK (keel
      linux/amd64 +0, arm64 +0; runtime +0/+0).
      Remaining 3.3 callers: placement, fileplugin, boardintegration. 3.3
      stays unchecked until those land.
      **Progress (sessions API port, feat/sessions-storage-port):** the
      harnessapi session list/search/export reads are off `*pgxpool.Pool` and
      `Store.Pool()`. `PGSessionLister` holds a `storage.DB` and
      `NewPGSessionLister(st)` fills it from `st.ControlDB()`; the exported
      `PGQuerier` (whose `Query` returned `pgx.Rows`), the `rowQuerier`/
      `poolQuerier` adapter and `PGSessionQuery`'s `pgxPoolQueryer` are deleted.
      `session_query_pg.go` uses only the contract interfaces
      (`storage.Queryer`/`storage.RowQueryer`), and the RLS path is unchanged:
      every page still runs inside `Store.TenantScoped` as the non-owner role
      with `app.tenant_id`. The non-RLS fallback is the control-database handle
      from `st.ControlDB()`. All PostgreSQL SQL is byte-identical (the
      `GREATEST`/`LATERAL`/JSONB projections, tenant predicates, keyset cursors,
      limits, JSON/temporal scans and cursor errors are untouched). Export's
      `pgx.ErrNoRows` check became `errors.Is(err, storage.ErrNotFound)`
      (`store.ErrNotFound` is the same re-exported sentinel; the pgadapter
      normalizes `pgx.ErrNoRows`, so the contract handle and the tenant
      transaction share one answer). SQLite stays fail-closed: the SQL is
      PostgreSQL-only, so both constructors only take `ControlDB()` when
      `st.Backend() == store.BackendPostgres`; a SQLite store leaves the lister
      unconfigured and the query with no database pool, preserving the
      historical errors instead of sending PostgreSQL SQL to the control file.
      No SQLite SQL was added and lite sessions are not claimed.
      Call sites are unchanged: `cmd/keel/serve.go` keeps
      `NewPGSessionQuery(st)`/`NewPGSessionLister(st)`; `internal/harnessapi`,
      `internal/harnessext`, `internal/httpapi` tests and `partials_sse_test.go`
      construct the same signatures, so no call-site edits were needed. New
      tests: `TestPGSessionReadsUseControlDBWithoutRLS` (real PG, `DisableRLS`:
      list/search/export through the control-database fallback plus the
      foreign-tenant export's `ErrNotFound` title) and
      `TestSessionReadsFailClosedOnSQLite` (`-tags sqlite`: both constructors
      refuse to forward the PostgreSQL SQL to a SQLite control file).
      Evidence (all exit 0 unless noted):
      `gofmt -l cmd internal` → empty; `go vet ./...` and `go vet -tags sqlite
      ./...` → clean; `go build ./...` and `go build -tags sqlite ./...` → OK;
      `env -u KEEL_TEST_DSN go test -count=1 ./internal/harnessapi ./cmd/keel`
      → harnessapi 3.453s, cmd/keel 3.889s; the same with
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable`
      and `-p 1` → harnessapi 28.372s, cmd/keel 12.109s;
      `go test -tags sqlite -count=1 ./internal/harnessapi -run
      TestSessionReadsFailClosedOnSQLite` → 0.526s;
      `go test -race -count=1 -p 1 ./internal/harnessapi -run
      'TestPGSession|TestSessionLister'` with the DSN → 4.033s (six tests: the
      lister keyset/title/RLS ones, both query ones, and the no-RLS fallback);
      `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0, 92 ok packages;
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0; `./scripts/binary-size.sh --base 8f04da61
      --budget-kb 4096` → keel linux/amd64 -4 KiB, arm64 +0; runtime +0/+0, OK.
      Remaining 3.3 callers: placement, fileplugin, boardintegration. 3.3
      stays unchecked until those land.
      **Progress (tenant-scoped transactions, feat/storage-tenant-scoped):**
      `Store.TenantScoped` now works on SQLite over the tenant file; the
      PostgreSQL RLS path is unchanged (same signature, same `app.tenant_id`
      transaction on the tenant pool). `sqliteSubset` gains `tenantScoped`;
      `sqliteBackend.tenantScoped` resolves exactly one tenant file through the
      existing catalog/LRU (`tenantDB`), begins one `BEGIN IMMEDIATE`
      `storage.Tx`, runs `fn(TenantTx{Tx, tenantID})`, commits on nil and rolls
      back on a caller/statement error or panic (the deferred rollback is never
      recovered, so the panic propagates), then releases the LRU reference.
      SQLite has no RLS or session setting: the file is the boundary, the
      adapter denies `ATTACH`/`DETACH` on every connection, the caller keeps its
      explicit `tenant_id` predicates, and no transaction spans files. SQLite
      has no `WITH CHECK`: the callback is trusted Go code, so a callback that
      writes another tenant's `tenant_id` would store a mislabeled row in the
      scoped file. A nil tenant is `ErrNoTenantScope` before the backend is
      touched; an unknown or uncatalogued tenant fails closed with `ErrNoTenant`
      and `fn` never runs (no file is created). A provisioned tenant whose file
      was never opened works on first use (the file is initialized before `fn`;
      a failing callback leaves it initialized). `OperatorScoped` (RLS bypass)
      stays `ErrUnsupported`. Tests
      (`internal/store/sqlite_tenant_scope_test.go`, `-tags sqlite`) pin
      commit/read-your-writes, caller/statement-error rollback, close/reopen
      durability, panic propagation + rollback, two-tenant file isolation
      (including a zero-row cross-tenant update), ATTACH refusal, nil/unknown/
      unroutable fail-closed with no callback and no file, first-use
      initialization, and concurrent writers serializing through the writer
      lock without lost updates or cross-file rows; `TestSQLiteUnsupportedFailsClosed`
      now expects TenantScoped to succeed and OperatorScoped to stay refused. No PG SQL,
      kernel, placement or superagent code changed. Evidence (all exit 0 unless
      stated; base `8f04da61`): `gofmt -l cmd internal` → empty;
      `go vet ./internal/store/... ./cmd/keel ./cmd/runtime` and the same with
      `-tags sqlite` → clean; `go build ./...` and `go build -tags sqlite
      ./...` → OK; `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/store/...` → store 3.301s, pgadapter 0.353s, sqliteadapter
      1.021s, storage 0.283s; `go test -race -count=10 -tags sqlite
      ./internal/store -run 'TestSQLiteTenantScoped'` → ok 27.360s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -count=1 ./internal/store/...` → store 13.567s (the RLS
      TenantScoped tests `TestRLSCrossTenantReadsReturnNoRows`,
      `TestRLSBlocksCrossTenantWrite`, `TestOperatorScopeSeesEveryTenant` and
      `TestTenantScopedRejectsNilTenant` all pass), pgadapter 0.409s,
      sqliteadapter 0.836s, storage 0.255s; `env -u KEEL_TEST_DSN go test
      -count=1 ./...` → exit 0 (92 ok packages);
      `openspec validate keel-storage-dialects --strict` → valid;
      `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base 8f04da61 --budget-kb 4096` → keel
      linux/amd64 +0, arm64 +0; runtime linux/amd64 +0, arm64 +0; OK.
      All callers listed in 3.3 are now off `*pgxpool.Pool` (contract ports or
      Store-level methods). The SSE LISTEN listener remains a deliberate
      PostgreSQL-only read path with the polling fallback; `Pool()` survives
      only for that listener, pgx-specific internals and tests.
      **Progress (owner-bot seed, feat/owner-seed-storage):** the Owner Bot
      bootstrap lookup moved from `st.Pool().Query` to
      `Store.FirstSuperAdminAccount` (same oldest-enabled-super-admin SQL,
      `ErrNotFound` → found=false). SQLite returns typed `ErrUnsupported`
      because the identity tables are not part of the tenant-file schema yet;
      commands still reject SQLite before this lookup. No pgx/Pool remains in
      the owner-bot path.
- [x] 3.4 Config-selected lite smoke: `keel serve --config keel.toml` with
      SQLite, no PostgreSQL, readiness, session, event, board task, restart and
      cross-tenant tests. The command/topology contract and full module graph
      are owned by `keel-runtime-architecture`; there is no `--store` contract.
      **Progress (kernel core session log, feat/kernel-sqlite-core, base
      `36832ba0`):** the kernel's core `LogStore` seam now has a SQLite
      implementation, and the store has the transaction handle the seam needs.
      New API: `store.BeginTenantTransaction` returns a
      `*store.TenantTransaction` (one `BEGIN IMMEDIATE` on exactly one tenant
      file; `Query`/`QueryRow`/`Exec`, idempotent `Commit`/`Rollback`, `Close`
      releases the tenant-pool reference exactly once; nil tenant
      `ErrNoTenantScope`, unknown tenant `ErrNoTenant`, use-after-close
      `ErrTenantTransactionClosed`); `store.TenantRead` is the
      non-transactional WAL read handle so Lookup/LoadEvents do not take the
      writer lock; both fail `ErrUnsupported` on the PostgreSQL/untagged path.
      `kernel.NewSQLite(*store.Store)` (`-tags sqlite`) supports BeginSession
      (session row read; Lease/ExternalState from that row), SessionTxn
      Append/Dedupe/FindToolCall/Commit/Rollback, LoadEvents,
      SaveCheckpoint/LoadCheckpoint/CheckpointByRequest, FindDedupe and
      SessionExists. Tenant schema v7 appends `external_status`, `owner`,
      `owner_epoch`, `lease_until` and the partial `events_assistant_scan`
      index (the adapter pins a v6 → v7 upgrade in `schema_v7_test.go`:
      existing rows and `next_seq` survive, the columns read as native/no-lease
      defaults, and the index exists). ClaimLease/ClaimScope/RenewLease/FinishLease/ReleaseLease/
      FindLease, checkpoint/request pruning, every compaction-task method and
      AddBlobRefs (non-empty) return typed `storage.ErrUnsupported`; the
      append intentionally omits PostgreSQL's edge user.message run wake.
      3.4 stays unchecked: what remains is the fenced lease authority and run
      pins (Claim/Renew/Finish/Release/FindLease), the append run wake,
      placement/admission/promotion, the SQLite blob-ref projection, and the
      config-selected lite graph (owned by `keel-runtime-architecture`; readiness +
      session/event/board + restart + cross-tenant smoke). Evidence (base
      `36832ba0` unless noted):
      `gofmt -l .` empty; `go vet ./...` and `go vet -tags sqlite ./...` clean;
      `go build ./...` and `go build -tags sqlite ./...` OK; default deps link
      0 modernc.org/sqlite, `-tags sqlite` links 3. `env -u KEEL_TEST_DSN go
      test -tags sqlite -count=1 ./internal/kernel ./internal/store/...` →
      kernel 1.818s, store 3.117s, sqliteadapter 0.875s, storage 0.169s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -p 1 -count=1 ./internal/kernel ./internal/store/...` → kernel
      19.401s, store 8.976s, sqliteadapter 0.875s (PG kernel suite stays
      green); `go test -race -count=10 -tags sqlite ./internal/kernel -run
      'TestSQLiteLog|TestNewSQLite'` → 21.672s, `./internal/store -run
      'TestSQLiteTenantTransaction|TestSQLiteTenantRead|TestTenantHandle'` →
      6.674s, `./internal/store/sqliteadapter -run 'TestTenantSchema|TestOpen'`
      → 13.810s; `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0;
      `openspec validate keel-storage-dialects --strict` → valid (the
      repository-wide `--all --strict` still reports the pre-existing,
      unrelated `plugin-trusted-context` failure); `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base 36832ba0 --budget-kb 4096` → keel
      linux/amd64 +8 KiB, arm64 +0; runtime linux/amd64 +12 KiB, arm64 +0; OK.
      **Progress (kernel fenced leases, feat/kernel-sqlite-leases, base
      `41384573`):** the six fenced lease verbs are implemented on
      `SQLiteStore` (`internal/kernel/sqlite_leases.go`, `-tags sqlite`):
      `ClaimLease`, `ClaimScope`, `RenewLease`, `FinishLease`, `ReleaseLease`,
      `FindLease`. The state machine is PGStore's: the session row is the
      authority (`owner`/`owner_epoch`/`lease_until`), the runs columns are a
      mirror written only inside the same tenant transaction, claim increments
      the session epoch and the run attempt count, expiry is strict
      `lease_until < now`, and the token checks preserve
      `ErrLeaseLost`/`ErrLeaseExpired`/`ErrStaleEpoch`/`ErrLeaseHeld`/
      `ErrNoRunnable`/`ErrNotFound`; `Found` uses PG's
      `owner IS NOT NULL AND lease_until IS NOT NULL`. Tenant schema v8
      (append-only; v1-v7 untouched) adds
      `runs.read_watermark INTEGER NOT NULL DEFAULT 0`. `FinishLease` applies
      the done/requeue/failed/cancelled policy (including the `inputSeqs`
      read-through probe and the failed-attempt flag), clears both leases under
      the token, and writes PG's two independent monotonic columns:
      `cursor_seq = MAX(cursor_seq, req.Cursor)` and
      `read_watermark = <proven read-through>`. A claim delivers
      `Lease.ReadWatermark` from that column, so an attempt that loaded seq1
      while seq2 arrived and finished at cursor 3/read-through 1 hands the
      successor PendingInput=true and ReadWatermark=1. A non-empty
      `FinishRequest.Loadout` fails closed with `storage.ErrUnsupported` before
      any write (the fence-only OwnerEpoch echo is allowed); `ReleaseLease`
      returns the run to pending and keeps unread input and the read point.
      `ClaimScope` checks the session authority and the run mirror (a live
      mirror with an expired authority is `ErrLeaseHeld`) and refuses external
      sessions. Every mutation is one `BEGIN IMMEDIATE` transaction on one
      tenant file; every statement carries `tenant_id`; no transaction spans
      files. `ClaimLease` is the global fan-out: new
      `Store.ListInitializedTenantIDs` lists only initialized tenant files
      (listing never opens an unused tenant), each file's oldest claimable run
      is read under one `now`, the candidates merge by
      `(updated_at, tenant_id, session_id)`, and each attempt tries only the
      globally oldest in that file's transaction; a lost candidate makes the
      next attempt take a fresh snapshot (bounded by PG's `claimScanAttempts`),
      exactly PG's loop. A missing initialized tenant file fails the scan
      instead of counting as an empty queue. Still unsupported: the edge
      `user.message` run wake, run loadout pins, blob refs,
      placement/admission/promotion, pruning/compaction and the
      config-selected lite graph (owned by `keel-runtime-architecture`). 3.4 stays
      unchecked.
      Tests: `internal/kernel/sqlite_leases_test.go` covers claim scope/find,
      renew, forced and real-time expiry, stale tokens, expiry takeover
      (`Reclaimed`/epoch/attempts), the finish outcome policy, the `inputSeqs`
      probe, the read-watermark/requeue regression (next claim gets watermark 1,
      not cursor 3), cursor monotonicity, release, re-claim after requeue, the
      loadout fail-closed refusal, the global two-tenant fan-out
      (order/limit/no double claim/external skip), global expired-run reclaim,
      lost-candidate rescan, missing initialized-file refusal, concurrent
      single-winner claims, concurrent global no-double-claim, restart
      durability and tenant isolation; `sqlite_test.go` keeps the non-lease
      unsupported methods typed; `internal/store/sqlite_store_test.go` covers
      `ListInitializedTenantIDs`, `sqlite_disabled_test.go` pinpoints its
      untagged `ErrUnsupported`, and
      `internal/store/sqliteadapter/schema_v8_test.go` pins the v7 → v8 upgrade.
      Evidence (base `41384573`, all exit 0 unless noted; review-fix round
      included): `gofmt -l .` empty; `go vet ./...` and
      `go vet -tags sqlite ./...` clean; `go build ./...` and `go build
      -tags sqlite ./...` OK; `env -u KEEL_TEST_DSN go test
      -count=1 ./internal/kernel ./internal/store` → kernel 1.337s, store
      0.179s; the same with `-tags sqlite` → kernel 2.701s, store 3.344s,
      sqliteadapter 0.889s; `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -p 1 -count=1 ./internal/kernel ./internal/store/...` → kernel
      20.660s, store 7.219s, pgadapter 0.433s, sqliteadapter 0.913s, storage
      0.334s (PG lease suites stay green); `go test -race -count=1 -tags sqlite
      ./internal/kernel -run 'TestSQLite(Log|Lease|NewSQLite)'` → 8.463s;
      `go test -count=10 -tags sqlite ./internal/kernel -run
      'TestSQLiteLease'` → 6.960s; `go test -race -count=1 -tags sqlite
      ./internal/store ./internal/store/sqliteadapter -run
      'TestSQLite(ListInitializedTenantIDs)|TestTenantSchema|TestTenantScoped|
      TestTenantRead|TestTenantHandle'` → 1.657s / 2.726s; `env -u
      KEEL_TEST_DSN go test -count=1 ./...` → exit 0 (the pre-existing
      `internal/servicehost TestApplyModelsKeepsTheWorkerClaiming` flake was
      seen in earlier runs and reproduces on base `41384573`: isolated runs on a
      pristine base archive failed 2 of 5); `openspec validate
      keel-storage-dialects --strict` → valid, and `openspec validate --all
      --strict` → 54 passed, 0 failed; `git diff --check` → exit 0;
      `./scripts/binary-size.sh --base 41384573 --budget-kb 4096` → OK (keel
      and runtime, linux/amd64 + arm64, all +0 bytes).
      **Progress (embedded SSE wakeups, feat/sqlite-inproc-notify):** SQLite is an
      embedded front-end, not a database service. Committed kernel/SQLite appends
      publish `(tenant_id, session_id, seq)` to a coalescing in-process session
      bus (`Store.SubscribeSessionEvents`/`PublishSessionEvent`); `httpapi.Hub`
      subscribes directly on SQLite instead of opening a pgx LISTEN connection,
      and the SSE safety scan is 30s rather than the 5s polling primary. PG keeps
      its trigger + LISTEN path. `ListenNotify` stays false for SQLite because it
      describes a database-level cross-process primitive; the local bus is
      best-effort and single-process. Tests: store bus coalescing/tenant
      isolation/cancel, SQLite kernel commit wake, SQLite Hub local subscription.
      A per-tenant Go write coordinator (queue concurrent callers instead of
      SQLite busy-wait) remains a documented next front-end step.
      **Progress (run integration parity, feat/kernel-sqlite-integration, base
      `3d8bfba8`):** the remaining per-session kernel gaps a real worker/run
      needs are closed on SQLite. `SessionTxn.Append` now performs PostgreSQL
      pgTxn.Append's edge `user.message` wake in the SAME tenant transaction:
      one upsert that leaves an executing run `running`, leaves a
      placement-queued run `queued`, makes anything else `pending`, sets
      `pending_input`, and never wakes an external session. The tenant schema
      has no placement `group_id`, so a settled run wakes to `pending` (PG's
      ungated path); placement itself stays out. `SQLiteStore` implements
      `RunPinStore`: `PinRunLoadout` (fenced id/revision write under the session
      lock, PG's zero-preserving shape), `ReadRunPin` (status/owner/epoch/
      attempts/cursor/loadout/pending/watermark from the run row; missing
      session `ErrNotFound`, no run row found=false) and `RecordRead`
      (fenced monotonic `read_watermark`). Tenant schema v9 (appended; v1-v8
      untouched) adds `runs.loadout_id` (`TEXT NOT NULL DEFAULT ''`),
      `loadout_revision`, `loadout_generation` and `loadout_owner_epoch`
      (`INTEGER NOT NULL DEFAULT 0`), and `schema_v9_test.go` pins the v8 → v9
      upgrade (old values, zero defaults, write/reopen). `FinishLease` writes
      the loadout identity/generation/epoch now instead of refusing a non-empty
      pin, in the settle transaction; a new claim clears the previous owner's
      pin; `read_watermark` stays independent (`cursor_seq` vs watermark).
      `AddBlobRefs` runs inside the SQLite session transaction:
      `INSERT ... SELECT` admits only a complete same-tenant blob,
      `(blob, session, event seq)` makes a replay/duplicate a no-op, and
      `ref_count` moves only when the insert created the row; the writer lock
      excludes the sweeper, so PG's savepoint/FK-race path is unnecessary and
      the TTL safety property holds. Unsupported stays typed: pruning,
      compaction tasks and placement. New tests
      (`sqlite_edge_wake_test.go`, `sqlite_pins_test.go`,
      `sqlite_blobrefs_test.go`) cover append-only wake (rollback leaves no
      run), external/queued/running outcomes, concurrent commits → one run
      row, fenced pins and monotonic reads, restart durability, tenant
      isolation, settle loadout, claim clearing, blob refs through
      user/assistant/tool messages, dedupe/rollback and sweeper protection.
      Evidence (all exit 0 unless noted): `gofmt -l .` empty; `go vet ./...`
      and `go vet -tags sqlite ./...` clean; `go build ./...` and `go build
      -tags sqlite ./...` OK; `env -u KEEL_TEST_DSN go test -count=1
      ./internal/kernel ./internal/store` → kernel 2.010s, store 0.483s; the
      same with `-tags sqlite` → kernel 3.889s, store 4.544s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -p 1 -count=1 ./internal/kernel ./internal/store/...` → kernel
      21.556s, store 13.406s, pgadapter 0.465s, sqliteadapter 1.369s, storage
      0.358s; `go test -race -count=1 -tags sqlite ./internal/kernel -run
      'TestSQLite'` → 25.169s; `go test -count=10 -tags sqlite
      ./internal/kernel -run 'TestSQLite(Lease|Edge|RunPin|BlobRef)'` →
      12.277s; `go test -race -count=1 -tags sqlite ./internal/store
      ./internal/store/sqliteadapter -run
      'TestSQLite|TestTenantSchema|TestTenantScoped|TestTenantRead|TestTenantHandle'`
      → 43.305s / 5.520s; `go test -count=20 -tags sqlite
      ./internal/store/sqliteadapter` → 18.983s; `go test -tags sqlite
      ./internal/store/... ./internal/kernel ./internal/handoff
      ./internal/httpapi ./internal/placement/... ./internal/harnessapi` → all
      ok; `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0; `openspec
      validate --all --strict` → 54 passed, 0 failed; `git diff --check` →
      exit 0; `./scripts/binary-size.sh --base 3d8bfba8 --budget-kb 4096` → OK
      (keel and runtime, linux/amd64 + arm64, all +0 bytes).
      **Progress (per-tenant write coordinator, feat/sqlite-write-coordinator,
      base `3d8bfba8`):** SQLite is embedded in the Keel process, so the
      kernel/tenant write paths now queue in a per-tenant FIFO in Go before
      entering SQLite's writer lock instead of each waiting inside the busy
      handler. `internal/store/sqlite_write_coordinator.go` (`-tags sqlite`)
      adds `tenantWriteCoordinator.acquire(ctx, tenantID) (release func(),
      error)`: one slot per tenant file, waiters granted in arrival order,
      cancellation while queued returns `ctx.Err` with no transaction and no
      queue entry, different tenants have independent queues, and `close()`
      wakes queued callers with a typed error so shutdown cannot strand them.
      The slot precedes `BEGIN IMMEDIATE` and is released after
      Commit/Rollback/Close (a `sync.Once` release makes it idempotent); the
      combined release also drops the tenant-pool reference. Wired into
      `tenantScoped`, `beginTenantTransaction`/`TenantTransaction` (the kernel
      `SessionTxn` and `SaveCheckpoint` path) and `sqliteBackend.appendEvent`,
      so `Store.AppendEventDedup`/`AppendEvent` queue too; the PostgreSQL
      append path is untouched. SQLite's single-writer rule, WAL read
      concurrency, `busy_timeout` and durability are unchanged: the queue only
      precedes the writer lock, and a second process on the same files remains
      outside the supported profile. Not yet routed (still bounded by
      `busy_timeout`, returning `ErrTransient` on expiry): control-database
      `CreateTenantReport`/`Migrate`, `Store.CreateSession`,
      `Store.SaveCheckpoint` (the kernel checkpoint path uses
      `BeginTenantTransaction` and is queued), `Store.UpsertTaskCardRow`,
      `Store.CreateSubmission`, the Store-level run queue (`EnqueueRun`/
      `ClaimRun`/`RenewLease`/`FinishRun`/`RequeueRun`/`CancelQueuedRun`/
      `ParkRun`; the kernel lease verbs use `BeginTenantTransaction` and are
      queued), durable tasks/projections, blob/byte-usage writes, plugin
      platform state/config/dependency, file manifest/snapshot, approval
      provenance, notifications and any direct `ControlDB()` write;
      docs/SQLITE.md lists the same set. Tests
      (`internal/store/sqlite_write_coordinator_test.go`, `-tags sqlite`) pin
      16 concurrent `BeginTenantTransaction`/`TenantScoped` writers with a 1ms
      busy timeout all succeeding with no `ErrTransient` and no lost
      read-modify-write, FIFO grant order, queued cancellation (no callback,
      no waiter/slot), concurrent different-tenant writers, release on
      commit/rollback/close/panic/unknown-tenant failure, restart with a clean
      coordinator, 24 concurrent `AppendEventDedup` appends plus a
      same-dedupe-key burst, WAL visibility of uncommitted writes, and close
      waking waiters. Evidence (base `3d8bfba8`, exit 0 unless stated):
      `gofmt -l .` empty; `go vet ./...` and `go vet -tags sqlite ./...`
      clean; `go build ./...` and `go build -tags sqlite ./...` OK;
      `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/store/...` → store 5.041s, pgadapter 0.511s, sqliteadapter
      1.597s, storage 0.403s; the same without the tag → store 1.008s,
      pgadapter 0.940s, sqliteadapter 1.766s, storage 0.867s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -p 1 -count=1 ./internal/store/...` → store 20.728s, pgadapter
      0.360s, sqliteadapter 1.843s, storage 0.201s; `go test -race -count=10
      -tags sqlite ./internal/store -run
      'TestSQLiteWriteCoordinator|TestSQLiteTenantScoped|TestSQLiteTenantTransaction|TestTenantHandle'`
      → 109.323s; `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0;
      `openspec validate keel-storage-dialects --strict` → valid and
      `openspec validate --all --strict` → 54 passed, 0 failed; `git diff
      --check` → exit 0; `./scripts/binary-size.sh --base 3d8bfba8
      --budget-kb 4096` → keel/runtime linux/amd64 and arm64 all +0 bytes,
      OK. 3.4 stays unchecked: the config-selected lite graph (owned by
      `keel-runtime-architecture`) and the remaining write APIs above are still open.
      **Progress (all SQLite writes coordinated, feat/sqlite-write-coverage,
      base `9ce55fed`):** every supported SQLite Store write now takes a Go
      FIFO write slot keyed to the file it writes before the first statement,
      so concurrent callers queue in-process with context cancellation instead
      of waiting inside `busy_timeout`. The coordinator is generic over the key:
      tenant files keep one queue per tenant id, and the control database gets
      one queue keyed to the control file, not a tenant. New internal helpers
      (`internal/store/sqlite_write_helpers.go`) are `withTenantWrite` (one or
      more statements on the resolved tenant file), `withTenantWriteTx` (one
      `BEGIN IMMEDIATE` transaction with commit-on-nil),
      `withControlWrite`/`withControlWriteTx` for the control file, and the
      `coordinatedControlDB`/`coordinatedControlTx` pair returned by
      `Store.ControlDB()`, which queues `Exec`/`Begin` and releases the control
      slot from Commit/Rollback. Every helper releases on all return paths,
      including panic. Slot order is fixed: one tenant slot or the control slot;
      the only nesting is the first open of a tenant file (tenant slot held,
      then the control slot for the `initialized = 1` catalog row), and no
      control-slot holder ever needs a tenant slot. Reads (`TenantRead`,
      `Load`/`List`, catalog reads) still take no slot and remain WAL reads.
      Migrated call sites: tenant `CreateSession`, `SaveCheckpoint`,
      `CreateSubmission`, `UpsertTaskCardRow`, durable tasks
      (`CreateTask`/`SaveTask`/`InsertTaskEventRow`/`ReplaceTaskSessionProjection`),
      blobs (`CreateBlob`/`AppendChunk`/`CompleteBlob`/`AddRef`/`SetBlobExpiry`/
      thumb state/`ReleaseExpired`'s per-tenant reap) and byte usage, plugin
      state/config/dependency, file manifest/stale deletion/session snapshot,
      notifications, approval provenance, and the Store-level run queue
      (`EnqueueRun`/`ClaimRun`/`RenewLease`/`FinishRun`/`RequeueRun`/
      `CancelQueuedRun`/`ParkRun`); the already-queued `TenantScoped`,
      `BeginTenantTransaction`/`TenantTransaction`, kernel `SessionTxn` and
      event append keep their behavior. Control `CreateTenantReport`,
      `Store.Migrate`, the first-open catalog update and every
      `Store.ControlDB()` write now share the control queue. The tenant pool
      also serializes a cold open per tenant (the open gate), so the adapter
      schema migration and `tenant_meta` pin write an unpublished file with no
      competing Store writer; those are the only intentional exceptions and are
      documented in docs/SQLITE.md. No PostgreSQL code or SQL changed; the
      adapter's error taxonomy and the event-append transient retry budget are
      unchanged. Tests (`internal/store/sqlite_write_coverage_test.go`,
      `-tags sqlite`) pin: a deliberately held tenant slot makes ordinary
      single-statement and transactional Store writes across every family
      block (the discriminating replacement for high-concurrency-only
      evidence); a 1ms `busy_timeout` mixed concurrent workload over task
      cards/submissions/byte usage/plugin state/config/dependency/file
      manifest/snapshots/notifications/approvals/blob chunks+refs and the run
      queue completes with no `ErrTransient` and exact totals; control
      `CreateTenantReport`/`Migrate`/first-open catalog update/`ControlDB()`
      Exec and Begin all block behind a held control slot and a control
      transaction blocks tenant creation until commit; queued cancellation on
      both queues leaves no row/slot; tenant B writes complete while tenant A's
      slot is held; panic, invalid-SQL rollback and a Store checkpoint
      requestId conflict release the slot; restart preserves one row per family
      with a clean coordinator. Evidence (base `9ce55fed`, all exit 0 unless
      stated): `gofmt -l .` empty; `go vet ./...` and `go vet -tags sqlite
      ./...` clean; `go build ./...` and `go build -tags sqlite ./...` OK;
      `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/store/...` → store 4.628s, pgadapter 0.407s, sqliteadapter
      1.463s, storage 0.312s; the same without the tag → store 0.484s,
      pgadapter 0.423s, sqliteadapter 1.334s, storage 0.334s;
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_v06_test?sslmode=disable
      go test -p 1 -count=1 ./internal/store/...` → store 14.104s, pgadapter
      0.328s, sqliteadapter 1.248s, storage 0.119s; `go test -race -count=10
      -tags sqlite ./internal/store -run
      'TestSQLite(WriteCoordinator|OrdinaryStoreWritesWaitForTenantSlot|MixedStoreWritesQueueWithoutLoss|ControlWritesSerializeOnTheControlFile|WriteCancellationWhileQueued|TenantWritesDoNotShareAQueue|WriteSlotReleasedOnPanicAndRollback|CoordinatedWritesSurviveRestart|ControlDBBeginReleasesOnRollback|InvalidSQLInsideTenantWriteReleases|TenantScoped|TenantTransaction)|TestTenantHandle'`
      → ok 126.517s; `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/kernel ./internal/handoff ./internal/httpapi
      ./internal/harnessapi` → kernel 4.436s, handoff 1.000s, httpapi 2.498s,
      harnessapi 2.954s; `env -u KEEL_TEST_DSN go test -count=1 ./...` → exit 0;
      `openspec validate keel-storage-dialects --strict` → valid and
      `openspec validate --all --strict` → 54 passed, 0 failed; `git diff
      --check` → exit 0; `./scripts/binary-size.sh --base 9ce55fed
      --budget-kb 4096` → keel/runtime linux/amd64 and arm64 all +0 bytes, OK.
      3.4 stays unchecked: the config-selected lite graph, provider surfaces
      and remaining unsupported PostgreSQL-only APIs are still open.
- [x] 3.5 Record process RSS and document the lightweight profile limits.
- [x] 3.6 Kernel-only restart benchmark: control DB open/version check + HTTP
      listen ≤1s with DB/gateway/sidecars staying up; MCP/skill/plugin
      discovery runs after readiness and never blocks it.

## 4. Parity and close (Phase 3)

- [x] 4.1 Durable plugin-action contract: static plugins only; every mutating
      action is a DB task with state/lease/idempotency and explicit
      unknown-outcome semantics; external services (MCP pool, BU/CU, SSE)
      keep only ephemeral state and never write the primary DB.
      **Disposition (2026-12-01): transferred to `keel-plugin-runtime`,
      not implemented in this change.** Audited the actual surface; the
      contract is not implemented and is not claimed here. The product
      lifecycle path (`harnessext.Manager`) is synchronous and durable through
      the inventory row + durable approval decision + audit row only; there is
      no task row with state/lease/idempotency or a host-side reclaimer.
      `internal/pluginhost` defines per-call idempotency keys, a plugin-owned
      durable `IdempotencyStore`, `ErrOutcomeUnknown` and `Resolve(method,key)`,
      but neither `cmd/keel` nor `cmd/runtime` constructs
      `pluginregistry`/`pluginhost`, so no product path dispatches a static
      process-plugin action. No plugin-action task table was added here: a
      state machine without a dispatcher/reclaimer would be an unused claim.
      `keel-plugin-runtime` owns the assembly, dispatcher, reclaimer, table and
      all implementation/verification tasks for this contract.
      Boundary documented in `docs/SQLITE.md` "Durable plugin-action boundary".
- [x] 4.2 Auth/accounts/grants/quota/plugins/skills/MCP/superagent/board
      integration on SQLite with capability gates.
- [x] 4.3 Remove the public PostgreSQL escape hatch; callers depend only on the
      contract; the Keel board mount is wired to the storage adapter interface
      (2.7), while removing the core `Pool()`/`Acquire()` escape hatches
      remains open.
      **Progress (storage parity follow-up, feat/storage-parity):** the public
      production escape hatches are gone. `Store.Acquire()` is deleted;
      `Store.Pool()` is renamed `Store.PoolForTest()` and is referenced only by
      test fixtures (no production caller); `RequirePostgres` checks the
      backend/handle directly. New contract-shaped seams replace the production
      uses: `Store.PoolStats()` (pgx stats projection for metrics, nil on
      SQLite) and `Store.ListenNotifications(ctx, channel, deliver)` (the SSE
      LISTEN loop, `ErrUnsupported` on SQLite). `Store.ControlDB()` remains the
      control-level contract handle (handoff audit, kernel leases, placement
      wiring, session fallback) and is never a tenant-file handle. Evidence:
      `internal/store/pool_seam.go`, `internal/httpapi/hub.go`,
      `cmd/runtime/main.go`, `go build ./...`, `go build -tags sqlite ./...`,
      `go vet ./...`, `go vet -tags sqlite ./...` all exit 0.
- [x] 4.4 Final gates: PG regression, SQLite conformance, Windows/macOS/Linux,
      memory evidence, kernel restart SLO, docs/RUNBOOK, strict OpenSpec
      validation and archive.
      **Progress (storage parity follow-up, feat/storage-parity):** tenant
      schema v13 closes the remaining tenant-local product gaps. Stored model
      settings/history, encrypted tenant secrets (KEEL_SECRET_KEY, AES-256-GCM),
      MCP OAuth credentials/pending browser steps (in-process refresh lock;
      cross-process exclusivity not claimed), and MCP app contexts are
      implemented on SQLite with the PostgreSQL API and wired in `keel serve`
      (`/v1/settings/models`, `/v1/settings/secrets`, `/v1/mcp/...` context and
      sign-in endpoints when configured). The plugin inventory/audit
      (control schema v4) is verified end-to-end by
      `TestLiteServePluginLifecycleSQLiteE2E` (disable → audit → restart →
      disabled). Evidence: default `go test ./...` exit 0 (99 ok packages);
      `go test -tags sqlite ./internal/store/... ./cmd/keel` green; new tests
      `TestTenantSchemaUpgradesFromV12ToV13`,
      `TestSQLiteModelSettingsLifecycleAndRestart`,
      `TestSQLiteModelSettingsConcurrentGuard`,
      `TestSQLiteTenantSecretsEncryptedAtRest`,
      `TestSQLiteMCPOAuthCredentialsAndPending`,
      `TestSQLiteMCPOAuthRefreshLockInProcess`,
      `TestSQLiteMCPAppContextOverwriteAndRestart`,
      `TestLiteServeModelSettingsSQLiteE2E`,
      `TestLiteServeTenantSecretsSQLiteE2E`,
      `TestServeMCPOAuthWiringSQLite`. Commands (all exit 0):
      `gofmt -l cmd internal` empty; `git diff --check` clean;
      `openspec validate keel-storage-dialects --strict` valid;
      `go build ./...`, `go build -tags sqlite ./...`,
      `go build -tags 'sqlite keel_board_sqlite' ./...`;
      `env -u KEEL_TEST_DSN go test -count=1 ./...` (99 ok packages, 0 FAIL);
      `env -u KEEL_TEST_DSN go test -count=1 -tags sqlite
      ./internal/store/... ./cmd/keel ./internal/httpapi ./internal/kernel
      ./internal/mcp/oauth ./internal/harnessext ./cmd/runtime` green;
      `env -u KEEL_TEST_DSN go test -count=1 -tags 'sqlite keel_board_sqlite'
      ./cmd/keel` green; real PG on a fresh database
      (`createdb keel_parity_test`; the shared `keel_v06_test` carries an
      unrelated legacy `superagent_work_items` fixture that blocks migration):
      `KEEL_TEST_DSN=postgres://kzf@localhost:5432/keel_parity_test?sslmode=disable
      go test -count=1 -p 1 ./internal/store/... ./cmd/runtime
      ./internal/httpapi ./cmd/keel` green, the same with `-tags sqlite` on
      `./internal/store/... ./cmd/keel` green; `-race` on the new SQLite store
      tests and the three serve tests green (fresh `GOCACHE`/`GOTMPDIR`: the
      shared Go cache emitted standard-package read errors mid-run, the same
      pre-existing environment issue recorded in 3.2); Windows compile
      `GOOS=windows GOARCH=amd64 go build ./...` and the same with `-tags
      sqlite` and `-tags 'sqlite keel_board_sqlite'` green.
      **Final gates (2026-12-01, v0.8.0):** CI run `46636179376` at `c83a15cc`
      success: macOS-equivalent Linux `go test -race -p 1 ./...` against real
      PostgreSQL 18, `-tags keel_board_sqlite`, `-tags sqlite`, combined
      `sqlite keel_board_sqlite` lite graph, and Windows `go test -p 1 ./...`
      all green; PI Conformance `46636179358` green. Release `46636179513`
      published 22 assets; `SHA256SUMS.txt` covers 21 artifacts and all 21
      verified OK. macOS arm64 release extract: thin `keel` 57,800,978 B /
      archive 33,255,514 B, `keel-full` 129,578,658 B / 105,037,683 B,
      `keel-lite` 62,626,002 B / 35,273,896 B, all `keel 0.8.0`; thin first
      run through a local mirror downloaded PG 18.7.0, initialized the cluster
      and answered `/v1/health` 200; lite SQLite `serve --project` answered 200
      with tenant/control SQLite files and no PostgreSQL process, process-tree
      RSS 64,048 KB, no orphans. Kernel restart SLO remains the archived
      runtime evidence (idle 0.195 s) and `hotrestart` CI tests. Windows
      real-machine acceptance stays with the Owner per 2026-11-30 decision.
      `openspec validate --all --strict` green; this change archives after the
      final commit.
