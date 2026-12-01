# deployment-config Specification

## Purpose

Defines the layered TOML document that selects a project's storage, listener, auth, modules, plugins and secrets with explicit path origins and no implicit merge surprises.

## ADDED Requirements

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
fields/tables, not as an appended array. A local `[[plugins]]` or `roots` list
MUST replace the lower layer's complete list.

#### Scenario: array replacement
- **WHEN** the project declares `roots = ["a", "b"]` and the local file
  declares `roots = ["c"]`
- **THEN** the effective roots are exactly `["c"]`
- **AND** `a` and `b` are not appended or retained

#### Scenario: table merge
- **WHEN** the project sets `[modules.board] enabled = true` and the local file
  sets `[modules.board] sqlite_path = "/tmp/board.db"`
- **THEN** both keys are present in the effective board table
- **AND** unrelated tables are unchanged

### Requirement: Paths keep their declaring origin

Every relative path MUST resolve against the directory of the file that
declared it; it MUST NOT be silently rebased to the process CWD. Relative paths
MAY contain `..` and MAY point at sibling directories; there is no sandbox
restriction on a project author's paths. Project `roots` MUST be an array
resolved against the project file directory; the first root is the project
home.

#### Scenario: local path resolution
- **WHEN** `keel.local.toml` sets `storage.sqlite_control = "./data/keel.db"`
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
is opened.

#### Scenario: unknown field in a local overlay
- **WHEN** `keel.local.toml` contains a key the schema does not know
- **THEN** startup fails naming the local file and key
- **AND** the merged document is not applied partially

#### Scenario: minimal local overlay
- **WHEN** `keel.local.toml` contains only changed keys and no `version`
- **THEN** it merges over the project file using the project version
- **AND** no startup bootstrap or generated file is required

### Requirement: Secrets are environment references

Secret-bearing fields MUST name an environment variable (`dsn_env`,
`token_env`, `*_env`). The merged document MUST NOT contain secret values.
Resolution MUST fail closed when a referenced variable is missing or empty, and
errors/logs MUST NOT include the value.

#### Scenario: missing secret
- **WHEN** a merged `postgres_dsn_env` references an unset variable
- **THEN** startup fails naming the variable
- **AND** no connection string is logged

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