# storage-sqlite

## ADDED Requirements

### Requirement: SQLite WAL growth is governed by the write side

The SQLite adapter MUST bound WAL growth for every file it owns **while readers
allow checkpointing**. After a write slot is released it MUST check the WAL
size against a configured limit (`wal_limit`, default 64 MiB), and when the
limit is exceeded it MUST establish the active size with
`PRAGMA wal_checkpoint(PASSIVE)` (`log_frames * page_size`) before attempting
`PRAGMA wal_checkpoint(RESTART)` with a wait of at most 100ms for readers. It
MAY use the `<path>-wal` file size as the cheap pre-check, because that size is
an upper bound on the active log; a missing or unreadable `-wal` file MUST fall
back to the PASSIVE path rather than be treated as under the limit. The check
MUST run outside the write slot and MUST NOT block or reorder commits. A failed
or busy checkpoint MUST back off until the WAL has grown by another quarter of
the limit; it MUST NOT retry in a tight loop. Checks that end with the WAL
still above the limit MUST be throttled per file (at most one per 250ms) so a
held reader cannot turn every write release into a query and a reader wait,
while a first crossing of the limit is not delayed. A failed measurement has no
byte count to compare, so it MUST use a short bounded time backoff and MUST NOT
issue another PASSIVE measurement on every write release.

A reader holding an old WAL snapshot prevents RESTART from resetting the log, so
the WAL MAY exceed the limit for as long as that reader lives. The adapter MUST
NOT claim an absolute bound independent of readers; it MUST back off, report
the checkpoint result through metrics, and route sync-class checkpoint I/O
failures into the file's durability latch.

A limit of `0` MUST disable the size-triggered checkpoint without disabling the
shutdown checkpoint. Close MUST use `PRAGMA wal_checkpoint(TRUNCATE)` so a
stopped process leaves no committed frames in the WAL; a failed or busy close
checkpoint MUST be reported through `Store.CloseError()` (and logged by
`keel serve`) rather than discarded.

#### Scenario: sustained writes with a slow reader

- **WHEN** a reader holds a WAL snapshot while writers commit continuously and
  the WAL exceeds the configured limit
- **THEN** the governor attempts RESTART, waits at most 100ms for the reader,
  and backs off by a quarter of the limit instead of blocking writers
- **AND** while the reader holds its snapshot the WAL may exceed the limit; the
  governor does not spin and reports busy/timeout
- **AND** after the reader releases, the next successful RESTART leaves the
  active WAL under 1.25× the limit
- **AND** every reported commit remains durable and in commit order

#### Scenario: shutdown

- **WHEN** the store closes a clean SQLite file
- **THEN** it runs a TRUNCATE checkpoint
- **AND** the `-wal` file is empty or absent
- **AND** a checkpoint failure is visible through `Store.CloseError()`

### Requirement: A detected sync failure fails the file closed

The adapter MUST detect SQLite I/O failures (`SQLITE_IOERR`, including extended
codes) that indicate a WAL or main-database write/sync failure. When
`fail_closed_on_sync_error` is enabled (the default), the affected file MUST
latch: every subsequent Query/QueryRow/Exec/Begin/Ping on that handle MUST return
a typed transient error that satisfies both `errors.Is(err, ErrSyncFailed)` and
`errors.Is(err, storage.ErrTransient)`. There MUST be no path that logs the
failure and continues writing.

A latched tenant file MUST be closed and discarded when its last reference is
released, and the next access MUST reopen and re-migrate it. A latched control
file MUST remain fail-closed until the process restarts. A commit that was
reported as successful before the failure MUST NOT be rolled back or lost; the
latch only prevents further writes on the failed handle.

`fail_closed_on_sync_error = false` MAY disable the latch. Even then the error
MUST be returned unchanged and counted; the setting MUST NOT silently ignore
the failure.

#### Scenario: tenant file recovers after reopen

- **WHEN** a tenant file latches after an injected sync failure
- **THEN** every call on the old handle returns the typed transient error
- **AND** releasing the last reference closes it
- **AND** the next access opens a fresh handle and succeeds
- **AND** rows committed before the failure are still present

