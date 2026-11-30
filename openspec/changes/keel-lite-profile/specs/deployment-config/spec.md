# deployment-config Specification

## ADDED Requirements

### Requirement: Deployment topology has one versioned source

`keel serve` MUST read its deployment topology from a single TOML file
(`keel.toml` by default, overridable only by `--config`/`KEEL_CONFIG`). The file
MUST carry an explicit schema version and MUST define the server address,
deployment tenant, auth mode, storage backend/profile/paths or DSN reference,
enabled modules, board and superagent settings, and static plugin entries. It
MUST be separate from the tenant assembly `config.toml`, which is referenced
only as a document path (`[assembly] file`); the assembly document MUST NOT
select the process storage backend, profile, modules or plugins. `keel serve`
MUST fail when the deployment file is missing; `keel start` MAY bootstrap a
minimal SQLite lite file on first run.

#### Scenario: SQLite deployment is selected by file
- **WHEN** `keel.toml` declares `[storage] backend = "sqlite"`,
  `profile = "single"`, a control path and a tenant directory
- **THEN** `keel serve --config keel.toml` starts with the SQLite backend
- **AND** no PostgreSQL DSN or server is required

#### Scenario: first-run bootstrap
- **WHEN** `keel start` runs with no deployment file
- **THEN** it writes a minimal `keel.toml` selecting the SQLite lite profile
- **AND** the subsequent server start uses that file

#### Scenario: tenant policy cannot change topology
- **WHEN** the tenant assembly `config.toml` changes capture or compaction
  policy
- **THEN** the process storage backend, profile, modules and plugins are
  unchanged
- **AND** the assembly loader never treats topology fields as tenant policy

### Requirement: Configuration loading is strict and fail-closed

The loader MUST decode TOML into typed Go structs, reject unknown fields,
reject a missing or unsupported version, reject duplicate module/plugin ids,
reject relative paths with no resolution base, and reject invalid enum values.
It MUST complete validation before opening a database or binding a listener. It
MUST NOT use implicit merge, weak coercion or a silent default backend.

#### Scenario: unknown field
- **WHEN** `keel.toml` contains a field the loader does not know
- **THEN** startup fails with a typed configuration error naming the field
- **AND** no database file is created and no port is bound

#### Scenario: unsupported version
- **WHEN** `version` is absent or is not the loader's supported version
- **THEN** startup fails before any service is constructed

#### Scenario: SQLite cluster request
- **WHEN** `backend = "sqlite"` and `profile = "cluster"`
- **THEN** startup fails before opening a SQLite file
- **AND** the error names the unsupported backend/profile combination

#### Scenario: mixed backend sources
- **WHEN** the storage table supplies both a SQLite control path and a
  PostgreSQL DSN reference
- **THEN** startup fails rather than choosing one silently

### Requirement: Secrets are environment references

The configuration file MUST NOT contain secret values. A secret-bearing field
MUST name an environment variable (for example `dsn_env = "KEEL_DSN"`), and
the loader MUST fail closed when the referenced variable is absent or empty.
`.env.team`/`.env.personal` remain the only secret stores.

#### Scenario: missing secret
- **WHEN** `postgres_dsn_env` names an unset environment variable
- **THEN** startup fails with an error naming the missing variable
- **AND** no connection string is logged or written to disk

### Requirement: Topology flags are not a second source

`keel serve` MUST NOT accept storage/topology selection from `--dsn`,
`KEEL_DSN`, `--tenant`, `--auth`, `--store`, `--config-file`,
`KEEL_CONFIG_FILE`, `KEEL_BOARD_*` or `KEEL_SUPERAGENT_*` (or equivalent
environment fallbacks). Those flags/values MUST be removed rather than layered
under the file. `keel admin`/`keel doctor` MUST read the same `--config` file
for the deployment they inspect; `keel db` may keep its own DSN because it
manages a local PostgreSQL cluster and is not a server topology source.
Non-topology operational flags MAY remain only if they cannot change storage,
profile, modules or plugins.

#### Scenario: legacy flag supplied
- **WHEN** an operator passes `--dsn`, `--tenant`, `--auth`, `--store` or
  `--config-file` to `keel serve`
- **THEN** the command fails as an unknown flag
- **AND** the config file remains the only topology source

#### Scenario: board env is ignored by serve
- **WHEN** `KEEL_BOARD_SQLITE_PATH` or `KEEL_BOARD_BACKEND` is set while
  `keel.toml` configures the board module
- **THEN** the serve path uses the file settings
- **AND** the environment value cannot silently override storage selection

### Requirement: Module and plugin selection is validated at boot

The configuration MUST select a module graph and static plugin entries. A
disabled module MUST not be assembled, MUST open no storage and MUST contribute
no routes or tools; an existing HTTP path MAY answer a typed disabled response
without loading the module. A module that is enabled but unavailable in the
compiled artifact or incompatible with the selected profile MUST fail startup
with a typed error naming the module. The loader MUST reject an enabled SQLite
module whose required build tag is absent. Board settings MUST NOT inherit the
core storage handle. There MUST be no silent PostgreSQL fallback and no runtime
plugin code loading.

#### Scenario: compiled-out module
- **WHEN** a lite artifact without the board SQLite implementation is asked to
  enable the board module
- **THEN** startup fails naming the unavailable module
- **AND** the server does not start in a degraded graph

#### Scenario: disabled module
- **WHEN** `modules.board.enabled = false`
- **THEN** no board module is assembled and no board storage is opened
- **AND** readiness never claims the board module is available

#### Scenario: duplicate id
- **WHEN** two module or plugin entries declare the same id
- **THEN** startup fails before plugin discovery

### Requirement: PostgreSQL remains a valid deployment selection

A PostgreSQL deployment MUST be expressible in the same file with
`backend = "postgres"` and a DSN environment reference. Selecting PostgreSQL
MUST NOT require any SQLite path or module build tag. The file MUST reject a
PostgreSQL profile that requires an unavailable capability in the same
fail-closed way as SQLite.

#### Scenario: PostgreSQL by file
- **WHEN** `keel.toml` selects PostgreSQL with a valid DSN reference
- **THEN** the server uses the PostgreSQL adapter and multi-process profile
- **AND** no SQLite file is opened
