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

### Requirement: SQLite persists the session fork fact on the tenant row

SQLite MUST persist a child session's fork origin in the tenant `sessions` row:
`fork_parent_session_id` (TEXT UUID), `fork_origin_seq` (INTEGER), `fork_tree_hash`,
`fork_config_hash`, `fork_tool_manifest_hash` (TEXT) and `fork_anchor_seq` (INTEGER),
backed by an index on `(tenant_id, fork_parent_session_id)` for non-NULL parents.
The columns MUST be added by an append-only tenant migration (schema v19 in this
change) so an existing v18 file keeps every row and value. `SessionFork` MUST
preserve the PostgreSQL three-way answer: `found=true` with the fact for a fork,
`found=false` with a nil error for a session that is not a fork, and
`ErrNoSession` when the tenant/session row does not exist. `RecordSessionFork`
MUST be idempotent for the same parent and MUST refuse to re-point a child that
already names another parent; a missing session MUST answer `ErrNoSession`.
`ClearSessionFork`, `EnsureSessionActive` and `DeleteSessionIfEmpty` MUST operate
on the tenant file with the same missing-session/no-op and guarded-write rules as
their PostgreSQL counterparts.

#### Scenario: fork, plain and missing sessions

- **WHEN** `SessionFork` reads a recorded fork, a plain session and a missing session
- **THEN** it returns `(fact, true, nil)`, `(Fact{}, false, nil)` and
  `ErrNoSession` respectively
- **AND** the same results hold after reopening the store

#### Scenario: retried and re-pointed fork writes

- **WHEN** `RecordSessionFork` is called twice with the same parent
- **THEN** both calls succeed and the fact is unchanged
- **WHEN** it is called for a child already forked from another parent
- **THEN** it returns an error and the stored fact is not re-pointed

### Requirement: SQLite persists the per-session checkpoint policy override

SQLite MUST store a session's checkpoint policy override in
`session_checkpoint_policies(tenant_id, session_id, policy, revision, updated_at)`
with `(tenant_id, session_id)` as the key. `GetSessionCheckpointPolicy` MUST read
the override first and, on a miss, probe the `sessions` row so that
`found=false, err=nil` means "session exists, no override" and `ErrNoSession`
means "tenant/session does not exist". `SetSessionCheckpointPolicy` MUST refuse
to create an override for a missing session and MUST increment `revision` on
every accepted write. `DeleteSessionCheckpointPolicy` MUST delete the row (not
write an empty document); a missing session MUST answer `ErrNoSession` and a
session without an override MUST be a no-op. The stored document MUST be valid
JSON; SQLite MUST compact insignificant whitespace before storing so a read-back
has the same stable shape as PostgreSQL's jsonb form.

#### Scenario: override, no override and missing session

- **WHEN** a session has no override
- **THEN** `GetSessionCheckpointPolicy` returns `found=false, err=nil`
- **WHEN** a session has an override
- **THEN** the write bumps `revision` and the read returns the effective document
- **WHEN** the session does not exist
- **THEN** get, set and delete answer `ErrNoSession` and never create an orphan row

#### Scenario: JSON shape is stable

- **WHEN** a caller writes a JSON document containing insignificant whitespace
- **THEN** the stored and read-back document is the compact form

### Requirement: DeleteSessionIfEmpty counts every durable session reference

`DeleteSessionIfEmpty` MUST delete a session only when no durable row refers to
it. The durable-reference set MUST include events, runs, task cards, placement,
submissions and checkpoint policy overrides. A session that has only a
submission or only a checkpoint policy override MUST NOT be deleted, because
doing so would leave orphan rows and lose the request/policy audit facts. The
same boundary MUST apply to the PostgreSQL and SQLite implementations.

#### Scenario: policy-only and submission-only sessions

- **WHEN** a session has only a checkpoint policy override or only a submission
- **THEN** `DeleteSessionIfEmpty` returns `deleted=false` with no error
- **AND** the policy/submission row remains readable

#### Scenario: truly empty session

- **WHEN** a session has no event, run, task card, placement, submission or policy
- **THEN** `DeleteSessionIfEmpty` deletes it and returns `deleted=true`

