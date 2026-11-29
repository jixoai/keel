# Tasks: keel-storage-dialects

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

- [ ] 2.1 Implement `sqliteadapter` for board `store`/`syncstore`/`audit`/
      `automation`/`log` with adapter-owned migrations, WAL, busy timeout,
      foreign keys and `BEGIN IMMEDIATE` writes.
- [ ] 2.2 Declare capabilities truthfully (`Durable`, `Migrations`,
      `CrossProcessLeases=false` unless implemented, `ListenNotify=false`).
- [ ] 2.3 Run `conformance.RunStorage` against memory, PG and SQLite; add
      cross-tenant and concurrent-writer tests.
- [ ] 2.4 Wire explicit adapter selection in `cmd/board` and the Keel board
      mount; unsupported required capabilities fail with `ErrUnsupported`.
- [ ] 2.5 Board SQLite smoke: start, write/read, restart, durability; PG suite
      remains green.
- [ ] 2.6 Evidence in the board repo and Keel board-mount tests.

## 3. Core SQLite minimal runtime (Phase 2)

- [ ] 3.1 SQLite schema/migrations for tenant, session, event, checkpoint, run,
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
      No runs/blobs/task_events yet; the `cell` column is always 'default'
      (per-cell routing remains for 3.3-3.5).
      Evidence: `go test -count=1 ./internal/store/sqliteadapter/...` → ok,
      exit 0; restart, foreign-file, newer-version, checksum-mismatch,
      missing-ledger, control-vs-tenant identity, WAL, foreign_keys,
      busy_timeout→ErrTransient, sub-ms busy rounding, synchronous=NORMAL/
      FULL/OFF-refusal, connection/cache bounds, concurrent-migration,
      savepoint and no-PostgreSQL-constructs tests are in
      `sqliteadapter_test.go`.
- [ ] 3.2 Implement the corresponding `Store` methods with explicit tenant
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
      file is refused while control-only readiness still passes. `keel serve
      --store sqlite` is intentionally still absent (3.4): the subset is not
      enough for the full serve graph.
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
- [ ] 3.3 Replace external `*pgxpool.Pool` callers in dependency order
      (placement, kernel PG log, superagentstore, pluginstore, fileplugin,
      handoff, boardintegration) with contract ports or SQLite-capable
      implementations.
- [ ] 3.4 `keel serve --store sqlite` smoke: no PostgreSQL, readiness, session,
      event, board task, restart, cross-tenant tests.
- [ ] 3.5 Record process RSS and document the lightweight profile limits.
- [ ] 3.6 Kernel-only restart benchmark: control DB open/version check + HTTP
      listen ≤1s with DB/gateway/sidecars staying up; MCP/skill/plugin
      discovery runs after readiness and never blocks it.

## 4. Parity and close (Phase 3)

- [ ] 4.1 Durable plugin-action contract: static plugins only; every mutating
      action is a DB task with state/lease/idempotency and explicit
      unknown-outcome semantics; external services (MCP pool, BU/CU, SSE)
      keep only ephemeral state and never write the primary DB.
- [ ] 4.2 Auth/accounts/grants/quota/plugins/skills/MCP/superagent/board
      integration on SQLite with capability gates.
- [ ] 4.3 Remove the public PostgreSQL escape hatch; callers depend only on the
      contract.
- [ ] 4.4 Final gates: PG regression, SQLite conformance, Windows/macOS/Linux,
      memory evidence, kernel restart SLO, docs/RUNBOOK, strict OpenSpec
      validation and archive.
