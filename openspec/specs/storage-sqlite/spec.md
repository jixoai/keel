# storage-sqlite Specification

## Purpose
Define the pure-Go SQLite adapter: explicit selection, control/tenant file
layout, WAL and write coordination, tenant isolation without row-level
security, adapter-owned migrations, leases and durability semantics shared with
the PostgreSQL adapter.

## Requirements

### Requirement: SQLite is a pure-Go adapter

The SQLite adapter MUST use a pure-Go driver with no cgo and no external
PostgreSQL runtime. It MUST be selected explicitly and MUST implement the same
storage contract and normalized error taxonomy as PostgreSQL.

#### Scenario: no embedded PostgreSQL
- **WHEN** a lightweight deployment selects SQLite
- **THEN** the process does not start, extract or require PostgreSQL
- **AND** the SQLite file is the only durable database dependency

### Requirement: SQLite file lifecycle is safe

The adapter MUST create/open a file-backed database, enable foreign keys, WAL
and a bounded busy timeout, and MUST apply its schema idempotently. It MUST
refuse to treat an existing file with an incompatible schema as a fresh
database. Backup/checkpoint guidance MUST be documented.

#### Scenario: first start and restart
- **WHEN** a SQLite deployment starts on an empty path, writes a session and
  restarts
- **THEN** the session and its events survive the restart
- **AND** the second start does not duplicate or drop schema objects

### Requirement: SQLite keeps tenant isolation without RLS

SQLite has no row-level security. Every supported repository/query path MUST
carry an explicit tenant predicate derived from the authenticated scope. A
missing or mismatched tenant MUST fail closed. Cross-tenant reads and writes
MUST be covered by the conformance suite; an operation that cannot enforce the
predicate MUST be refused rather than executed unpredicated.

#### Scenario: cross-tenant read
- **WHEN** tenant B queries a row written by tenant A through a supported API
- **THEN** the result is not found and the row is not returned

#### Scenario: cross-tenant write
- **WHEN** tenant B attempts to update tenant A's row
- **THEN** the write affects zero rows or fails
- **AND** tenant A's row is unchanged

### Requirement: SQLite transaction semantics are explicit

The adapter MUST serialize write transactions (`BEGIN IMMEDIATE` or an
equivalent) and MUST NOT claim row-level locking or cross-process leases it
does not implement. Read transactions MAY run concurrently under WAL. A busy
timeout MUST surface as a typed transient error, never a silent retry loop with
unbounded waiting. Because SQLite is embedded, every row-writing Store path
MUST queue in-process on a FIFO keyed to the database file it writes, before
its first statement, so concurrent callers wait in Go with context cancellation
instead of inside SQLite's bounded busy handler. Tenant writes MUST queue per
tenant file; control-database row writes (tenant creation, migration, the
first-open catalog update and `Store.ControlDB()` `Exec`/`Begin`) MUST queue on
a separate control-file queue. `ControlDB().Query`, `ControlDB().QueryRow` and
`ControlDB().Acquire` are not coordinated and MUST NOT be used for writes. An
operation MUST NOT hold a tenant slot and the control slot at the same time
except during the first open of that tenant file. A first-open tenant write
holds its tenant slot and then queues for the control slot, so it can wait
behind control work; control work never waits on a tenant queue, and an
already-open tenant write never waits on control. A queued caller canceled by
its context MUST return that context error without writing, and different
database files MUST NOT share a queue. Reads MUST NOT take a write slot. The
only row-writing statements outside the coordinator are writes that happen
before a file is published: the adapter's schema migration at file open and the
first-open tenant identity pin, serialized by the per-tenant open gate. A WAL
checkpoint performed when an idle tenant handle is evicted or the backend
closes is also outside the queue, but it is exclusive by pool refcount/close.
These exceptions are explicit and documented, not a partial-coverage claim.

#### Scenario: concurrent writers
- **WHEN** two writes contend for the SQLite writer
- **THEN** one completes and the other waits on the Go queue and then succeeds
- **AND** no write is lost or partially committed

#### Scenario: queued tenant writers
- **WHEN** many callers write the same tenant concurrently through any Store
  write API with a busy timeout too short for SQLite's own wait
