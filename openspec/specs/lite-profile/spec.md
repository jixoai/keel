# lite-profile Specification

## Purpose

Defines the SQLite-backed project runtime (the default product graph): the same product module surface as PostgreSQL, one process, per-module namespaces, and no silent fallback or PostgreSQL requirement.

## Requirements

### Requirement: The lite profile is a full project runtime

A lite project MUST select the full product surface through the layered config:
HTTP/SSE, core sessions/events/checkpoints/files/blobs/runs, kernel SQLite
log/leases/run pins, placement admission/promotion, identity (accounts, bots,
roles, profiles, grants, quota, API keys), board and superagent. Each module MUST
open its own storage namespace. The project MUST NOT start a PostgreSQL process
or require a PostgreSQL DSN.

#### Scenario: full lite project
- **WHEN** a project config enables core, identity, placement, board and
  superagent with SQLite namespaces
- **THEN** the project serves all five modules without PostgreSQL
- **AND** no module shares another module's storage namespace

#### Scenario: disabled module
- **WHEN** board is disabled
- **THEN** no board module is assembled and no board namespace is opened
- **AND** readiness does not claim board availability

### Requirement: Lite projects run under serve or daemon

`keel serve --project` MUST run one lite project. `keel daemon` MUST host
multiple lite projects with independent configs, stores, listeners and module
graphs. A project with `isolate = true` MUST run in a supervised child process;
an in-process project failure MUST NOT stop other projects.

#### Scenario: two lite projects
- **WHEN** the daemon hosts two in-process lite projects
- **THEN** each has its own store, listener and readiness
- **AND** a failure in one does not stop the other

#### Scenario: isolated lite project
- **WHEN** a project sets `isolate = true`
- **THEN** its runtime is a supervised OS process
- **AND** a crash is contained and restarted per policy

### Requirement: Lite readiness is per project and storage-aware

Readiness MUST become successful only after the project's core catalog is valid,
its required module namespaces are open, and the listener is ready. It MUST NOT
wait for optional MCP/skill discovery. An enabled module with a missing
namespace or capability MUST fail that project's startup.

#### Scenario: missing namespace
- **WHEN** superagent is enabled but its storage namespace cannot open
- **THEN** the project fails startup with a typed error naming superagent
- **AND** the daemon keeps other projects running

### Requirement: Lite acceptance covers durability and isolation

The lite acceptance MUST cover session creation, event append, identity login,
board task, superagent domain operation, SSE wake, kernel restart durability and
cross-tenant isolation. It MUST run against the config-selected project artifact
and the database-enforced tenant guard, not an internal constructor.

#### Scenario: end-to-end restart
- **WHEN** the acceptance test writes core/identity/board/superagent state and
  restarts the kernel
- **THEN** every artifact is readable after restart
- **AND** a second tenant cannot read the first tenant's rows
- **AND** a process plugin keeps running if configured

### Requirement: Lite release artifacts match the selected graph

A full lite binary MUST compose the core SQLite and board SQLite
implementations and the superagent storage plugin. The build MUST fail rather
than silently omit an enabled module. The default PostgreSQL binary MAY omit
SQLite and MUST NOT link it. Release notes MUST identify the lite artifact and
MUST NOT claim lite/hot-restart support before the gates are green.

#### Scenario: tagged lite build
- **WHEN** the lite artifact is built with the required static plugins
- **THEN** a SQLite project can enable all lite modules
- **AND** the binary size and RSS are recorded

#### Scenario: default binary
- **WHEN** the default PostgreSQL binary is built without SQLite plugins
- **THEN** it does not link the SQLite driver
- **AND** selecting SQLite fails with a typed unavailable-plugin error