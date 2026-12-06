# storage-mounts Specification

## Purpose

Defines Keel's multi-storage model: compiled-in storage engines, named mounts declared in
deployment config, data-domain bindings, namespace layout, and the list/select behavior
exposed to CLI, HTTP and the settings UI. It replaces the single global backend switch.

## Requirements

## ADDED Requirements

### Requirement: Storage engines are listable and truthful

Keel MUST expose a registry of compiled-in storage engines. Each descriptor MUST include a
stable kind (`sqlite` or `postgres`), a display name, the engine version when known, the
storage capabilities it actually provides, and the settings fields an operator may set. The
registry MUST NOT advertise an engine that is not compiled into the binary. `sqlite` MUST
always be present and MUST be the default core engine; `postgres` MUST require an external
DSN and MUST NOT imply a bundled server.

#### Scenario: desktop binary lists engines

- **WHEN** an authenticated client reads the storage engines endpoint from a release binary
- **THEN** it sees `sqlite` as available/built-in and `postgres` as external
- **AND** each descriptor reports its real capabilities (SQLite: no RLS, no cross-process
  lease, no LISTEN/NOTIFY; PostgreSQL: the inverse where configured)

#### Scenario: no phantom engine

- **WHEN** an engine kind is not compiled into the binary
- **THEN** it is absent from the registry
- **AND** configuring it in `keel.toml` fails validation before any connection is opened

### Requirement: Mounts are named, engine-typed and unique

Deployment config MUST declare mounts as `[[storage.mounts]]` entries. Each mount MUST have a
unique name matching `^[a-z][a-z0-9-]{0,31}$`, exactly one engine kind, and exactly the
settings for that engine. Unknown keys, duplicate names, mixed engine settings, an absent
`core_mount`, or a `core_mount` that does not reference a declared mount MUST fail startup
with an error naming the file, key and mount. Mount names MUST be stable across restarts;
renaming a bound mount is a configuration error, not a silent migration.

#### Scenario: duplicate mount name

- **WHEN** two `[[storage.mounts]]` entries use the name `local`
- **THEN** startup fails before opening a store
- **AND** the error names both declaring locations

#### Scenario: mixed engine settings

- **WHEN** a `sqlite` mount also sets `dsn_env`, or a `postgres` mount sets `path`
- **THEN** validation fails with the mount name and the conflicting key

#### Scenario: unknown core mount

- **WHEN** `storage.core_mount` names a mount that is not declared
- **THEN** startup fails with a typed configuration error
- **AND** no database file or connection is created

### Requirement: Data domains bind to exactly one mount

Keel MUST bind the scopes `core`, `board`, `superagent` and `plugins` to mounts. `core` MUST
be fixed to `storage.core_mount` and MUST NOT be changed through the API, CLI or UI. The other
scopes MUST default to the core mount on first boot and MAY be rebound to any declared and
enabled mount. A binding MUST reference an existing mount; a mount removed from config while
still bound MUST fail startup with a message telling the operator to rebind or restore it.
Bindings MUST be stored in the core store with a monotonically increasing revision.

#### Scenario: first boot

- **WHEN** a fresh core store has no binding rows
- **THEN** all four scopes are initialized to the core mount
- **AND** no module is asked to open a different mount

#### Scenario: board on another mount

- **WHEN** an operator binds `board` to `team-pg` and restarts
- **THEN** the board namespace is opened on `team-pg`
- **AND** core stays on its configured mount
- **AND** the board does not inherit the core DSN or core SQLite file

#### Scenario: removed mount still bound

- **WHEN** a mount referenced by a binding is no longer declared in config
- **THEN** startup fails before serving
- **AND** the error names the scope, mount and the config file that must be fixed

### Requirement: Binding changes are explicit and restart-required

A binding write MUST require the current revision (compare-and-swap). A successful write MUST
return `restart_required=true`; the running process MUST continue using the namespaces it
already opened. Reading bindings MUST expose the persisted value and revision. Writes MUST be
recorded in `storage_audit` with the actor, scope, mount and result. `core` writes MUST be
refused with a typed error.

#### Scenario: stale revision

- **WHEN** two clients write bindings with the same expected revision
- **THEN** one succeeds and the other receives a conflict
- **AND** the persisted binding is not partially updated

#### Scenario: core is immutable

- **WHEN** a client tries to bind `core` to another mount
- **THEN** the request is refused
- **AND** the persisted core binding is unchanged

#### Scenario: restart banner

- **WHEN** a binding write succeeds while the process is running
- **THEN** the response says restart is required
- **AND** the UI shows a banner until the process restarts

### Requirement: The core registry is fail-closed

