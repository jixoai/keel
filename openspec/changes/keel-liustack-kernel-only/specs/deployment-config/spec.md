# deployment-config delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: Storage mounts are declared as named engine instances

Storage topology MUST be declared as `storage.core_mount` plus `[[storage.mounts]]`
entries. Each mount MUST have a unique `name`, an `engine` from the compiled-in set
(`sqlite` or `postgres`), and the settings for exactly that engine. A mount MUST NOT mix
engine-specific keys. Relative paths MUST resolve against the declaring layer file, like
every other path in this spec. `storage.core_mount` MUST reference one declared mount whose
engine is `sqlite`; naming a `postgres` mount MUST fail validation with the typed
`storageengine.ErrPostgresCoreMount` error on the `storage.core_mount` key. Bindings are
product state, not config; they are initialized from `core_mount` and changed through
CLI/API.

SQLite mount keys: `path` (control database), optional `tenants`, optional `busy_timeout`,
`wal_limit`, `synchronous`, `fail_closed_on_sync_error`, and optional
`namespaces.{board,superagent}` path overrides. PostgreSQL mount keys: `dsn_env`, optional
`schema`, optional `profile` (`single|cluster`), `max_conns`, `disable_rls`, and optional
`namespaces.{board,superagent}` schema overrides; a PostgreSQL mount serves only non-core
namespaces. The former top-level `storage.profile` and `storage.disable_rls` keys are
rejected; the per-mount forms replace them.

#### Scenario: valid local mount

- **WHEN** a project declares `storage.core_mount = "local"` and a `[[storage.mounts]]`
  entry named `local` with `engine = "sqlite"` and `path = "./data/keel.db"`
- **THEN** the path resolves under the project file's directory
- **AND** the mount is the core mount

#### Scenario: mount array replacement

- **WHEN** the project declares two mounts and `keel.local.toml` declares one different mount
- **THEN** the effective `storage.mounts` list is exactly the local file's list
- **AND** no mount is appended or merged by name
- **AND** if `core_mount` still names a replaced mount, validation fails and names the local
  file that replaced the array

#### Scenario: PostgreSQL mount keeps its profile and RLS switch

- **WHEN** a PostgreSQL mount declares `profile = "single"` and `disable_rls = true`
- **THEN** those settings apply to that mount only
- **AND** a SQLite mount in the same document is unaffected
