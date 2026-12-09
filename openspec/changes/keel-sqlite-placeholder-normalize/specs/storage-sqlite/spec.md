# storage-sqlite delta (keel-sqlite-placeholder-normalize)

## MODIFIED Requirements

### Requirement: A replacement driver preserves SQLite parameter semantics

SQLite-executed SQL MUST spell numbered parameters in the engine's portable
`?N` form, and `database/sql` arguments MUST bind to the parameter with that
number, not to the next parameter in appearance order. `$N` MUST be confined to
PostgreSQL-only statements, or to dual-dialect text that is normalized to `?N`
at the SQLite boundary before execution. A candidate driver MUST bind `?N` by
number; a driver that numbers placeholders by appearance order MUST be treated
as incompatible with Keel's SQL until it is fixed upstream or every affected
statement is rewritten and re-tested.

#### Scenario: out-of-order numbered parameters

- **WHEN** a statement uses `SET value = ?3 ... WHERE tenant_id = ?1 AND id = ?2`
- **THEN** the third argument reaches `?3`, not the first argument
- **AND** a SELECT of `?2, ?1` returns the arguments in reverse order

#### Scenario: conversion keeps the argument order

- **WHEN** a statement is converted from `$N` to `?N`
- **THEN** every index is unchanged and the arguments are passed in the same order
- **AND** a repeated index still binds one argument used twice

## ADDED Requirements

### Requirement: SQLite SQL spells numbered placeholders ?N

Every statement the SQLite adapter executes MUST use `?N` for numbered
parameters: the store's SQLite files, the adapter's own schema statements,
placement, kernel, harness API, plugin storage, the SQLite branch of shared
wiring, and the SQLite-only test fixtures. The index MUST be preserved exactly
and a repeated index MUST remain repeated without consuming an extra argument.
`?N` and `$N` MUST NOT be mixed in one statement. A PostgreSQL-only statement
MUST keep `$N`; it MUST NOT be given `?N` that only SQLite could bind.

A dual-dialect statement (one text used by both dialects) MAY keep `$N` only
when the SQLite handle rewrites it through `storage.SQLitePlaceholders` or
`storage.RebindSQLite` before execution. The rewrite MUST change only the
marker spelling, MUST accept multi-digit indices, and MUST leave `$0`, `$name`,
an existing `?N`, and a `$` that is not followed by a digit (for example the
JSON path `'$.text'`) untouched. Values MUST travel as bind parameters, never as
SQL text.

#### Scenario: out-of-order conversion

- **WHEN** a statement reads
  `UPDATE t SET a = $3, b = $4 WHERE tenant = $1 AND id = $2`
- **THEN** the SQLite-executed text reads
  `UPDATE t SET a = ?3, b = ?4 WHERE tenant = ?1 AND id = ?2`
- **AND** the arguments are passed in the same order

#### Scenario: JSON path is not a placeholder

- **WHEN** a statement contains `json_extract(payload, '$.text') = $1`
- **THEN** only `$1` becomes `?1` and the JSON path is unchanged

#### Scenario: parity with the old spelling

- **WHEN** a converted statement is exercised with the same arguments in both
  spellings through `database/sql`
- **THEN** rows, affected writes and bind errors are identical
- **AND** the `?N` result equals SQLite's documented index binding, including
  out-of-order, non-contiguous, repeated and multi-digit indices

### Requirement: The SQLite placeholder rule is statically enforced

The repository MUST ship a static gate that fails on a new `$N` bind marker in
SQLite-executed SQL: SQLite-only files (by name and by the adapter directory)
and `$N` string fragments passed to the SQLite backend from shared store code.
The gate MUST also fail when a dual-dialect file still contains `$N` after its
package lost the `storage.SQLitePlaceholders`/`storage.RebindSQLite` boundary.
An exemption MUST be per literal and explicit (`sqlplaceholder:allow <reason>`),
MUST NOT exempt a whole file, and MUST be covered by the gate's own negative
control, which asserts that a planted `$N` fixture fails and that `?N` and a
marked control pass. The gate MUST run inside the existing CI test job without a
new workflow step.

#### Scenario: planted placeholder fails

- **WHEN** a developer adds `SELECT $1` to an SQLite-only file
- **THEN** the gate fails and names the file, line and marker
- **AND** the same gate passes when the statement is written `SELECT ?1`

#### Scenario: dual-dialect boundary removed

- **WHEN** a dual-dialect package keeps its `$N` statements but the
  `storage.RebindSQLite` call is deleted
- **THEN** the gate fails before the statement can silently bind by appearance
