# storage-dialects delta (keel-liustack-kernel-only)

## MODIFIED Requirements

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
