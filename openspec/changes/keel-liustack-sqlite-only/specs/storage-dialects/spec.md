# storage-dialects delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Backend selection is explicit and fail-closed

Storage MUST be selected per mount, not by one global backend switch. Each mount MUST name its engine explicitly in `[[storage.mounts]]`; in this release the only compiled engine is `sqlite` (issue #749). An empty, `postgres` or unknown `engine` MUST fail startup with a typed error before any adapter is opened. Every data domain MUST resolve to exactly one mount through a persisted binding. There MUST be no silent fallback to PostgreSQL, SQLite or an in-memory store. A database whose schema/format does not belong to the selected engine MUST be refused rather than overwritten. The core mount MUST be a SQLite mount fixed by `storage.core_mount`; `engine = "postgres"` MUST be refused with the typed `storageengine.ErrUnknownEngine` error naming `sqlite` as the supported engine. Changing the core mount's name or identity requires an explicit operator reset or restore. There is exactly one core store per deployment; other SQLite mounts provide board or superagent namespaces and do not host tenants in this release.

#### Scenario: unknown backend

- **WHEN** a mount declares `engine = "mysql"` or omits `engine`
- **THEN** startup fails before opening any store
- **AND** the error names the mount and the supported engines

#### Scenario: empty backend never defaults to PostgreSQL

- **WHEN** a mount omits `engine` or sets it to an empty string
- **THEN** startup fails with a typed configuration error
- **AND** no PostgreSQL or SQLite adapter is opened by default

#### Scenario: backend inferred from the DSN scheme

- **WHEN** a mount provides a `postgres://` DSN or a SQLite path without an explicit `engine`
- **THEN** startup fails; the engine is not inferred from the DSN scheme or path
- **AND** the error names the mount and the required `engine` key

#### Scenario: multiple engines in one process

- **WHEN** core is bound to one SQLite mount and board is bound to a second SQLite mount
- **THEN** both mounts are opened independently
- **AND** neither domain receives the other mount's path
- **AND** no transaction spans the two mounts

#### Scenario: no cross-dialect wonder

- **WHEN** a SQLite file is opened as another engine or a foreign database is opened as SQLite
- **THEN** the open/migrate step fails with a typed incompatibility error
- **AND** no table is created or dropped

#### Scenario: postgres engine is rejected

- **WHEN** a mount declares `engine = "postgres"`, with or without `dsn_env`/`schema`/`profile`/`max_conns`/`disable_rls`
- **THEN** startup fails before opening any store
- **AND** the error is typed `storageengine.ErrUnknownEngine` (or names the removed key) and names `sqlite` as the only supported engine

### Requirement: The public store API is dialect-neutral

`internal/store` MUST expose the same public method surface to callers independently of backend. Its implementation MUST NOT require callers to import `pgx`, `pgxpool` or `pgconn` types, and the module graph MUST NOT contain any `github.com/jackc/pgx` module. SQL and driver errors MUST be normalized at the storage boundary.

#### Scenario: caller compiles against both adapters
- **WHEN** a service calls the store API
- **THEN** the same call site and method signatures compile and run
- **AND** no caller branches on a concrete driver type

#### Scenario: normalized errors
- **WHEN** a unique constraint or a missing row is returned by the store
- **THEN** the store returns `ErrConflict` or `ErrNotFound` respectively
- **AND** callers do not inspect a driver-specific error type

#### Scenario: module graph has no pgx
- **WHEN** `go list -m all` runs after `go mod tidy`
- **THEN** no `github.com/jackc/pgx*` or `github.com/jackc/puddle*` module appears
- **AND** no production or test Go file imports them

### Requirement: Capabilities are declared, not assumed

Every adapter MUST report a capability set. At minimum the contract MUST distinguish durable storage, owned migrations, RLS-equivalent isolation, and cross-process leases. An operation or an assembly that requires a capability the adapter does not declare MUST return a typed `ErrUnsupported` before mutating data; it MUST NOT silently degrade to a weaker guarantee.

#### Scenario: capability refusal
- **WHEN** an assembly requires cross-process leases and selects an adapter that declares `CrossProcessLeases=false`
- **THEN** startup fails with `ErrUnsupported` naming the capability
- **AND** no listener or worker starts

### Requirement: Migrations are adapter-owned

Each adapter MUST own its schema and migration history. The contract MUST provide an idempotent migrate step that is safe under concurrent starts. A migration MUST NOT execute SQLite DDL on another engine or another engine's DDL on SQLite.

#### Scenario: concurrent start
- **WHEN** two processes open the same empty database concurrently
- **THEN** both either complete the migration or one waits and then observes the completed schema
- **AND** no partial schema is left behind

### Requirement: Board and superagent compose through the contract

The board plugin MUST consume the storage contract and open the namespace selected by its domain binding. The superagent plugin MUST consume the board plugin service and MUST NOT import a concrete board database driver or open the board database itself. Both MUST work on the SQLite engine the board assembly declares capabilities for, without a board-specific DSN or SQLite path in config.

Keel's core identity, sessions, plugin platform store and superagent domain store run on SQLite. A mount MAY override the board/superagent file through `namespaces`, but two scopes in one mount MUST NOT resolve to the same file.

#### Scenario: board on SQLite

- **WHEN** the `board` binding resolves to a SQLite mount
- **THEN** the board service starts on that mount's board namespace
- **AND** superagent reaches it only through the board plugin service

#### Scenario: board SQLite is single-process

- **WHEN** the board binding selects SQLite
- **THEN** the single-process profile is required
- **AND** the cluster profile is refused with a typed `ErrUnsupported` naming `cross_process_leases` before the SQLite file is created

#### Scenario: board on PostgreSQL

- **WHEN** the `board` binding selects an `engine = "postgres"` mount
- **THEN** config validation rejects the mount naming the removed engine and SQLite as the only engine
- **AND** no board namespace is opened on that mount

#### Scenario: core and board on different mounts

- **WHEN** core and board are bound to different SQLite mounts
- **THEN** each namespace opens under its own migration ledger
- **AND** a board write cannot commit or roll back core rows in the same transaction

#### Scenario: disabled module does not open a mount

- **WHEN** `board` is disabled and its binding names another mount
- **THEN** that mount's board namespace is not opened or migrated
- **AND** the core mount still starts normally

#### Scenario: PostgreSQL single-process mount

- **WHEN** a mount declares `engine = "postgres"` and `profile = "single"`
- **THEN** validation rejects the mount and names the removed key/engine and SQLite as the only engine
- **AND** no privacy/RLS setting applies to any mount

### Requirement: One conformance suite, two backends

The storage conformance suite MUST run against the SQLite adapter. A future adapter is not "supported" until the suite covers durability, tenant isolation, conflict/not-found errors, transactions and capability refusal. The former PostgreSQL adapter and its regression tests were removed with the engine (issue #749); the SQLite suite is the only storage conformance suite.

#### Scenario: adapter promotion
- **WHEN** a storage adapter is proposed as supported
- **THEN** it passes the same conformance suite as SQLite (excluding features it explicitly declares unsupported)
- **AND** the SQLite suite remains green

## REMOVED Requirements

### Requirement: MCP OAuth pending operations retry transient PostgreSQL contention

**Reason**: The PostgreSQL engine and its transient-error taxonomy (40P01/40001/55P03/57014) were removed with issue #749; the retry loop only existed for PostgreSQL contention.

**Migration**: Remove the PostgreSQL retry loop from `PruneMCPOAuthPending`/`StartMCPOAuthPending`; SQLite keeps its single-transaction behavior. Tests for the PostgreSQL deadlock replay are deleted.

### Requirement: MCP OAuth pending operations keep their idempotent semantics

**Reason**: Its SQLite half is preserved as part of the single-engine behavior; the PostgreSQL replay scenario is removed with the engine.

**Migration**: Keep the idempotent DELETE and fresh-transaction start on SQLite; drop the PostgreSQL-specific replay expectations.
