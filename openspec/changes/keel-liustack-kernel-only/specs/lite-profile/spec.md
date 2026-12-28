# lite-profile delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: The lite profile is a full project runtime

The SQLite-backed profile (formerly called lite) MUST select the full product surface through
the layered config: HTTP/SSE, core sessions/events/checkpoints/files/blobs/runs, kernel SQLite
log/leases/run pins, placement admission/promotion, identity (accounts, bots, roles, profiles,
grants, quota, API keys), board and superagent. Each enabled module MUST open the namespace
selected by its mount binding. The project MUST NOT start a PostgreSQL process or require a
PostgreSQL DSN. This profile is the default for `keel start`, and the core mount MUST be SQLite:
a `core_mount` naming a PostgreSQL mount is rejected at config validation with the typed
`storageengine.ErrPostgresCoreMount` error. PostgreSQL remains an external mount provider for
board/superagent/plugins namespaces only.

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
- **THEN** config validation fails with a typed `storage.core_mount` error before any
  connection or SQLite file is opened
- **AND** board/superagent may still bind to an external PostgreSQL mount when core is SQLite
