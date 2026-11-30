# lite-profile Specification

## ADDED Requirements

### Requirement: The lite profile is a full config-selected module graph

The lite profile MUST be selected by `keel.toml` and MUST include the full
product surface: HTTP/SSE, store, kernel session log/leases/run pins, placement
admission/promotion, identity (accounts, bots, roles, profiles, grants, quota,
API keys), board and superagent. Superagent domain tables MUST use the control
database, matching the existing `superagentstore` contract. MCP MUST be optional
and MUST NOT be part of the lite acceptance claim. A module that is disabled
MUST not be assembled and MUST open no storage; a module that is enabled but
unavailable MUST fail startup. The profile MUST NOT start a PostgreSQL process
or require a PostgreSQL DSN.

#### Scenario: full lite graph boots without PostgreSQL
- **WHEN** `keel serve --config keel.toml` runs with SQLite and all lite
  modules enabled
- **THEN** the process serves sessions, identity, board and superagent without
  any PostgreSQL process or DSN
- **AND** an unset PostgreSQL environment value is not required

#### Scenario: disabled module is absent
- **WHEN** the config disables the board module
- **THEN** no board module is assembled and no board storage is opened
- **AND** no board tool is registered; an existing HTTP path may answer a
  typed disabled response

#### Scenario: enabled module unavailable in the artifact
- **WHEN** the config enables a module whose SQLite implementation was not
  compiled into the binary
- **THEN** startup fails with a typed error naming the module
- **AND** the process does not fall back to PostgreSQL

### Requirement: SQLite profile semantics are truthful

The lite profile MUST declare and enforce single-process semantics. It MUST
NOT claim database-level LISTEN/NOTIFY, cross-process leases or multi-process
write coordination. The superagent writer guard MUST be an injected
process-local lease on SQLite, while PostgreSQL keeps its cross-process
advisory lock. Session wakeups MUST use the in-process commit bus after a
committed event, not a fixed-interval database poll. Tenant writes and
control-file writes MUST be serialized through their per-file write
coordinators; the control file is one queue shared by superagent and
board-sync rows. Readiness MUST NOT depend on an external wakeup service. A
second process opening the same SQLite files MUST be refused where detectable
or documented as unsupported; it MUST NOT be presented as a supported
deployment.

#### Scenario: committed event wakes SSE without polling delay
- **WHEN** an event is committed for a session with an open SSE stream
- **THEN** the stream is woken from the in-process bus immediately after the
  commit
- **AND** the 30-second fallback scan is not the primary delivery path

#### Scenario: concurrent tenant writers
- **WHEN** multiple requests write the same tenant concurrently
- **THEN** their writes queue in the tenant's coordinator in arrival order
- **AND** a canceled queued writer returns its context error and opens no
  transaction

#### Scenario: process-local superagent lease
- **WHEN** the SQLite profile assembles the superagent module
- **THEN** the writer guard serializes within the process
- **AND** the storage handle still reports `CrossProcessLeases=false`

#### Scenario: cross-process claim
- **WHEN** a caller asks the SQLite profile for a cross-process lease or
  database notification capability
- **THEN** the capability is false and the operation fails with
  `ErrUnsupported`
- **AND** no lease or notification is simulated via polling

### Requirement: Board and core keep separate databases

The board module MUST keep its own SQLite database file and adapter. Board
tables MUST NOT be written into the Keel control/tenant files, and no
transaction may span the board file and a core file. Board identity, blob and
sync dependencies that live in Keel MUST resolve through the contract and fail
closed when the capability is absent.

#### Scenario: board task survives restart
- **WHEN** a board task is created on the lite profile and the process restarts
- **THEN** the task is still readable from the board database
- **AND** core session/identity rows are unchanged by the board write

#### Scenario: cross-file atomicity request
- **WHEN** code attempts to commit a board write and a core write in one
  transaction
- **THEN** the attempt is rejected by construction
- **AND** each database commits independently

### Requirement: Lite readiness is control-schema-only

Readiness MUST become successful after the control schema is valid and the HTTP
listener is ready. It MUST NOT wait for tenant files, MCP discovery, skill
discovery or plugin discovery. An enabled module that fails assembly MUST fail
startup with a typed error rather than leave a partially ready process.

#### Scenario: readiness with MCP unavailable
- **WHEN** MCP is configured but slow or unavailable, or is not configured
- **THEN** the lite process still becomes ready for core/identity/board/
  superagent
- **AND** MCP-dependent actions report their own failure

#### Scenario: tenant file missing
- **WHEN** control readiness passes and an initialized tenant file is missing
- **THEN** that tenant's operation fails closed
- **AND** readiness does not fabricate an empty tenant

### Requirement: Lite acceptance covers durability and isolation

The lite profile MUST pass an end-to-end acceptance test covering session
creation, event append, identity login, board task, superagent domain
operation, SSE wakeup, restart durability and cross-tenant isolation. The test
MUST run against the config-selected artifact, not an internal constructor
only. Full PostgreSQL regression MUST remain green for the same module surface.

#### Scenario: end-to-end lite smoke
- **WHEN** the acceptance test creates a session and identity, writes a board
  task and a superagent operation, then restarts on the same files
- **THEN** every artifact is readable after restart
- **AND** a second tenant cannot read the first tenant's rows

#### Scenario: PostgreSQL regression
- **WHEN** the same module surface runs on PostgreSQL
- **THEN** the existing PostgreSQL suites pass
- **AND** no lite-only branch changes PostgreSQL semantics

### Requirement: Release artifacts match the selected graph

A full lite binary MUST combine the SQLite core and board SQLite build tags.
The build MUST fail rather than silently omit an enabled module's
implementation. The default PostgreSQL binary MAY remain untagged and MUST NOT
link the SQLite driver. Release notes MUST state which artifact is the lite
profile and MUST NOT claim lite support before the acceptance test is green.

#### Scenario: tagged full lite build
- **WHEN** the release build composes the SQLite core and board SQLite tags
- **THEN** `keel serve --config keel.toml` can enable all lite modules
- **AND** the binary size budget is recorded

#### Scenario: default binary
- **WHEN** the default PostgreSQL binary is built without SQLite tags
- **THEN** it does not link the SQLite driver
- **AND** selecting SQLite in `keel.toml` fails with a typed unavailable-module
  error
