# deployment-config delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Validation is strict and runs after merge

Each layer MUST be decoded strictly: unknown fields, wrong types and closed-set enum violations MUST fail with the source file and key. The global and project files MUST declare `version = 1`; `keel.local.toml` MAY omit `version` (it then inherits the project version) and MUST match if present. Validation of cross-field rules MUST run on the merged document before any store or listener is opened. Mount validation MUST include duplicate names, engine/settings mismatch, `core_mount` existence, and cross-mount canonical SQLite location uniqueness.

#### Scenario: unknown field in a local overlay
- **WHEN** `keel.local.toml` contains a key the schema does not know
- **THEN** startup fails naming the local file and key
- **AND** the merged document is not applied partially

#### Scenario: minimal local overlay
- **WHEN** `keel.local.toml` contains only changed keys and no `version`
- **THEN** it merges over the project file using the project version
- **AND** no startup bootstrap or generated file is required

#### Scenario: invalid mount
- **WHEN** a mount mixes SQLite keys with a removed PostgreSQL key, or two mounts share a location
- **THEN** startup fails before opening a store
- **AND** the error names the mount, key and declaring file

### Requirement: Secrets are environment references

Secret-bearing fields MUST name an environment variable (`token_env`, `*_env`). The merged document MUST NOT contain secret values. Resolution MUST fail closed when a referenced variable is missing or empty, and errors/logs MUST NOT include the value. PostgreSQL mount DSNs (`dsn_env`) were removed with the engine (issue #749): a `dsn_env` key is rejected by name, never resolved.

#### Scenario: missing secret
- **WHEN** a merged document references a secret environment variable that is unset
- **THEN** startup fails naming the variable
- **AND** no secret value is logged

#### Scenario: two PostgreSQL mounts
- **WHEN** two mounts carry `dsn_env` keys (removed PostgreSQL mounts)
- **THEN** startup fails naming the first removed key and SQLite as the only engine
- **AND** neither `dsn_env` variable is read or reused

### Requirement: Storage mounts are declared as named engine instances

Storage topology MUST be declared as `storage.core_mount` plus `[[storage.mounts]]` entries. Each mount MUST have a unique `name`, an `engine` from the compiled-in set (`sqlite` only; issue #749), and the settings for exactly that engine. A mount MUST NOT mix engine-specific keys. Relative paths MUST resolve against the declaring layer file, like every other path in this spec. `storage.core_mount` MUST reference one declared mount whose engine is `sqlite`; `engine = "postgres"` MUST fail validation with the typed `storageengine.ErrUnknownEngine` error naming `sqlite` as the supported engine. Bindings are product state, not config; they are initialized from `core_mount` and changed through CLI/API.

SQLite mount keys: `path` (control database), optional `tenants`, optional `busy_timeout`, `wal_limit`, `synchronous`, `fail_closed_on_sync_error`, and optional `namespaces.{board,superagent}` path overrides. The removed PostgreSQL keys (`dsn_env`, `schema`, `profile`, `max_conns`, `disable_rls`) MUST be rejected by key with a message naming the key and SQLite as the only engine. The former top-level `storage.profile` and `storage.disable_rls` keys are rejected as before.

#### Scenario: valid local mount

- **WHEN** a project declares `storage.core_mount = "local"` and a `[[storage.mounts]]` entry named `local` with `engine = "sqlite"` and `path = "./data/keel.db"`
- **THEN** the path resolves under the project file's directory
- **AND** the mount is the core mount

#### Scenario: mount array replacement

- **WHEN** the project declares two mounts and `keel.local.toml` declares one different mount
- **THEN** the effective `storage.mounts` list is exactly the local file's list
- **AND** no mount is appended or merged by name
- **AND** if `core_mount` still names a replaced mount, validation fails and names the local file that replaced the array

#### Scenario: PostgreSQL mount keeps its profile and RLS switch

- **WHEN** a mount carries `engine = "postgres"` with `profile = "single"` and `disable_rls = true`
- **THEN** validation rejects the mount and names the removed key/engine and SQLite as the only engine
- **AND** a SQLite mount in the same document is unaffected

### Requirement: Legacy storage topology is rejected

The loader MUST reject the former `[storage] backend`, `profile`, `dsn_env`, `sqlite_control`, `sqlite_tenants`, `sqlite_busy_timeout`, `wal_limit`, `sqlite_fail_closed_on_sync_error` and `disable_rls` keys, and the former `[modules.board]`/`[modules.superagent]` storage keys (`backend`, `profile`, `dsn_env`, `sqlite_path`, `schema`). The error MUST name the file/key and show a minimal `[[storage.mounts]]` example. There MUST NOT be an automatic translation or fallback.

#### Scenario: old single-backend config

- **WHEN** a config contains `[storage] backend = "postgres"` and `dsn_env = "KEEL_DSN"`
- **THEN** startup fails with a message naming both keys
- **AND** the message contains a `[[storage.mounts]]` example
- **AND** no store is opened

#### Scenario: old board storage keys

- **WHEN** `[modules.board]` still contains `backend` or `sqlite_path`
- **THEN** startup fails before the board namespace is opened
- **AND** the error tells the operator to use `keel storage bind board <mount>`
