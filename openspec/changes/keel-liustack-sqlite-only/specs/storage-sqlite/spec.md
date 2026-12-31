# storage-sqlite delta (keel-liustack-sqlite-only)

## ADDED Requirements

### Requirement: PostgreSQL is not a compiled engine

The module graph and every production Go file MUST be free of PostgreSQL: no `github.com/jackc/pgx*` or `github.com/jackc/puddle*` module, no production import, no PostgreSQL engine descriptor, no PG kernel/placement/board/plugin/handoff/tasklog/oauth/approval/notify store, and no PG mount key. The owner decision (issue #749) supersedes the earlier optional external PostgreSQL mount: alpha zero compatibility, no PG compatibility layer and no migration shim.

#### Scenario: module graph and imports are pgx-free
- **WHEN** `go list -m all` and `git grep -l pgx -- cmd internal | grep -v _test` run
- **THEN** neither prints a pgx module or production file
- **AND** `go build ./...` and `CGO_ENABLED=0 go build ./cmd/keel` succeed

#### Scenario: removed PG definitions stay deleted
- **WHEN** the architecture gate scans the tree
- **THEN** `internal/kernel/pg*.go`, `internal/placement/pg.go`, `internal/store/pgadapter`, `internal/pluginstorage/postgres.go`, `internal/storagemount/postgres_core.go` and the PostgreSQL `schema.sql` files do not exist
- **AND** no production source references `kernel.NewPG`, `PGOption`, `KindPostgres`, `BackendPostgres`, `DialectPostgres` or `ErrPostgresCoreMount`

#### Scenario: engine and config refuse postgres
- **WHEN** `engine = "postgres"` or a removed PG mount key (`dsn_env`/`schema`/`profile`/`max_conns`/`disable_rls`) appears in config
- **THEN** config load fails with a typed error naming the key/engine and SQLite as the only engine
- **AND** `store.Open` refuses a `postgres://` DSN with `store.ErrBackendUnsupported` before opening any file

### Requirement: Identity SSE uses liustack cdc/queue

The identity stream (`GET /v1/identity/events`) MUST use `github.com/liustack/sqlite/cdc` and `queue.Follow` over the tenant file's identity tables, reference-counted per tenant and independent of the session `events` watcher. The old `PRAGMA data_version` probe (`sqliteadapter.WatchDataVersion`) MUST be deleted: cdc/queue is the single change-notification channel. A cdc change on any identity table MUST produce the coarse `all` invalidation fact; rollbacks MUST NOT wake subscribers; a cross-process commit MUST wake the first process within the driver's poller window.

#### Scenario: cross-process identity wakeup
- **WHEN** a second process commits an identity-table write to a tenant file watched by the first process
- **THEN** the first process's identity SSE subscriber wakes without making that commit
- **AND** the page re-reads its projections through ordinary authorized routes

#### Scenario: rollback does not wake identity subscribers
- **WHEN** an identity-table write is rolled back
- **THEN** no cdc change is committed and no identity subscriber wakes

## MODIFIED Requirements

### Requirement: SQLite is the only kernel backend

The contract kernel (`kernel.LogStore`) MUST have exactly one production implementation: the SQLite store over `github.com/liustack/sqlite` control and tenant files. No production boot path (`cmd/keel serve`, `keel start`, `keel daemon`, `keel admin`, `cmd/runtime`) MAY construct a PostgreSQL kernel or placement store, and the former PostgreSQL kernel seam is deleted rather than kept test-only.

#### Scenario: serve boots SQLite kernel only
- **WHEN** `keel serve` opens its core store
- **THEN** it constructs `kernel.NewSQLite` over that store
- **AND** no PostgreSQL kernel constructor exists in the tree

#### Scenario: runtime boots SQLite kernel
- **WHEN** `cmd/runtime` starts with `KEEL_DSN=sqlite:<path>` (or default path)
- **THEN** it opens a SQLite store, a SQLite kernel, SQLite placement and the SQLite handoff registry
- **AND** it refuses a `postgres://` DSN with a typed configuration error before opening any file

### Requirement: Session-event wakeup uses liustack cdc/queue

Session SSE wakeups MUST use `github.com/liustack/sqlite/cdc` and `github.com/liustack/sqlite/queue` Follow on each tenant file's `events` table. Every runtime process MUST receive every committed session event through its own `queue.Follow` reader. The isolated in-process session event bus MUST NOT be the subscription mechanism. Rollbacks MUST NOT wake subscribers, and lost change streams MUST produce a coarse wake so handlers re-read the event ledger.

#### Scenario: cross-process session event wakeup
- **WHEN** a second process commits an event to a tenant file watched by the first process
- **THEN** the first process's `SubscribeSessionEvents` channel wakes without the first process making that commit
- **AND** the durable event is readable through the first store

#### Scenario: same-process commit latency
- **WHEN** an event commits through the kernel/store in the same process
- **THEN** a subscriber is woken promptly through the cdc trigger + Follow path

#### Scenario: rollback does not wake
- **WHEN** an event insert is rolled back
- **THEN** no cdc change is committed and no subscriber wakes

#### Scenario: restart recovery
- **WHEN** a process restarts its watcher over a tenant file that already has cdc triggers/queue rows
- **THEN** the watcher resumes delivering subsequent changes without duplicating/dropping the subscription contract

### Requirement: SQLite kernel implements external-session seam

`SQLiteStore` MUST implement `kernel.ExternalStore` (upsert, set status, mark backend unavailable, get, list) over the tenant file. Native history conflicts MUST map to `kernel.ErrExternalConflict`. PostgreSQL is not a fallback.

#### Scenario: external session on SQLite
- **WHEN** a session is opened as external on SQLite
- **THEN** it is persisted in the tenant file and is never claimable by native claims

### Requirement: SQLite usage ledger exists for runtime

The tenant file MUST carry a `usage_ledger` table (tenant schema v34) and the store MUST implement `AppendUsage` and `SumUsage` on SQLite. SQLite is the only engine; the ledger keeps its key/status/upgrade semantics.

#### Scenario: runtime records token usage
- **WHEN** the runtime records provider usage through `usage.Recorder`
- **THEN** SQLite stores it in the tenant file and aggregates it by session/provider/model
