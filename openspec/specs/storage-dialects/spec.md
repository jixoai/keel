# storage-dialects Specification

## Purpose
Define the dialect-neutral storage contract and the rules for selecting a named
mount per data domain: typed capabilities, normalized errors, explicit
PostgreSQL/SQLite engine selection, tenant-scoped adapters and fail-closed
refusal when a required capability is absent.

## Requirements

### Requirement: Backend selection is explicit and fail-closed

Storage MUST be selected per mount, not by one global backend switch. Each mount MUST name
its engine explicitly (`sqlite` or `postgres`) in `[[storage.mounts]]`; an empty or unknown
engine MUST fail startup with a typed error before any adapter is opened. Multiple mounts of
different engines MAY be open in one process, but every data domain MUST resolve to exactly
one mount through a persisted binding. There MUST be no silent fallback to PostgreSQL, SQLite
or an in-memory store. A database whose schema/format does not belong to the selected engine
MUST be refused rather than overwritten. The core mount MUST be a SQLite mount fixed by
`storage.core_mount`; a `postgres` mount MUST be refused as core with the typed
`storageengine.ErrPostgresCoreMount` error and may only serve non-core namespaces
(board/superagent/plugins). Changing the core mount's name or identity requires an explicit
operator reset or restore. A PostgreSQL mount MAY set `profile` (`single|cluster`) and
`disable_rls`; SQLite is always `single`. There is exactly one core store per deployment;
other mounts provide board or superagent namespaces and do not host tenants in this release.

#### Scenario: unknown backend

- **WHEN** a mount declares `engine = "mysql"` or omits `engine`
- **THEN** startup fails before opening any store
- **AND** the error names the mount and the supported engines

#### Scenario: empty backend never defaults to PostgreSQL

- **WHEN** a mount omits `engine` or sets it to an empty string
- **THEN** startup fails with a typed configuration error
- **AND** no PostgreSQL or SQLite adapter is opened by default

#### Scenario: backend inferred from the DSN scheme

- **WHEN** a mount provides only a PostgreSQL DSN or only a SQLite path without an explicit
  `engine`
- **THEN** startup fails; the engine is not inferred from the DSN scheme or path
- **AND** the error names the mount and the required `engine` key

#### Scenario: multiple engines in one process

- **WHEN** core is bound to a SQLite mount and board is bound to a PostgreSQL mount
- **THEN** both mounts are opened independently
- **AND** neither domain receives the other mount's DSN/path
- **AND** no transaction spans the two mounts

#### Scenario: no cross-dialect wonder

- **WHEN** a SQLite file is opened as PostgreSQL or a PostgreSQL database is opened as SQLite
- **THEN** the open/migrate step fails with a typed incompatibility error
- **AND** no table is created or dropped in the wrong backend

### Requirement: The public store API is dialect-neutral

`internal/store` MUST expose the same public method surface to callers
regardless of backend. Its implementation MUST NOT require callers to import
`pgx`, `pgxpool` or `pgconn` types, and a caller MUST NOT receive a concrete
pool type that only PostgreSQL can satisfy. SQL and driver errors MUST be
normalized at the storage boundary.

#### Scenario: caller compiles against both adapters
- **WHEN** a service calls the store API with PostgreSQL and then SQLite
- **THEN** the same call site and method signatures compile and run
- **AND** no caller branches on a concrete driver type

#### Scenario: normalized errors
- **WHEN** a unique constraint or a missing row is returned by either backend
- **THEN** the store returns `ErrConflict` or `ErrNotFound` respectively
- **AND** callers do not inspect a backend-specific error type

### Requirement: Capabilities are declared, not assumed

Every adapter MUST report a capability set. At minimum the contract MUST
distinguish durable storage, owned migrations, RLS-equivalent isolation, and
cross-process leases. An operation or an assembly that requires a capability
the adapter does not declare MUST return a typed `ErrUnsupported` before
mutating data; it MUST NOT silently degrade to a weaker guarantee.

#### Scenario: capability refusal
- **WHEN** an assembly requires cross-process leases and selects an adapter
  that declares `CrossProcessLeases=false`
- **THEN** startup fails with `ErrUnsupported` naming the capability
- **AND** no listener or worker starts

### Requirement: Migrations are adapter-owned

Each adapter MUST own its schema and migration history. The contract MUST
provide an idempotent migrate step that is safe under concurrent starts. A
migration MUST NOT execute PostgreSQL DDL on SQLite or SQLite DDL on
PostgreSQL.

#### Scenario: concurrent start
- **WHEN** two processes open the same empty database concurrently
- **THEN** both either complete the migration or one waits and then observes
  the completed schema
- **AND** no partial schema is left behind

