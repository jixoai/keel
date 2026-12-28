# storage-mounts Specification

## Purpose
Defines Keel's multi-storage model: compiled-in storage engines, named mounts declared in
deployment config, data-domain bindings, namespace layout, and the list/select behavior
exposed to CLI, HTTP and the settings UI. It replaces the single global backend switch.

## Requirements

### Requirement: Storage engines are listable and truthful

Keel MUST expose a registry of compiled-in storage engines. Each descriptor MUST include a
stable kind (`sqlite` or `postgres`), a display name, the engine version when known, the
storage capabilities it actually provides, and the settings fields an operator may set. The
registry MUST NOT advertise an engine that is not compiled into the binary. `sqlite` MUST
always be present and MUST be the default core engine for `keel start`-generated
configuration; `postgres` MUST require an external DSN and MUST NOT imply a bundled server.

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

SQLite mounts accept `path`, `tenants`, `busy_timeout`, `wal_limit`, `synchronous`,
`fail_closed_on_sync_error` and `namespaces.{board,superagent}`. PostgreSQL mounts accept
`dsn_env`, `schema`, `profile` (`single|cluster`), `max_conns`, `disable_rls` and
`namespaces.{board,superagent}`. The two setting sets MUST NOT be mixed. Two mounts MUST NOT
resolve to the same `(engine, canonical location, schema)`.

#### Scenario: duplicate mount name

- **WHEN** two `[[storage.mounts]]` entries use the name `local`
- **THEN** startup fails before opening a store
- **AND** the error names both entries and the declaring file

#### Scenario: mixed engine settings

- **WHEN** a `sqlite` mount also sets `dsn_env`, or a `postgres` mount sets `path`
- **THEN** validation fails with the mount name and the conflicting key

#### Scenario: unknown core mount

- **WHEN** `storage.core_mount` names a mount that is not declared
- **THEN** startup fails with a typed configuration error
- **AND** no database file or connection is created

#### Scenario: two mounts point at one SQLite file

- **WHEN** two mounts resolve to the same control path or the same board/superagent file
- **THEN** validation fails before either mount is opened
- **AND** the error names both mounts

### Requirement: Data domains bind to exactly one mount

Keel MUST bind the scopes `core`, `board` and `superagent` to mounts. `core` MUST be fixed to
`storage.core_mount` and MUST NOT be changed through the API, CLI or UI. `board` and
`superagent` MUST default to the core mount on first boot and MAY be rebound to any declared
mount. A binding MUST reference an existing mount. A mount removed from config while still
bound by an enabled module MUST fail startup with a message telling the operator to rebind or
restore it; a stale binding for a disabled module MUST be ignored with a warning. Bindings
MUST be stored in the core store with one global `bindings_revision`.

#### Scenario: first boot

- **WHEN** a fresh core store has no binding rows
- **THEN** `core`, `board` and `superagent` are initialized to the core mount
- **AND** no module is asked to open a different mount

#### Scenario: board on another mount

- **WHEN** an operator binds `board` to `team-pg` and restarts
- **THEN** the board namespace is opened on `team-pg`
- **AND** core stays on its configured mount
- **AND** the board does not inherit the core DSN or core SQLite file

#### Scenario: removed mount still bound

- **WHEN** an enabled module's binding references a mount no longer declared in config
- **THEN** startup fails before serving
- **AND** the error names the scope, mount and the config file that must be fixed

#### Scenario: disabled module with a stale binding

- **WHEN** `board` is disabled and its binding references a removed mount
- **THEN** startup succeeds and does not open a board namespace
- **AND** a warning names the stale binding

### Requirement: Binding changes are explicit and restart-required

A binding write MUST require the current global `bindings_revision` (compare-and-swap). A
successful write MUST return `restart_required=true`; the running process MUST continue using
the namespaces it already opened. Reading bindings MUST expose the persisted values and the
global revision. Writes MUST be recorded in `storage_audit` with the actor, scope, old/new
mount and result. `core` writes MUST be refused with a typed error. A rebind MUST NOT copy,
move or delete the old namespace; the UI MUST warn when the target namespace is empty and the
old data remains available on disk.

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

#### Scenario: rebind does not move data

- **WHEN** `board` is rebound from `local` to `team-pg`
- **THEN** the old board namespace remains on `local`
- **AND** the new board namespace starts empty unless it already contains data
- **AND** the API/UI response does not claim the data was migrated

### Requirement: The core registry is fail-closed

The core store MUST contain `storage_meta` with a random `deployment_id`, the configured
`core_mount`, `bindings_revision` and a non-secret canonical `core_location_hash`, plus
`storage_bindings` with the scopes. A library-external anchor (`storage-identity.json` by
default under the project's `.keel/` directory, or `$KEEL_HOME/` for `keel start`) MUST record
the same `deployment_id`, core mount and location hash. On boot Keel MUST:

- create the anchor and register the deployment when neither exists (first init);
- adopt a populated core database that has no anchor: initialize the registry if needed,
  take the database's own `deployment_id` as the authority (minting one only when the
  database has no identity yet), and write the anchor from it. This is the intended path
  for an old SQLite control database opened by the mount model for the first time;
- refuse to start when the anchor exists but the core database is empty (including a
  zero-byte file) or its `deployment_id` differs;
- refuse to start when a registry exists without a `deployment_id`, or when the anchor and
  the database disagree on core mount or location hash;
- refuse a newer or foreign schema rather than overwrite it;
- expose `keel storage reset-core` as the only explicit, backed-up reset path.

#### Scenario: core path changed accidentally

- **WHEN** the configured core SQLite path points at an empty database while the anchor
  records an existing deployment
- **THEN** startup fails with a typed identity-mismatch error
- **AND** the empty database is not initialized as a new deployment