- **THEN** they are granted the tenant's write slot in arrival order and all
  complete without a transient error
- **AND** a caller canceled while queued returns its context error, performs no
  write, and leaves no slot or queue entry behind
- **AND** a writer on another tenant file is not blocked by that queue

#### Scenario: queued control writers
- **WHEN** tenant creation, migration, the first-open catalog update and a
  `ControlDB()` `Exec`/`Begin` write happen concurrently
- **THEN** they queue on the control file's single FIFO and all complete without
  a transient error
- **AND** a control writer never queues behind a tenant writer
- **AND** an already-open tenant writer never queues behind control work, while
  the first open of a new tenant does queue behind a held control transaction

### Requirement: SQLite capabilities are truthful

The SQLite adapter MUST report `Durable=true` and `Migrations=true`.
`CrossProcessLeases` MUST be false unless a real cross-process lease mechanism
is implemented and tested. RLS-equivalent database enforcement and
listen/notify MUST be reported false. Assemblies requiring a false capability
MUST fail with `ErrUnsupported` at startup.

#### Scenario: cross-process lease refusal
- **WHEN** a multi-process assembly requires cross-process leases and SQLite
  declares the capability false
- **THEN** startup fails with a typed unsupported-capability error
- **AND** the operator is told to use PostgreSQL or a single-process profile

### Requirement: SQLite run queue and lease transitions are tenant-local and fail closed

SQLite MUST persist the run row in the tenant file and MUST implement the
PostgreSQL run state machine (`queued|pending|running|done|failed`) with the
same attempt, cursor/read-through, retryable-failure, lease-expiry and
stale-attempt semantics. A claim MUST re-check the authoritative status/lease
predicate and increment attempts inside a single `BEGIN IMMEDIATE` transaction
on that tenant file; it MUST NOT emulate `FOR UPDATE SKIP LOCKED` with a read
outside a serialized write. Tenant-scoped methods MUST carry `tenant_id`.
Global queue reads (`ClaimRun`, `CountPendingRuns`, `ListSupervisorRuns`) MUST
be explicit operator scans over the tenant catalog, and no transaction may span
tenant files. Any run/lease/placement path that cannot preserve PostgreSQL
semantics MUST return `ErrUnsupported` rather than a weaker implementation.

#### Scenario: two workers claim one run
- **WHEN** two workers claim from the same tenant while one run is pending
- **THEN** exactly one claim succeeds and the other returns "no claimable run"
- **AND** the run's attempts count increases exactly once

#### Scenario: lease expiry takeover
- **WHEN** a worker's lease expires without a finish
- **THEN** a later claim takes the same run over, increments attempts and
  reports it as reclaimed
- **AND** the old attempt can no longer finish the row (stale attempt)

#### Scenario: restart durability
- **WHEN** the process restarts with a pending run and a leased running run
- **THEN** the pending run is claimable and the running run's lease and
  attempts survive
- **AND** an expired lease is taken over after the restart

### Requirement: SQLite has a real lightweight smoke gate

A SQLite-supported release MUST include an end-to-end smoke test that starts
the product on a temporary SQLite file, creates a session, appends events,
writes/reads a board task, restarts, and verifies durability and tenant
isolation. The smoke test MUST also record process memory so the lightweight
claim is measurable. A compile-only test is not sufficient.

For the Phase 1 Keel mount in this change the accepted gate is narrower and
board-only: start the board mount on a temporary SQLite file, write/read a
board task, restart on the same file, and verify durability, cross-tenant
isolation and the 0600 file. Keel's identity store MAY remain PostgreSQL. The
full session/event/RSS `keel serve` smoke remains Phase 2 and MUST NOT be
claimed by this change.

#### Scenario: lightweight serve
- **WHEN** the SQLite smoke starts the product with a temporary database
- **THEN** readiness succeeds without PostgreSQL
- **AND** the session/event/board/restart assertions pass
- **AND** the measured resident memory is recorded in evidence

#### Scenario: Phase 1 board-only smoke
- **WHEN** the Keel board mount is configured with SQLite and the single profile
- **THEN** it serves and reads a board task through the mounted API
- **AND** a restart on the same file preserves the task
- **AND** another tenant cannot read it, the file is 0600, and the cluster
  profile creates no file
