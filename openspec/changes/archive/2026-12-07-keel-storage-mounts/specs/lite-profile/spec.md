# Spec delta: lite-profile（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: The lite profile is a full project runtime

The SQLite-backed profile (formerly called lite) MUST select the full product surface through
the layered config: HTTP/SSE, core sessions/events/checkpoints/files/blobs/runs, kernel SQLite
log/leases/run pins, placement admission/promotion, identity (accounts, bots, roles, profiles,
grants, quota, API keys), board and superagent. Each enabled module MUST open the namespace
selected by its mount binding. The project MUST NOT start a PostgreSQL process or require a
PostgreSQL DSN. This profile is the default for `keel start`; a deployment MAY instead bind the
core mount to PostgreSQL.

#### Scenario: full lite project
- **WHEN** a project config enables core, identity, placement, board and
  superagent with SQLite namespaces
- **THEN** the project serves all five modules without PostgreSQL
- **AND** no module shares another module's storage namespace

#### Scenario: disabled module
- **WHEN** board is disabled
- **THEN** no board module is assembled and no board namespace is opened
- **AND** readiness does not claim board availability

#### Scenario: PostgreSQL core mount
- **WHEN** the project's `core_mount` is a PostgreSQL mount
- **THEN** the same product surface is served on PostgreSQL
- **AND** board/superagent may still bind to SQLite mounts independently

### Requirement: Lite projects run under serve or daemon

`keel serve --project` MUST run one project. `keel daemon` MUST host multiple
projects with independent configs, core mounts, listeners and module graphs. A
project with `isolate = true` MUST run in a supervised child process; an
in-process project failure MUST NOT stop other projects.

#### Scenario: two lite projects
- **WHEN** the daemon hosts two in-process projects
- **THEN** each has its own core mount, listener and readiness
- **AND** a failure in one does not stop the other

#### Scenario: isolated lite project
- **WHEN** a project sets `isolate = true`
- **THEN** its runtime is a supervised OS process
- **AND** a crash is contained and restarted per policy

### Requirement: Lite readiness is per project and storage-aware

Readiness MUST become successful only after the project's core mount and catalog are valid,
the namespaces required by enabled modules and their bindings are open, and the listener is
ready. It MUST NOT wait for optional MCP/skill discovery. An enabled module with a missing
namespace or capability MUST fail that project's startup; a disabled module's namespace MUST
NOT be opened.

#### Scenario: missing namespace
- **WHEN** superagent is enabled but its bound storage namespace cannot open
- **THEN** the project fails startup with a typed error naming superagent and the mount
- **AND** the daemon keeps other projects running

#### Scenario: disabled namespace
- **WHEN** superagent is disabled but its binding names a broken mount
- **THEN** startup succeeds without opening that mount
- **AND** a warning names the stale binding

### Requirement: Lite acceptance covers durability and isolation

The SQLite acceptance MUST cover session creation, event append, identity login,
board task, superagent domain operation, SSE wake, kernel restart durability and
cross-tenant isolation. It MUST run against the config-selected project artifact
and the database-enforced tenant guard, not an internal constructor.

#### Scenario: end-to-end restart
- **WHEN** the acceptance test writes core/identity/board/superagent state and
  restarts the kernel
- **THEN** every artifact is readable after restart
- **AND** a second tenant cannot read the first tenant's rows
- **AND** a process plugin keeps running if configured

## REMOVED Requirements

### Requirement: Lite release artifacts match the selected graph

**Reason**: There is no separate lite artifact; every release is a single `keel` binary that links SQLite and the board/superagent storage implementations unconditionally.

**Migration**: Remove `keel_lite`/`keel_board_sqlite` build tags and the lite/full/default build matrix. Build `./cmd/keel` once per platform; module enablement is runtime configuration, not a build-time variant.
