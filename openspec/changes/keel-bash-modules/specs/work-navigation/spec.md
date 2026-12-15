# Spec delta: work-navigation (keel-bash-modules)

## ADDED Requirements

### Requirement: The project read surface is list, detail, members and sessions

`keel project list`, `keel project show`, `keel project member list` and
`keel project session list` MUST be the operator read surface. `list` MUST hide
archived projects unless `--include-archived`; `show` MUST read one composed
detail document; member/session lists MUST read their project routes directly.
Every list MUST accept `--ids` (one id per line) and `--json`.

#### Scenario: archived projects are opt-in

- **WHEN** a project is archived
- **THEN** `keel project list` omits it and `keel project list --include-archived` includes it
- **AND** `keel project show <id>` still answers the archived project

#### Scenario: selectors are pipe-shaped

- **WHEN** a caller runs `keel project list --ids` or `keel project member list <id> --ids`
- **THEN** stdout is one id per line with no header and no JSON wrapper

### Requirement: The project detail board section reports state, not existence

The detail's `board` section MUST report `enabled`, `mapped`, `channelPrefix`,
`channelExists` and `channelStatus`, and MUST NOT assert existence it did not
verify. `channelExists` MAY be a boolean only for a `board.manage` holder with
a stored mapping.

#### Scenario: a manager cannot make the route invent an answer

- **WHEN** the caller holds `board.manage` but no mapping is stored
- **THEN** `channelExists` remains `null`
- **AND** the route makes no board call

### Requirement: A disabled or unmapped project board is an explicit state

A disabled board module MUST be `enabled:false` with `channelStatus` of
`board_disabled` and no board call. An enabled project with no mapping MUST be
`mapped:false`, `channelPrefix:""`, `channelStatus:"unmapped"` and
`channelExists:null`.

#### Scenario: no mapping means unmapped, not missing channel

- **WHEN** the board module is enabled and the project has no stored channel prefix
- **THEN** the section reports `mapped:false` and `channelStatus:"unmapped"`
- **AND** `channelExists` is `null`

#### Scenario: the module switch wins

- **WHEN** the board module is disabled for the tenant
- **THEN** the section reports `board_disabled` regardless of the caller's grants
