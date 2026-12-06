# Spec delta: storage-dialects（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: Backend selection is explicit and fail-closed

Storage MUST be selected per mount, not by one global backend switch. Each mount MUST name
its engine explicitly (`sqlite` or `postgres`) in `[[storage.mounts]]`; an empty or unknown
engine MUST fail startup with a typed error before any adapter is opened. Multiple mounts of
different engines MAY be open in one process, but every data domain MUST resolve to exactly
one mount through a persisted binding. There MUST be no silent fallback to PostgreSQL, SQLite
or an in-memory store. A database whose schema/format does not belong to the selected engine
MUST be refused rather than overwritten. The core mount MUST be fixed by
`storage.core_mount`; changing its name or identity requires an explicit operator reset or
restore. A PostgreSQL mount MAY set `profile` (`single|cluster`) and `disable_rls`; SQLite is
always `single`. There is exactly one core store per deployment; other mounts provide board or
superagent namespaces and do not host tenants in this release.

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