### Requirement: Board and superagent compose through the contract

The board plugin MUST consume the storage contract and open the namespace selected by its
domain binding. The superagent plugin MUST consume the board plugin service and MUST NOT
import a concrete board database driver or open the board database itself. Both MUST work on
either engine the board assembly declares capabilities for, without a board-specific DSN or
SQLite path in config.

Keel's core identity, sessions, plugin platform store and superagent domain store MAY run on
SQLite as the default; this requirement claims the same composition contract for both
engines. A mount MAY override the board/superagent schema or file through `namespaces`, but
two scopes in one mount MUST NOT resolve to the same namespace.

#### Scenario: board on SQLite

- **WHEN** the `board` binding resolves to a SQLite mount
- **THEN** the board service starts on that mount's board namespace
- **AND** superagent reaches it only through the board plugin service

#### Scenario: board SQLite is single-process

- **WHEN** the board binding selects SQLite
- **THEN** the single-process profile is required
- **AND** the cluster profile is refused with a typed `ErrUnsupported` naming
  `cross_process_leases` before the SQLite file is created

#### Scenario: board on PostgreSQL

- **WHEN** the `board` binding selects a PostgreSQL mount
- **THEN** the same board service contract and superagent path are used
- **AND** the board does not inherit the core mount's schema or DSN

#### Scenario: core and board on different mounts

- **WHEN** core and board are bound to different mounts
- **THEN** each namespace opens under its own migration ledger
- **AND** a board write cannot commit or roll back core rows in the same transaction

#### Scenario: disabled module does not open a mount

- **WHEN** `board` is disabled and its binding names another mount
- **THEN** that mount's board namespace is not opened or migrated
- **AND** the core mount still starts normally

#### Scenario: PostgreSQL single-process mount

- **WHEN** a PostgreSQL mount declares `profile = "single"`
- **THEN** its board namespace refuses a cluster-only assembly before opening
- **AND** `disable_rls` applies only to that mount

### Requirement: One conformance suite, two backends

The storage conformance suite MUST run against every supported adapter. A new
adapter is not "supported" until the suite covers durability, tenant isolation,
conflict/not-found errors, transactions and capability refusal. PostgreSQL
regression tests MUST continue to pass unchanged when the contract is
introduced.

#### Scenario: adapter promotion
- **WHEN** a SQLite adapter is proposed as supported
- **THEN** it passes the same conformance suite as PostgreSQL (excluding
  features it explicitly declares unsupported)
- **AND** the PostgreSQL suite remains green

### Requirement: MCP OAuth pending operations retry transient PostgreSQL contention

On PostgreSQL, `PruneMCPOAuthPending` and `StartMCPOAuthPending` MUST retry
transient concurrency failures (`40P01`, `40001`, `55P03`, and `57014` scoped
to these two operations) with a budget of 4 attempts and a `10+attempt*20ms`
backoff between attempts. Non-transient failures and a done context MUST return
immediately; `57014` MUST NOT enter the adapter-wide `storage.ErrTransient`
taxonomy.

#### Scenario: concurrent prune and start hit a PostgreSQL deadlock

- **WHEN** concurrent pruners and pending starts contend on
  `mcp_oauth_pending` and PostgreSQL aborts one statement with `40P01`
- **THEN** the store replays the DELETE or the whole start transaction within
  the 4-attempt budget and returns success

#### Scenario: retry budget is exhausted or context cancels

- **WHEN** every attempt fails transiently, or the caller's context is canceled
- **THEN** the method stops after at most 4 attempts (or immediately on
  cancellation) and returns the last transient error (or `ctx.Err()`)
- **AND** permanent failures (e.g. `23505`) surface on the first attempt

### Requirement: MCP OAuth pending operations keep their idempotent semantics

`PruneMCPOAuthPending` MUST remain an idempotent DELETE with the same predicate
and report the successful attempt's `RowsAffected`; an unexpired, unconsumed
row MUST NOT be deleted by any attempt. `StartMCPOAuthPending` MUST replay the
whole transaction from a fresh `Begin` (advisory lock, supersede, insert,
commit), keeping the one-active partial unique index. SQLite MUST NOT retry
either method.

#### Scenario: start replay leaves no partial state

- **WHEN** a start transaction aborts transiently after the supersede or insert
- **THEN** the replay begins a fresh transaction and leaves exactly one active
  pending row per (tenant, server)
- **AND** an unexpired, unconsumed pending row survives the churn

#### Scenario: SQLite path unchanged

- **WHEN** the store runs on SQLite
- **THEN** `PruneMCPOAuthPending` and `StartMCPOAuthPending` keep their existing
  behavior without the PostgreSQL retry loop