#### Scenario: old SQLite control database adopted

- **WHEN** the configured core path points at a populated database (for example an old
  SQLite control database) and no anchor exists
- **THEN** startup succeeds, registers the deployment and writes
  `storage-identity.json` with the database's `deployment_id`, core mount and location hash
- **AND** the database's rows and the existing `deployment_id` are not replaced
- **AND** a second boot with that anchor present takes the normal path

#### Scenario: core database moved without the anchor

- **WHEN** the core database is copied to a new path but the anchor still records the old
  location hash
- **THEN** startup fails and tells the operator to move the anchor with the database or run
  `keel storage reset-core`
- **AND** no table is modified

#### Scenario: foreign database

- **WHEN** the core path contains a database owned by another application or a newer schema
- **THEN** startup fails before creating any table
- **AND** no data is modified

### Requirement: Mounts expose isolated core, board and superagent namespaces

A mount MUST provide `core`, `board` and `superagent` namespaces. SQLite mounts MUST map
them to the control file, the tenant directory, a board file and a superagent file derived
from the control path. PostgreSQL mounts MUST map only `board` and `superagent` to derived
schemas (and `namespaces` overrides); they MUST NOT provide the `core` namespace because
`storage.core_mount` is SQLite-only. Explicit `namespaces` overrides MAY be used to adopt
existing locations. Plugin data namespaces are opened by the owning module's storage
provider and follow that module's mount; there is no separate `plugins` binding in v1. Two
scopes in one mount MUST NOT resolve to the same file or schema, and two mounts MUST NOT
resolve to the same `(engine, canonical location, schema)`. Each namespace MUST own its
migration ledger and MUST fail closed on a missing, foreign or newer ledger.

#### Scenario: SQLite layout

- **WHEN** a SQLite mount uses `/data/keel.db`
- **THEN** core uses that file, tenants use `/data/keel.db.tenants`, board uses
  `/data/keel.board.db`, and superagent uses `/data/keel.superagent.db`
- **AND** a cross-namespace transaction is not attempted

#### Scenario: namespace collision

- **WHEN** a `namespaces` override maps both board and superagent to the same SQLite file or
  PostgreSQL schema
- **THEN** validation fails before opening either namespace

#### Scenario: plugin data follows its owner

- **WHEN** a superagent storage plugin declares a data namespace
- **THEN** it is opened under the superagent mount's namespace provider
- **AND** the plugin cannot choose an unrelated mount or the core tenant file

### Requirement: Startup opens only what is enabled and bound

Keel MUST open the core namespace first, then the namespaces required by the bindings of
enabled modules. An unbound mount, or a namespace belonging to a disabled module, MUST NOT be
opened or migrated at startup. A failure to open the core namespace or any required module
namespace MUST fail startup with a typed error naming the mount and namespace. An unbound
mount that is unreachable MUST be reported as degraded, not fail readiness. Probes MUST be
read-only: stat, DSN parse and connection ping MUST NOT create or migrate an unbound
namespace. Readiness MUST aggregate the core store and the required namespaces.

#### Scenario: unbound broken mount

- **WHEN** `archive` is declared but no scope is bound to it and its path is unavailable
- **THEN** the process serves core/board/superagent normally
- **AND** `GET /v1/storage/mounts` reports `archive` as degraded/unavailable
- **AND** no file or schema is created for `archive`

#### Scenario: bound mount broken

- **WHEN** `board` is enabled and bound to a PostgreSQL mount whose DSN is missing
- **THEN** startup fails before the listener binds
- **AND** the error names `board` and the mount

#### Scenario: disabled module

- **WHEN** `superagent` is disabled
- **THEN** its namespace is not opened or migrated even if it has a binding
- **AND** readiness does not claim superagent availability

### Requirement: Engines, mounts and bindings are inspectable and selectable

Keel MUST expose the registry, mount list/status and bindings through CLI, HTTP and the
settings UI. The mount projection MUST include name, engine, a redacted location, health and
the scopes using it; it MUST NOT include DSNs, passwords or secret values. Binding writes MUST
be super-admin only and audited; the `storage.manage` capability bit controls whether the UI
offers write controls and is derived from the same super-admin check. The UI MUST show
loading, empty, error, permission-denied and success states, and MUST update health/binding
changes without a manual refresh.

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

The tenant catalog and tenant files/databases MUST belong to the core mount. Keel MUST NOT
claim cross-mount transactions, cross-mount foreign keys, tenant sharding or a distributed
run queue. Board/superagent namespaces MAY contain their own tenant-scoped rows, but that
does not move tenant placement or make the tenant catalog global. Within a mount,
transactions keep the engine's existing boundary (PostgreSQL transaction; SQLite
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

### Requirement: PostgreSQL cannot be the core mount

`storage.core_mount` MUST name a declared mount whose `engine` is `sqlite`. A
postgres mount MUST be refused as core by the config validator and by
`storagemount.Open`/`StoreConfig` with a typed error, before any file, schema or
connection is created. A `postgres` mount MAY still be bound to `board`,
`superagent` or plugin data namespaces as an external mount provider, and
`namespaces.{board,superagent}` overrides keep working.

#### Scenario: postgres core rejected
- **WHEN** a project document sets `core_mount` to a postgres mount
- **THEN** `keel serve`/`keel start`/`keel daemon` fail with a typed config error
  naming `storage.core_mount`
- **AND** no PostgreSQL connection or schema is created and no SQLite file is
  opened

#### Scenario: postgres board mount still works
- **WHEN** core is a SQLite mount and `board` is bound to an external postgres
  mount
- **THEN** the board namespace uses that mount's PostgreSQL provider
- **AND** core remains on SQLite
