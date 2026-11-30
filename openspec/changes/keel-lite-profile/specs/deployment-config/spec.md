# deployment-config Specification

## ADDED Requirements

### Requirement: Deployment topology has one versioned source

`keel serve` MUST read its deployment topology from a single TOML file
(`keel.toml` by default, overridable only by `--config`/`KEEL_CONFIG`). The file
MUST carry an explicit schema version and MUST define the server address,
deployment tenant, auth mode, storage backend/profile/paths or DSN reference,
enabled modules and static plugin entries. It MUST be separate from the tenant
assembly `config.toml`; the assembly document MUST NOT select the process
storage backend, profile, modules or plugins.

#### Scenario: SQLite deployment is selected by file
- **WHEN** `keel.toml` declares `[storage] backend = "sqlite"`,
  `profile = "single"`, a control path and a tenant directory
- **THEN** `keel serve --config keel.toml` starts with the SQLite backend
- **AND** no PostgreSQL DSN or server is required

#### Scenario: tenant policy cannot change topology
- **WHEN** the tenant assembly `config.toml` changes capture or compaction
  policy
- **THEN** the process storage backend, profile, modules and plugins are
  unchanged
- **AND** the assembly loader never treats topology fields as tenant policy

### Requirement: Configuration loading is strict and fail-closed

The loader MUST decode TOML into typed Go structs, reject unknown fields,
reject a missing or unsupported version, reject duplicate plugin ids, reject
relative paths with no resolution base, and reject invalid enum values. It MUST
complete validation before opening a database or binding a listener. It MUST
NOT use implicit merge, weak coercion or a silent default backend.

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
`KEEL_DSN`, `--tenant`, `--auth` or `--store` (or equivalent environment
fallbacks). Those flags MUST be removed rather than layered under the file.
Non-topology operational flags MAY remain only if they cannot change storage,
profile, modules or plugins.

#### Scenario: legacy flag supplied
- **WHEN** an operator passes `--dsn`, `--tenant`, `--auth` or `--store` to
  `keel serve`
- **THEN** the command fails as an unknown flag
- **AND** the config file remains the only topology source

### Requirement: Module and plugin selection is validated at boot

The configuration MUST select a module graph and static plugin entries. A
disabled module MUST be absent from routes, tools and assembly. A module that is
enabled but unavailable in the compiled artifact or incompatible with the
selected profile MUST fail startup with a typed error naming the module. The
loader MUST reject an enabled SQLite module whose required build tag is absent.
There MUST be no silent PostgreSQL fallback and no runtime plugin loading.

#### Scenario: compiled-out module
- **WHEN** a lite artifact without the board SQLite implementation is asked to
  enable the board module
- **THEN** startup fails naming the unavailable module
- **AND** the server does not start in a degraded graph

#### Scenario: disabled module
- **WHEN** `board = false`
- **THEN** board routes, tools and plugin assembly are absent
- **AND** readiness never claims the board module is available

#### Scenario: duplicate plugin id
- **WHEN** two `[[plugins]]` entries declare the same `id`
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
