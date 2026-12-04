# storage-sqlite

## ADDED Requirements

### Requirement: SQLite engine replacement is evidence-gated

A proposal to replace `modernc.org/sqlite` MUST include measured evidence from
the current adapter workload, not only a driver's own benchmark. The evidence
MUST be produced in separate processes/modules when candidate drivers register
the same `sqlite` driver name.

The measurement MUST cover, with WAL enabled and 64 concurrent writers:

- explicit `BEGIN IMMEDIATE` transactions in Keel's write shape (one insert per
  transaction), plus at least one batched explicit-transaction shape;
- autocommit inserts, reported separately because group-commit drivers optimize
  only that shape;
- throughput, p50/p95/p99 latency, `SQLITE_BUSY`/`SQLITE_LOCKED` counts, and
  process RSS at the same pool size (the adapter's per-connection 2 MiB page
  cache and bounded connection count);
- the host, Go version and driver versions, so the result is reproducible.

#### Scenario: concurrent writers are measured fairly

- **WHEN** a candidate driver is benchmarked against modernc
- **THEN** both runs use the same schema, WAL pragmas, busy timeout, pool size,
  payload and transaction shape
- **AND** the report separates explicit transactions from autocommit and states
  the measured busy/lock error rate rather than claiming none occurred

### Requirement: A replacement driver preserves the runtime authorizer

The candidate driver MUST expose a public per-connection pre-execution hook
whose policy can deny, on every physical runtime connection: main-schema DDL,
`tenant_meta` writes, `ATTACH`/`DETACH`, and setting
`PRAGMA writable_schema`. The hook MUST be selectable independently of the
privileged migration connection, as modernc's private `Driver` +
`RegisterConnectionHook` + `Authorizer` are in
`internal/store/sqliteadapter/authorizer.go`.

If the candidate exposes only an internal authorizer used for its own
classification, the change MUST record exactly which Keel denials are lost,
must run the same negative-control statements against both drivers, and MUST
NOT switch the engine until an equivalent public hook exists or an equivalent
architectural boundary is proven by conformance tests.

#### Scenario: guard-trigger removal and identity rewrite

- **WHEN** a callback on the runtime connection issues `DROP TRIGGER` and then
  `UPDATE tenant_meta`
- **THEN** the candidate driver denies both at the driver layer
- **AND** the trigger-only baseline (no authorizer) is shown to allow both, so
  the test proves the extra layer rather than the trigger

### Requirement: A replacement driver preserves SQLite parameter semantics

`database/sql` arguments MUST bind to SQLite parameters by the parameter's
number, including `$N` placeholders that appear out of numeric order, as
SQLite itself does. A driver that binds arguments by appearance order MUST be
treated as incompatible with Keel's SQL until either the driver is fixed or
every affected statement is rewritten and re-tested.

#### Scenario: out-of-order numbered parameters

- **WHEN** a statement uses `SET value = $3 ... WHERE tenant_id = $1 AND id = $2`
- **THEN** the third argument reaches `$3`, not the first argument
- **AND** a SELECT of `$2, $1` returns the arguments in reverse order

### Requirement: A replacement driver passes the existing conformance suite

The existing `internal/store/sqliteadapter` and `internal/store` SQLite tests
MUST run against the candidate behind a minimal swap (build tag, shim or scratch
adapter). If a full swap is too invasive for a spike, the change MUST list the
exact failing tests and the adapter changes each failure requires.

A spike MUST end with one recorded recommendation: keep the current engine,
adopt the candidate with named upstream work, or a hybrid. The spike MUST NOT
change the production default.

#### Scenario: conformance result is recorded

- **WHEN** the minimal swap is run
- **THEN** the report lists the command, the pass/fail count, and every failing
  test with its cause
- **AND** the recommendation states whether those causes are adapter-local,
  upstream-driver work, or a hard blocker
