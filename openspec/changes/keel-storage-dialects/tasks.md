# Tasks: keel-storage-dialects

## 1. Contract extraction (Phase 0, PG only)

- [ ] 1.1 Add the low-level storage contract: `DB`, `Tx`, `Conn`, `Rows`,
      `Row`, `Result`, capabilities and normalized errors.
- [ ] 1.2 Implement the PostgreSQL adapter over `pgxpool`; move pgx error
      classification into the adapter.
- [ ] 1.3 Refactor `internal/store` fields and helpers to the contract; replace
      `pgx.ErrNoRows`/exported `pgx.Tx`/`pgx.Row` where the contract carries
      them. Keep `Pool()` as an explicit PostgreSQL-only escape hatch for now.
- [ ] 1.4 Add tests for error normalization, transaction rollback/commit and
      capability refusal.
- [ ] 1.5 Run the full existing PG suite unchanged: `go test -p 1 ./...`,
      real-PG `cmd/keel`/`harnessapi`/`boardintegration`, placement, toolauth.
- [ ] 1.6 Evidence: exact commands/exit codes, PG-only; no SQLite claim.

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
- [ ] 3.2 Implement the corresponding `Store` methods with explicit tenant
      predicates; unsupported operations return `ErrUnsupported`.
- [ ] 3.3 Replace external `*pgxpool.Pool` callers in dependency order
      (placement, kernel PG log, superagentstore, pluginstore, fileplugin,
      handoff, boardintegration) with contract ports or SQLite-capable
      implementations.
- [ ] 3.4 `keel serve --store sqlite` smoke: no PostgreSQL, readiness, session,
      event, board task, restart, cross-tenant tests.
- [ ] 3.5 Record process RSS and document the lightweight profile limits.

## 4. Parity and close (Phase 3)

- [ ] 4.1 Auth/accounts/grants/quota/plugins/skills/MCP/superagent/board
      integration on SQLite with capability gates.
- [ ] 4.2 Remove the public PostgreSQL escape hatch; callers depend only on the
      contract.
- [ ] 4.3 Final gates: PG regression, SQLite conformance, Windows/macOS/Linux,
      memory evidence, docs/RUNBOOK, strict OpenSpec validation and archive.
