# storage-dialects Specification

## Purpose
Define the dialect-neutral storage contract and the rules for selecting a named
mount per data domain: typed capabilities, normalized errors, explicit
PostgreSQL/SQLite engine selection, tenant-scoped adapters and fail-closed
refusal when a required capability is absent.

## Requirements

### Requirement: Backend selection is explicit and fail-closed

The runtime MUST select exactly one storage backend from explicit configuration
(DSN scheme or an equivalent typed setting). An empty backend MUST NOT default
to PostgreSQL: it MUST be inferred only from a recognized DSN scheme
(`postgres://`/`postgresql://`/a libpq keyword DSN or `sqlite:`/`file:`/a
path-safe file path) or return a typed not-configured error. The board mount
MUST NOT inherit the host's core DSN: enabling it requires a board-specific
source (`KEEL_BOARD_DSN`, `KEEL_BOARD_BACKEND` or `KEEL_BOARD_SQLITE_PATH`, or
an explicit Options value). If an enabled host supplied no board-specific
storage configuration, the board MUST stay disabled rather than open
PostgreSQL. Unknown backends, unknown schemes, ambiguous plain paths and mixed
sources MUST fail startup with a typed error before any adapter is opened. There
MUST be no silent fallback to PostgreSQL, SQLite or an in-memory store, and an
existing database whose schema/format does not belong to the selected dialect
MUST be refused rather than overwritten.

#### Scenario: unknown backend
- **WHEN** the configured storage backend is not `postgres` or `sqlite`
- **THEN** startup fails before serving traffic with an error naming the
  supported backends

#### Scenario: empty backend never defaults to PostgreSQL
- **WHEN** an enabled board has no board-specific backend/DSN/path
- **THEN** the mount reports a typed not-configured condition and the board stays
  disabled
- **AND** a non-empty host/core DSN alone does not enable it
- **AND** no PostgreSQL connection is opened

#### Scenario: backend inferred from the DSN scheme
- **WHEN** the backend is empty and the DSN is `postgres://…`,
  `postgresql://…`, a libpq keyword DSN, or `sqlite:/…`/`file:/…`/a path-safe
  path
- **THEN** the matching backend is selected before open
- **AND** a PostgreSQL DSN plus a SQLite path, an unknown scheme, or a plain
  path containing `=`/whitespace/`?`/`#` is a typed error

#### Scenario: no cross-dialect wonder
- **WHEN** a SQLite file is opened as PostgreSQL or a PostgreSQL database is
  opened as SQLite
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

The board plugin MUST consume the storage contract and select a supported
adapter from configuration. The superagent plugin MUST consume the board
plugin service and MUST NOT import a concrete board database driver or open the
board database itself. This composition MUST work with either backend that
declares the capabilities the board assembly requires.

The Keel-side mount is board-only in this change. Keel's core identity,
sessions, plugin platform store and superagent domain store MAY remain
PostgreSQL; this requirement does not claim a core SQLite runtime.

#### Scenario: board on SQLite
- **WHEN** the board plugin is configured with a SQLite adapter that declares
  its required capabilities
- **THEN** the board service starts and serves its domain operations
- **AND** superagent reaches it only through the board plugin service

#### Scenario: board SQLite is single-process
- **WHEN** the Keel board mount selects SQLite
- **THEN** the single-process profile is required
- **AND** the cluster profile is refused with a typed `ErrUnsupported` naming
  `cross_process_leases` before the SQLite file is created

#### Scenario: board on PostgreSQL
- **WHEN** the board plugin is configured with PostgreSQL
- **THEN** the same board service contract and superagent path are used
- **AND** the historical cluster assembly still works without a new flag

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