#### Scenario: control file stays closed

- **WHEN** the control file latches
- **THEN** every call returns the typed transient error until the process
  restarts
- **AND** `sqlite_sync_failures_total` is incremented

### Requirement: Every PostgreSQL-only surface has an explicit SQLite decision

`docs/SQLITE.md` and the store MUST classify every PostgreSQL-only surface as
exactly one of:

- `implemented`: a real SQLite implementation exists;
- `accepted-501`: the surface is intentionally refused with a typed
  `ErrUnsupported` (HTTP 501), with a reason and a review date;
- `accepted-capability`: there is no request route to refuse; the backend
  reports a false capability bit and logs the reason at startup. It MUST NOT be
  described as a 501 route or as implemented;
- `not-applicable`: the concept does not exist in the SQLite profile (for
  example RLS bypass or cross-process leases), with a reason.

The decision table MUST be mirrored in code and a conformance test MUST assert
the observable result for every row: an accepted-501 row returns the typed
refusal (or a 501 route with a typed refusal), an accepted-capability row
reports the named capability false and logs the reason, an implemented row
runs, and a not-applicable row reports the capability false or refuses
explicitly. A surface MUST NOT be described as supported while silently
degrading.

#### Scenario: accepted-501 stays refused

- **WHEN** a caller uses transcript search/export, the command invocation state
  machine, command execution, subagent-link/external-session projections,
  supervisor event-JSON counters, checkpoint pruning or `AddRefTx` on SQLite
- **THEN** the call returns `ErrUnsupported` before mutating data or the route
  answers 501 with the command `not_wired` code
- **AND** the capability table and docs name the same status

#### Scenario: accepted-capability is visible

- **WHEN** the trigger catch-up cursor is unavailable on SQLite
- **THEN** `/v1/capabilities` contains `triggers.catchup=false` (the key exists,
  not a zero-value lookup) and startup logs the reason
- **AND** trigger firing remains available; no route pretends to return 501
  catch-up results

#### Scenario: not-applicable is explicit

- **WHEN** an assembly requires RLS-equivalent isolation, LISTEN/NOTIFY or
  cross-process leases on SQLite
- **THEN** startup or the operation fails closed with `ErrUnsupported`
- **AND** the capability bits remain false

### Requirement: Replacing the SQLite engine requires an explicit gate

A proposal to replace `modernc.org/sqlite` MUST be evaluated against all of:

- exported authorizer support sufficient for the archived `sqlite-tenant-guard`
  MUSTs;
- DSN parameter compatibility with the existing connection policy;
- error-code semantics sufficient to classify unique/foreign-key conflicts and
  busy/locked transients;
- driver-name coexistence with the board adapter and any other SQLite consumer
  in the process;
- per-connection memory and file-descriptor cost, including the Windows commit
  path;
- Go version coupling and the pinned toolchain.

The evaluation MUST be recorded with a date and evidence, and the replacement
MUST NOT land until the existing conformance suite is green on the new engine.
An evaluation that cannot demonstrate a gate MUST be treated as a blocker, not
as a note.

#### Scenario: incomplete evaluation

- **WHEN** a replacement proposal omits the authorizer or driver-name gate
- **THEN** it is rejected before any code is merged
- **AND** the current engine remains the supported one

### Requirement: SQLite engine metrics have fixed cardinality

The runtime MUST export `sqlite_wal_bytes{db_kind}`,
`sqlite_checkpoint_total{db_kind,result}` and `sqlite_sync_failures_total`.
`db_kind` MUST be one of `control`, `tenant`, `board` or `plugin`; tenant ids,
file paths and session ids MUST NOT appear as labels. An unknown `db_kind` MUST
be dropped rather than creating a new series. The metrics MUST use the existing
metrics registry and MUST NOT add a new telemetry framework.

#### Scenario: series count is stable

- **WHEN** the number of tenants or sessions grows
- **THEN** the SQLite metric series count does not grow
- **AND** no label value contains a tenant id or path
