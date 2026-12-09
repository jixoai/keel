# storage-sqlite

## MODIFIED Requirements

### Requirement: A replacement driver preserves SQLite parameter semantics

The adapter MUST NOT rely on a driver's private placeholder extension. SQLite
core treats `$N` as a named parameter bound in appearance order; `?N` is the
positional parameter with index N. modernc.org/sqlite's treatment of `$N` as
positional index N is a private extension and MUST NOT be the basis of new SQL.

SQL shared by more than one driver MUST use `?N` (or `?` in appearance order)
for numbered parameters. A driver replacement MUST be evaluated after the
`$N`-to-`?N` normalization (issue #119) or with an equivalent test-only
rewrite; a failure caused by out-of-order `$N` is a store portability gap, not
a candidate-driver defect.

#### Scenario: out-of-order numbered parameters

- **WHEN** a statement uses `SET value = $3 ... WHERE tenant_id = $1 AND id = $2`
- **THEN** core SQLite binds `$3` to the first argument, `$1` to the third and
  `$2` to the fourth
- **AND** the portable form `?3 ... ?1 ... ?2` binds the third, first and second
  arguments respectively in every driver

## ADDED Requirements

### Requirement: A replacement driver preserves the error taxonomy

The adapter MUST classify `SQLITE_CONSTRAINT_UNIQUE`, `PRIMARYKEY` and
`FOREIGNKEY` as conflicts, `SQLITE_BUSY`/`LOCKED` as transient, `SQLITE_IOERR`
as a sync failure and `SQLITE_CONSTRAINT_CHECK`/`NOTNULL` as invalid input.
Because candidate drivers differ in whether `Code()` returns the primary or
extended result code, the classifier MUST prefer an explicit extended-code
accessor when the driver exposes one.

#### Scenario: unique violation

- **WHEN** an INSERT violates a UNIQUE constraint
- **THEN** the adapter maps it to `storage.ErrConflict`
- **AND** a CHECK or NOT NULL violation is reported as invalid input

### Requirement: Tenant authorization is a public per-connection policy

A replacement driver MUST expose a public per-connector pre-execution
authorizer, or the change MUST record the Owner's semantic-interface exception
and keep trigger-only isolation tests. The tenant runtime pool MUST deny
main-schema and TEMP DDL, INSERT/UPDATE/DELETE on `tenant_meta` and
`schema_migrations`, value-setting durability/integrity pragmas and
`ATTACH`/`DETACH`; the migration/control/checkpoint/watch pools MUST deny
`ATTACH`/`DETACH`.

#### Scenario: tenant guard attack matrix

- **WHEN** the tenant runtime pool runs `UPDATE tenant_meta`,
  `DROP TRIGGER`, `DROP TABLE tenant_meta`, `PRAGMA writable_schema=ON`,
  `PRAGMA recursive_triggers=0`, `CREATE TEMP TABLE` or `ATTACH`
- **THEN** every statement fails without changing the file identity or the
  guard triggers

### Requirement: The cutover is a single driver in the binary

The final replacement MUST remove `modernc.org/sqlite` from the linked binary,
not coexist with it behind a flag, build tag or runtime selection. Because
`modernc.org/sqlite` and `github.com/liustack/sqlite` both register the
process-global `sqlite` driver name, any dependency that still imports modernc
makes the binary panic at init (`sql: Register called twice for driver
sqlite`). A cutover is blocked until every linked dependency, including
`github.com/jixoai/keel-board`, moves to the replacement.

#### Scenario: duplicate registration

- **WHEN** the Keel binary links both the board SQLite adapter (modernc) and
  the core SQLite adapter (liustack)
- **THEN** the process panics at init before any command runs

## ADDED Requirements

### Requirement: Cutover evidence is reproducible

The cutover spike MUST record the ported API surface, conformance results with
and without the #119 normalization, a two-process WAL/busy-timeout/checkpoint
probe, an authorizer attack matrix, and store-shaped benchmarks (event append
with 1/8 tenant files, 1k-event load, checkpoint save/load, task list, blob
chunks, WAL pressure) with p50/p95, failures and memory.

#### Scenario: go/no-go

- **WHEN** the spike ends
- **THEN** the report states go or no-go, names every blocker with its
  evidence, and lists the exact files and tests the final PR must touch
