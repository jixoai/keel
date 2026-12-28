# storage-sqlite

## ADDED Requirements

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
