# lite-profile delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: The lite profile is a full project runtime

The SQLite-backed profile (formerly called lite) MUST select the full product surface through the layered config: HTTP/SSE, core sessions/events/checkpoints/files/blobs/runs, kernel SQLite log/leases/run pins, placement admission/promotion, identity (accounts, bots, roles, profiles, grants, quota, API keys), board and superagent. Each enabled module MUST open the namespace selected by its mount binding. This profile is the default for `keel start`, and SQLite is the only engine: `engine = "postgres"` is rejected at config validation with the typed `storageengine.ErrUnknownEngine` error naming `sqlite` as the only engine. No external database mount exists.

#### Scenario: full lite project
- **WHEN** a project config enables core, identity, placement, board and superagent with SQLite namespaces
- **THEN** the project serves all five modules
- **AND** no module shares another module's storage namespace

#### Scenario: disabled module
- **WHEN** board is disabled
- **THEN** no board module is assembled and no board namespace is opened
- **AND** readiness does not claim board availability

#### Scenario: PostgreSQL core mount
- **WHEN** the project's `core_mount` is an `engine = "postgres"` mount
- **THEN** config validation fails with a typed `storageengine.ErrUnknownEngine` error before any file is opened
- **AND** the error names `sqlite` as the only supported engine