The core store MUST contain `storage_meta` with the configured `core_mount` and a
`core_identity` derived from the core location (SQLite control path or PostgreSQL DSN+schema),
and `storage_bindings` with the scopes. On boot Keel MUST:
- create the rows when they are absent;
- refuse to start when the stored `core_mount` or `core_identity` differs from the configured
  core mount, unless an explicit operator reset/restore procedure is used;
- refuse a newer or foreign registry schema rather than overwrite it.

#### Scenario: core path changed accidentally

- **WHEN** the configured core SQLite path points at an empty database while the previous
  registry recorded a different identity
- **THEN** startup fails with a typed identity-mismatch error
- **AND** the empty database is not initialized as a new deployment

#### Scenario: foreign database

- **WHEN** the core path contains a database owned by another application or a newer schema
- **THEN** startup fails before creating any table
- **AND** no data is modified

### Requirement: Mounts expose four isolated namespaces

A mount MUST provide `core`, `board`, `superagent` and `plugins` namespaces. SQLite mounts
MUST map them to the control file, the tenant directory, a board file, a superagent file and
a plugins directory derived from the control path. PostgreSQL mounts MUST map them to a core
schema and derived board/superagent/plugin schemas. Explicit `namespaces` overrides MAY be
used to adopt existing locations. Two scopes in the same mount MUST NOT resolve to the same
file or schema. Each namespace MUST own its migration ledger and MUST fail closed on a
missing, foreign or newer ledger.

#### Scenario: SQLite layout

- **WHEN** a SQLite mount uses `/data/keel.db`
- **THEN** core uses that file, tenants use `/data/keel.db.tenants`, board uses
  `/data/keel.board.db`, superagent uses `/data/keel.superagent.db`, and plugins use
  `/data/keel.plugins/`
- **AND** a cross-namespace transaction is not attempted

#### Scenario: namespace collision

- **WHEN** a `namespaces` override maps both board and superagent to the same SQLite file or
  PostgreSQL schema
- **THEN** validation fails before opening either namespace

### Requirement: Startup opens only what is bound

Keel MUST open the core namespace first, then the namespaces required by the persisted
bindings. An unbound mount MUST NOT be opened as part of startup. A failure to open the core
namespace or any bound namespace MUST fail startup with a typed error naming the mount and
namespace. An unbound mount that is unreachable MUST be reported as degraded, not fail
readiness. Readiness MUST aggregate the core store and the bound namespaces.

#### Scenario: unbound broken mount

- **WHEN** `archive` is declared but no scope is bound to it and its path is unavailable
- **THEN** the process serves core/board/superagent/plugins normally
- **AND** `GET /v1/storage/mounts` reports `archive` as degraded/unavailable

#### Scenario: bound mount broken

- **WHEN** `board` is bound to a PostgreSQL mount whose DSN is missing
- **THEN** startup fails before the listener binds
- **AND** the error names `board` and the mount

### Requirement: Engines, mounts and bindings are inspectable and selectable

Keel MUST expose the registry, mount list/status and bindings through CLI, HTTP and the
settings UI. The mount projection MUST include name, engine, a redacted location, health and
the scopes using it; it MUST NOT include DSNs, passwords or secret values. Binding writes MUST
be super-admin only and audited. The UI MUST show loading, empty, error, permission-denied and
success states, and MUST update health/binding changes without a manual refresh.

#### Scenario: redacted PostgreSQL mount

- **WHEN** a client reads a PostgreSQL mount
- **THEN** it sees the `dsn_env` name and a redacted host/database projection
- **AND** it never sees the DSN value or password

#### Scenario: read-only deployment

- **WHEN** the caller lacks `storage.manage`
- **THEN** the UI renders the storage page read-only
- **AND** binding controls are disabled with a reason

#### Scenario: live status

- **WHEN** a mount probe changes from healthy to unavailable
- **THEN** the storage page receives the change over SSE
- **AND** no full-page refresh is required

### Requirement: No cross-mount tenant or transaction semantics

All tenants of a deployment MUST belong to the core mount. Keel MUST NOT claim cross-mount
transactions, cross-mount foreign keys, tenant sharding or a distributed run queue. Within a
mount, transactions keep the engine's existing boundary (PostgreSQL transaction; SQLite
`BEGIN IMMEDIATE` on one tenant file). A data domain bound to another mount is a separate
namespace and MUST NOT participate in core transactions.

#### Scenario: board transaction

- **WHEN** board data is bound to another mount
- **THEN** a board write uses that mount's namespace transaction
- **AND** it cannot roll back or commit core rows in the same transaction

#### Scenario: tenant placement

- **WHEN** a tenant is created
- **THEN** it is created on the core mount
- **AND** no API claims that a tenant can live on an arbitrary mount in this release