### Requirement: The production driver is pinned to v0.8.0

`go.mod` MUST require `github.com/liustack/sqlite v0.8.0`. MVS MUST select
v0.8.0 even though `github.com/jixoai/keel-board v0.2.1` requires v0.6.1.
`go mod tidy` MUST leave `go.sum` with only the v0.8.0 module and go.mod
hashes, with no unrelated dependency churn.

#### Scenario: module graph resolves the pinned driver

- **WHEN** `go mod tidy` has run and `go list -m all` is evaluated
- **THEN** `github.com/liustack/sqlite` resolves to `v0.8.0`
- **AND** `github.com/jixoai/keel-board v0.2.1` still resolves
- **AND** `go.sum` gains exactly the v0.8.0 module hash and go.mod hash

### Requirement: The driver upgrade does not change the database format

The v0.8.0 driver MUST keep the embedded SQLite 3.54.1 engine and the existing
on-disk format. The tenant schema MUST stay at v24 and the control schema at
v4. The upgrade MUST NOT add a migration, a schema bump or a DB-format shim.

#### Scenario: a v24 database round-trips across the driver boundary

- **WHEN** a v24 database is created and written by v0.6.1, closed, and reopened
  by v0.8.0
- **THEN** `CheckReady` succeeds and the old row is readable
- **AND** a new row is writable and `PRAGMA integrity_check` returns `ok`

### Requirement: WAL governor invariants hold on the new driver

On v0.8.0 the WAL governor MUST keep its observable invariants: after a
successful RESTART the active WAL is at most 1.25x the configured limit, the
active WAL never exceeds the `-wal` file size, PASSIVE does not shrink `-wal`,
and close TRUNCATE leaves `-wal` at zero bytes.

#### Scenario: governed growth and shutdown

- **WHEN** the WAL governor tests run on v0.8.0
- **THEN** `TestWALGovernorBoundsGrowthAfterReaderReleases` observes active WAL
  at most 1.25x the limit after the reader releases
- **AND** `TestWALStatProbeIsConservative` observes active WAL no larger than
  the `-wal` file and no shrink across PASSIVE
- **AND** `TestCloseTruncatesWAL` leaves `-wal` empty or absent

### Requirement: WAL regression coverage waits on state within a bounded deadline

WAL governor and stat-probe regression tests MUST sample the active WAL with
`PRAGMA wal_checkpoint(PASSIVE)` and MUST retry a failed sample with backoff
until a bounded readiness deadline. A sample MUST be accepted only if it completed
within the readiness deadline; one that starts inside but returns after it MUST
be recorded as an overrun sample and MUST NOT satisfy the assertion. The
readiness deadline MUST be 5s on non-Windows hosts and MUST be multiplied by a
documented factor on Windows.

#### Scenario: transient PASSIVE stall

- **WHEN** the first PASSIVE attempt exceeds its bounded attempt timeout, as
  seen under Windows CI I/O stalls
- **THEN** the test retries with backoff until a sample succeeds or the
  readiness deadline expires
- **AND** it asserts the unchanged byte bounds against the successful sample
- **AND** the timeout still means a stalled query, not a shorter test timeout

#### Scenario: sample finishes after the deadline

- **WHEN** a PASSIVE sample starts before the readiness deadline but returns
  after it with a successful byte count
- **THEN** the test records it as an overrun sample and does not accept it
- **AND** it fails with the overrun sample in the trace rather than passing
  silently

### Requirement: The OS allowance never changes the asserted byte bounds

The OS multiplier MUST apply only to readiness/waiting time. It MUST NOT change
the asserted byte bounds: after a successful RESTART the active WAL MUST still
be at most 1.25× the configured limit, and the PASSIVE measurement MUST still be
at most the `-wal` file size (and PASSIVE MUST NOT shrink that file). These
tests MUST NOT be disabled via `testing.Short()`, listed as allowed failures, or
deleted to make CI green.

#### Scenario: Windows readiness allowance

