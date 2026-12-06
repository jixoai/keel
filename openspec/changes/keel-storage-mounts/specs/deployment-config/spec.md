# Spec delta: deployment-config（keel-storage-mounts）

## ADDED Requirements

### Requirement: Storage mounts are declared as named engine instances

Storage topology MUST be declared as `storage.core_mount` plus `[[storage.mounts]]`
entries. Each mount MUST have a unique `name`, an `engine` from the compiled-in set
(`sqlite` or `postgres`), and the settings for exactly that engine. A mount MUST NOT mix
engine-specific keys. Relative paths MUST resolve against the declaring layer file, like
every other path in this spec. `storage.core_mount` MUST reference one declared mount.
Bindings are product state, not config; they are initialized from `core_mount` and changed
through CLI/API.

#### Scenario: valid local mount

- **WHEN** a project declares `storage.core_mount = "local"` and a `[[storage.mounts]]`
  entry named `local` with `engine = "sqlite"` and `path = "./data/keel.db"`
- **THEN** the path resolves under the project file's directory
- **AND** the mount is the core mount

#### Scenario: mount array replacement

- **WHEN** the project declares two mounts and `keel.local.toml` declares one different mount
- **THEN** the effective `storage.mounts` list is exactly the local file's list
- **AND** no mount is appended or merged by name

### Requirement: Legacy storage topology is rejected

The loader MUST reject the former `[storage] backend`, `profile`, `dsn_env`,
`sqlite_control`, `sqlite_tenants`, `sqlite_busy_timeout`, `wal_limit`,
`sqlite_fail_closed_on_sync_error` and `disable_rls` keys, and the former
`[modules.board]`/`[modules.superagent]` storage keys (`backend`, `profile`, `dsn_env`,
`sqlite_path`, `schema`). The error MUST name the file/key and show a minimal
`[[storage.mounts]]` example. There MUST NOT be an automatic translation or fallback.

#### Scenario: old single-backend config

- **WHEN** a config contains `[storage] backend = "postgres"` and `dsn_env = "KEEL_DSN"`
- **THEN** startup fails with a message naming both keys
- **AND** the message contains a `[[storage.mounts]]` example
- **AND** no store is opened

#### Scenario: old board storage keys

- **WHEN** `[modules.board]` still contains `backend` or `sqlite_path`
- **THEN** startup fails before the board namespace is opened
- **AND** the error tells the operator to use `keel storage bind board <mount>`
