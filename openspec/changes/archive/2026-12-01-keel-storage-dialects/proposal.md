# Proposal: keel-storage-dialects

## Why

Keel's core persistence is hard-wired to PostgreSQL: `internal/store` is a
20k-line package whose methods use `pgx`, `pgxpool`, PostgreSQL JSONB/array
SQL, advisory locks and RLS directly, and several other packages
(placement, kernel PG log, superagentstore, pluginstore, fileplugin,
boardintegration) also take `*pgxpool.Pool`. The product therefore always
carries an embedded PostgreSQL runtime even when a deployment only needs a
small, single-process board/agent workload where SQLite would use far less
memory.

The owner requires a real storage abstraction: PostgreSQL and SQLite are both
first-class adapters. The board module is an independent plugin that depends on
the storage contract, and the superagent plugin depends on the board plugin for
communication.

## What Changes

- **BREAKING**: introduce a dialect-neutral storage contract (connection,
  transaction, rows, errors, capabilities, migrations) and move PostgreSQL
  behind a `postgres` adapter. Existing `Store` methods keep one public API,
  but they no longer reach a concrete `*pgxpool.Pool`.
- Add a **SQLite adapter** (pure Go, no cgo) for the core runtime and for the
  board storage interfaces. SQLite is selected explicitly; there is no silent
  fallback to memory or PostgreSQL.
- Define capability semantics instead of assuming every backend has every
  feature: durable rows, migrations, cross-process leases, RLS-equivalent
  isolation, listen/notify. An unsupported capability returns a typed
  `ErrUnsupported` at startup or at the operation boundary.
- Preserve tenant isolation in SQLite at the repository/transaction layer
  (every query carries `tenant_id`) because SQLite has no RLS; PG keeps RLS as
  the second line of defence.
- Board plugin: the `keel-board` storage interfaces get a SQLite adapter with
  the same conformance suite as PostgreSQL; the board plugin selects the
  adapter from configuration. Superagent continues to depend only on the board
  plugin service, never on a concrete database.
- Add a lightweight SQLite startup path with a real smoke test (serve, session,
  event, board task, restart durability) and memory measurement; no claim of
  full PG feature parity until the parity matrix is green.
- Delete PostgreSQL-only assumptions from callers where the contract now owns
  them (pool access, error classification, transaction types).

## Capabilities

### New Capabilities

- `storage-dialects`: the dialect-neutral storage contract, configuration,
  capability model, migration ownership and error taxonomy.
- `storage-sqlite`: SQLite adapter semantics (schema, transactions, WAL,
  busy/locking, tenancy, durability, unsupported-feature behaviour).

### Modified Capabilities

None. The board/superagent plugin behavior is preserved by the existing
`plugin-split` and `agent-board-sync` specs; this change supplies the dialect
adapters and capability model behind them.

## Impact

- Core code: `internal/store` (~81 files / 279 methods), `internal/placement`,
  `internal/kernel` PG log, `internal/superagentstore`, `internal/pluginstore/pg`,
  `internal/fileplugin`, `internal/boardintegration`, `internal/handoff`,
  `cmd/keel`, `cmd/runtime`, `cmd/chaos`, tests and CI.
- Board repo: `storage`, `store`, `syncstore`, `audit`, `automation`, `log`,
  `pgadapter` counterpart, `conformance`, `cmd/board`; Keel board mount.
- Dependencies: add a pure-Go SQLite driver; PostgreSQL remains the full-feature
  production backend.
- Data: SQLite uses its own schema/migrations; no PostgreSQL data is migrated
  implicitly. A deployment chooses a backend at initialization.
- Compatibility: **none**. A SQLite deployment cannot be opened as PostgreSQL
  (or vice versa); the DSN/scheme selects the dialect explicitly.
- Out of scope for the first slice: SQLite multi-process clustering, SQLite
  listen/notify, and any claim that every PG-only operational feature is
  available in SQLite.