- **WHEN** the test runs on Windows
- **THEN** the readiness window is the documented 3× base window
- **AND** the governor 1.25× limit and stat upper-bound assertions are
  identical to the ones used on Linux

#### Scenario: stat probe stays conservative

- **WHEN** the active WAL is measured after writes
- **THEN** the active size is at most the `-wal` file size observed before
  PASSIVE
- **AND** the file size after PASSIVE is not smaller than before

### Requirement: Deadline failures report every observed sample

When the deadline is exceeded, the failure MUST report every observed sample
(duration and byte count or error) and the total elapsed time.

#### Scenario: genuine deadline overrun

- **WHEN** every PASSIVE attempt fails until the readiness deadline
- **THEN** the test fails with the per-attempt durations/errors and the elapsed
  time
- **AND** it does not silently pass or skip

### Requirement: SQLite is the only kernel backend

The contract kernel (`kernel.LogStore`) MUST have exactly one production
implementation: the SQLite store over `github.com/liustack/sqlite` control and
tenant files. No production boot path (`cmd/keel serve`, `keel start`, `keel
daemon`, `keel admin`, `cmd/runtime`) MAY construct a PostgreSQL kernel or
placement store. The legacy PostgreSQL kernel seam MUST be named/documented as
test-only and MUST NOT be referenced by production Go sources.

#### Scenario: serve boots SQLite kernel only
- **WHEN** `keel serve` opens its core store
- **THEN** it constructs `kernel.NewSQLite` over that store
- **AND** no PostgreSQL kernel constructor is reachable from its production code

#### Scenario: runtime boots SQLite kernel
- **WHEN** `cmd/runtime` starts with `KEEL_DSN=sqlite:<path>` (or default path)
- **THEN** it opens a SQLite store, a SQLite kernel, SQLite placement and the
  SQLite handoff registry
- **AND** it refuses a PostgreSQL DSN with a typed configuration error before
  opening any connection

### Requirement: Session-event wakeup uses liustack cdc/queue

Session SSE wakeups MUST use `github.com/liustack/sqlite/cdc` and
`github.com/liustack/sqlite/queue` Follow on each tenant file's `events` table.
Every runtime process MUST receive every committed session event through its
own `queue.Follow` reader. The isolated in-process session event bus MUST NOT
be the subscription mechanism. Rollbacks MUST NOT wake subscribers, and lost
change streams MUST produce a coarse wake so handlers re-read the event ledger.

#### Scenario: cross-process session event wakeup
- **WHEN** a second process commits an event to a tenant file watched by the
  first process
- **THEN** the first process's `SubscribeSessionEvents` channel wakes without the
  first process making that commit
- **AND** the durable event is readable through the first store

#### Scenario: same-process commit latency
- **WHEN** an event commits through the kernel/store in the same process
- **THEN** a subscriber is woken promptly through the cdc trigger + Follow path

#### Scenario: rollback does not wake
- **WHEN** an event insert is rolled back
- **THEN** no cdc change is committed and no subscriber wakes

#### Scenario: restart recovery
- **WHEN** a process restarts its watcher over a tenant file that already has
  cdc triggers/queue rows
- **THEN** the watcher resumes delivering subsequent changes without
  duplicating/dropping the subscription contract

### Requirement: SQLite kernel implements external-session seam

`SQLiteStore` MUST implement `kernel.ExternalStore` (upsert, set status, mark
backend unavailable, get, list) over the tenant file so the kernel is complete
without PostgreSQL. Native history conflicts MUST map to
`kernel.ErrExternalConflict`.

#### Scenario: external session on SQLite
- **WHEN** a session is opened as external on SQLite
- **THEN** it is persisted in the tenant file and is never claimable by native
  claims

### Requirement: SQLite usage ledger exists for runtime

The tenant file MUST carry a `usage_ledger` table (tenant schema v34) and the
store MUST implement `AppendUsage` and `SumUsage` on SQLite with the same
key/status/upgrade semantics as PostgreSQL.

#### Scenario: runtime records token usage
- **WHEN** the runtime records provider usage through `usage.Recorder`
- **THEN** SQLite stores it in the tenant file and aggregates it by
  session/provider/model
