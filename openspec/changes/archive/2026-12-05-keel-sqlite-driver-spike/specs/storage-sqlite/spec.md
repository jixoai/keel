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

### Requirement: Authorizer differences are recorded, not a switch gate

A candidate driver that exposes no public per-connection pre-execution hook
MUST have the difference recorded, with the A/B negative-control evidence:
what modernc's `RegisterConnectionHook` + `Authorizer` denies on the runtime
pool (`internal/store/sqliteadapter/authorizer.go`), and what the candidate
allows on a bare connection (DDL, `tenant_meta` writes, `ATTACH`/`DETACH`,
`PRAGMA writable_schema`). This is a defense-in-depth difference, not a switch
gate: the storage layer exposes semantic interfaces and does not let callers
concatenate raw SQL (Owner clarification on #22).

If such a candidate is adopted, the tenant authorizer-denial tests MAY be
changed to trigger-only semantics: tenant file isolation, guard triggers and
the semantic-layer tenant predicate/validation. The change MUST record that
this is the Owner's semantic-interface exception, not a silent deletion of a
security test, and MUST keep the A/B evidence. The authorizer MUST become a
blocker only if the supported storage/plugin interface later allows raw SQL or
a caller-held connection.

The hard switch blockers for this decision are `$N` parameter-binding
correctness and the absence of a reliable production-pool performance
advantage. The authorizer difference is not one of them.

#### Scenario: candidate without a public authorizer

- **WHEN** the candidate has no public authorizer and the adapter's
  authorizer-denial tests are changed to trigger-only semantics
- **THEN** the change records the A/B statements and the difference
- **AND** the trigger-only tests still prove tenant file isolation and guard
  trigger behavior
- **AND** the `$N` parameter and production-pool performance gates remain
  unchanged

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

The existing `internal/store/sqliteadapter`, `internal/store` and
`internal/pluginstorage` SQLite tests MUST run against the candidate behind a
minimal swap (build tag, shim or scratch adapter). An authorizer-denial test
MAY be changed to trigger-only semantics under the authorizer requirement
above; every such change MUST be listed. If a full swap is too invasive for a
spike, the change MUST list the exact failing tests and the adapter changes
each failure requires.

A spike MUST end with one recorded recommendation: keep the current engine,
adopt the candidate with named upstream work, or a hybrid. The spike MUST NOT
change the production default.

#### Scenario: conformance result is recorded

- **WHEN** the minimal swap is run
- **THEN** the report lists the command, the pass/fail count, and every failing
  test with its cause
- **AND** the recommendation states whether those causes are adapter-local,
  upstream-driver work, or a hard blocker
