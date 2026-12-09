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
marker spelling, MUST accept multi-digit indices, and MUST follow SQLite's
tokenizer rather than matching `$` blindly: it MUST leave `$0`, `$name`, an
existing `?N`, a `$` that is not followed by a digit (for example the JSON path
`'$.text'`), and any `$N` inside a quoted string, quoted identifier
(`"..."`, `` `...` ``, `[...]`) or comment (`--`, `/* */`) untouched. A `$`
glued to an identifier character on either side (`foo$1`, `$1bar`) is part of a
name, not a marker. Values MUST travel as bind parameters, never as SQL text.

#### Scenario: out-of-order conversion

- **WHEN** a statement reads
  `UPDATE t SET a = $3, b = $4 WHERE tenant = $1 AND id = $2`
- **THEN** the SQLite-executed text reads
  `UPDATE t SET a = ?3, b = ?4 WHERE tenant = ?1 AND id = ?2`
- **AND** the arguments are passed in the same order

#### Scenario: JSON path is not a placeholder

- **WHEN** a statement contains `json_extract(payload, '$.text') = $1`
- **THEN** only `$1` becomes `?1` and the JSON path is unchanged

#### Scenario: quoted value is not a placeholder

- **WHEN** a statement reads `SELECT '$1' AS literal, $1` or
  `INSERT INTO t VALUES ($2, '$1') /* $2 */ -- $1`
- **THEN** the quoted and commented `$1`/`$2` stay byte-identical
- **AND** only the real bind markers become `?N`, and the statement still binds
  the arguments in the authored order

#### Scenario: parity with the old spelling

- **WHEN** a converted statement is exercised with the same arguments in both
  spellings through `database/sql`
- **THEN** rows, affected writes and bind errors are identical
- **AND** the `?N` result equals SQLite's documented index binding, including
  out-of-order, non-contiguous, repeated and multi-digit indices

### Requirement: The SQLite placeholder rule is statically enforced

The repository MUST ship a static gate that discovers SQLite-executed SQL
rather than listing directories by hand. A Go file is in scope when any of:

1. its name contains `sqlite` (anywhere under `internal/`);
2. it lives in `internal/store/sqliteadapter` (support files run SQL without a
   sqlite prefix);
3. it imports `modernc.org/sqlite` or opens its own SQLite handle
   (`sql.Open("sqlite", ...)`, `sql.OpenDB`, `sqlite.Driver`).

The gate MUST fail on a `$N` bind marker, a format-built `$%d` marker or a
trailing-`$`-before-index concatenation in any of those files. It MUST also
fail when a `$N` string fragment is passed to the SQLite backend from shared
store code, and when a dual-dialect file still contains `$N` after its package
lost the `storage.SQLitePlaceholders`/`storage.RebindSQLite` boundary.

A file MAY be exempted only when it mixes PostgreSQL and SQLite in one file and
its `$N` statements run only on the PostgreSQL path; the exemption MUST be an
explicitly listed entry, MUST fail if the file stops branching on SQLite or
disappears, and MUST NOT exempt a `$N` written in the SQLite branch itself. A
literal-level exemption (`sqlplaceholder:allow <reason>`) is also allowed and
applies only to the commented literal.

The gate MUST carry a discovery-completeness test (a file matching any rule that
is neither scanned nor a listed mixed-dialect branch fails), a per-root
planted-marker test, and a negative control asserting that a planted `$N`
fixture fails while `?N` and a marked control pass. The gate MUST run inside the
existing CI test job without a new workflow step.

#### Scenario: planted placeholder fails

- **WHEN** a developer adds `SELECT $1` to an SQLite-executed file, including one
  that is not named `sqlite*` but opens its own SQLite handle (for example
  `internal/storagemount/reset_test.go`)
- **THEN** the gate fails and names the file, line and marker
- **AND** the same gate passes when the statement is written `SELECT ?1`

#### Scenario: dual-dialect boundary removed

- **WHEN** a dual-dialect package keeps its `$N` statements but the
  `storage.RebindSQLite` call is deleted
- **THEN** the gate fails before the statement can silently bind by appearance

#### Scenario: a new execution path cannot slip past

- **WHEN** a new file under `internal/` starts opening a SQLite handle or is named
  for SQLite but is not in the scanned set
- **THEN** the discovery-completeness test fails instead of passing vacuously
