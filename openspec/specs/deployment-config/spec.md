# deployment-config Specification

## Purpose

Defines the layered TOML document that selects a project's storage, listener, auth, modules, plugins and secrets with explicit path origins and no implicit merge surprises.

## Requirements

### Requirement: Configuration is layered

Keel MUST read deployment configuration from three ordered layers:

1. global `~/.keel/config.toml`
2. project `<root>/keel.toml`
3. project `<root>/keel.local.toml`

The effective configuration MUST be global < project < local. A project with no
`keel.toml` MUST inherit the global configuration; startup MUST NOT create a
project file. `keel serve --project <root>` and `keel daemon` MUST use the same
layering.

#### Scenario: project without a keel.toml
- **WHEN** `keel serve --project /srv/app` runs and `/srv/app/keel.toml` does
  not exist
- **THEN** the project starts from the global configuration
- **AND** no file is created in `/srv/app`

#### Scenario: local overlay wins
- **WHEN** global, project and local files all set `server.addr`
- **THEN** the effective address is the local file's value
- **AND** the source layer is recorded in validation/evidence

### Requirement: Merge semantics are simple and predictable

Tables MUST deep-merge. Scalars MUST override. Arrays MUST replace wholesale;
there MUST be no implicit append, keyed-list merge or deduplication. If a
deployment needs several values, it MUST express them as several named
fields/tables, not as an appended array. A local `[[plugins]]`, `roots` or
`[[storage.mounts]]` list MUST replace the lower layer's complete list.

#### Scenario: array replacement
- **WHEN** the project declares `roots = ["a", "b"]` and the local file
  declares `roots = ["c"]`
- **THEN** the effective roots are exactly `["c"]`
- **AND** `a` and `b` are not appended or retained

#### Scenario: table merge
- **WHEN** the project sets `[modules.board] enabled = true` and the local file
  sets `[modules.board] file_hosts = ["board.example"]`
- **THEN** both keys are present in the effective board table
- **AND** unrelated tables are unchanged

#### Scenario: mount array replacement
- **WHEN** the project declares mounts `local` and `team-pg`, and the local file declares only
  `archive`
- **THEN** the effective mount list is exactly `["archive"]`
- **AND** a `core_mount = "local"` in the lower layer fails validation instead of silently
  retaining `local`

### Requirement: Paths keep their declaring origin

Every relative path MUST resolve against the directory of the file that
declared it; it MUST NOT be silently rebased to the process CWD. Relative paths
MAY contain `..` and MAY point at sibling directories; there is no sandbox
restriction on a project author's paths. Project `roots` MUST be an array
resolved against the project file directory; the first root is the project
home. A mount's `path`, `tenants` and SQLite `namespaces` overrides follow the
same rule.

#### Scenario: local path resolution
- **WHEN** `keel.local.toml` declares a SQLite mount with `path = "./data/keel.db"`
- **THEN** the path resolves under the local file's directory
- **AND** the same key in `keel.toml` would have resolved under the project
  directory instead

#### Scenario: sibling root
- **WHEN** the project declares `roots = [".", "../shared-skills"]`
- **THEN** the second root resolves to the sibling directory
- **AND** it is not rejected merely for leaving the project directory

### Requirement: Validation is strict and runs after merge

Each layer MUST be decoded strictly: unknown fields, wrong types and closed-set
enum violations MUST fail with the source file and key. The global and project
files MUST declare `version = 1`; `keel.local.toml` MAY omit `version` (it then
inherits the project version) and MUST match if present. Validation of
cross-field rules MUST run on the merged document before any store or listener
is opened. Mount validation MUST include duplicate names, engine/settings
mismatch, `core_mount` existence, and cross-mount `(engine, canonical location,
schema)` uniqueness.

#### Scenario: unknown field in a local overlay
- **WHEN** `keel.local.toml` contains a key the schema does not know
- **THEN** startup fails naming the local file and key
- **AND** the merged document is not applied partially

#### Scenario: minimal local overlay
- **WHEN** `keel.local.toml` contains only changed keys and no `version`
- **THEN** it merges over the project file using the project version
- **AND** no startup bootstrap or generated file is required

#### Scenario: invalid mount
- **WHEN** a mount mixes SQLite and PostgreSQL keys, or two mounts share a location
- **THEN** startup fails before opening a store
- **AND** the error names the mount, key and declaring file

### Requirement: Secrets are environment references

Secret-bearing fields MUST name an environment variable (`dsn_env`,
`token_env`, `*_env`). The merged document MUST NOT contain secret values.
Resolution MUST fail closed when a referenced variable is missing or empty, and
errors/logs MUST NOT include the value. Every PostgreSQL mount's `dsn_env` is
resolved into a per-mount secret map; a missing variable fails validation for
that mount before any connection is opened.

#### Scenario: missing secret
- **WHEN** a merged PostgreSQL mount's `dsn_env` references an unset variable
- **THEN** startup fails naming the variable and the mount
- **AND** no connection string is logged

#### Scenario: two PostgreSQL mounts
- **WHEN** two PostgreSQL mounts reference different `dsn_env` variables
- **THEN** each resolves to its own DSN
- **AND** one missing variable does not cause the other mount to reuse the first DSN

### Requirement: Topology has one source

`keel serve`/`keel daemon` MUST NOT accept storage/module/topology selection
from legacy flags or environment values (`--dsn`, `KEEL_DSN`, `--tenant`,
`--auth`, `--store`, `--config-file`, `KEEL_CONFIG_FILE`, `KEEL_BOARD_*`,
`KEEL_SUPERAGENT_*`). Only the project/global config path may be selected by
CLI/env. Non-topology operational flags MAY remain.

#### Scenario: legacy flag
- **WHEN** an operator passes `--dsn` or `--store` to `keel serve`
- **THEN** the command fails as an unknown flag
- **AND** the layered config remains the only topology source

### Requirement: Daemon project discovery is explicit

The global config MUST declare projects through `[[projects]] root` entries.
The daemon MUST NOT scan the filesystem for projects. Each entry MAY set
`isolate` and lifecycle policy; omitted `isolate` means in-process.

#### Scenario: no implicit discovery
- **WHEN** a directory contains `keel.toml` but is not declared in the global
  `[[projects]]` list
- **THEN** `keel daemon` does not start it
- **AND** an explicit root/CLI is required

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
