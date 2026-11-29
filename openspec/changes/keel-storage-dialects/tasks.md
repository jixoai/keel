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

- [ ] 3.1 SQLite schema/migrations partitioned as a control DB plus one DB per
      tenant/cell (not per session): tenant, session, event, checkpoint, run,
      task and plugin_task paths share the tenant file so transactions stay
      atomic; adapter-owned, idempotent; only the control DB and active tenant
      files are opened at boot (LRU for idle files).
- [ ] 3.2 Implement the corresponding `Store` methods with explicit tenant
      predicates; unsupported operations return `ErrUnsupported`.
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
      contract; wire the Keel board mount to the storage adapter interface.
- [ ] 4.4 Final gates: PG regression, SQLite conformance, Windows/macOS/Linux,
      memory evidence, kernel restart SLO, docs/RUNBOOK, strict OpenSpec
      validation and archive.
