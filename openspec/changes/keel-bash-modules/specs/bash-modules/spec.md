# Spec delta: bash-modules (keel-bash-modules)

## ADDED Requirements

### Requirement: The module table is closed

`internal/modulecli` MUST dispatch from one closed table of (module, verb)
pairs whose slice-1a rows are `sandbox list|show`, `project list|show|member
list|session list` and `board status|channels|tasks|task|messages`. No write
or later-slice composition verb MAY exist. An unregistered module or verb MUST
be a usage error (exit 2) before any transport request, MUST NOT be looked up
dynamically, and MUST NOT fall back to another verb.

#### Scenario: unknown verb

- **WHEN** a caller runs `keel board post` before the write slice registers it
- **THEN** the process exits 2 and no HTTP request is made
- **AND** the message lists the module's registered verbs

#### Scenario: an unregistered module is named as such

- **WHEN** a caller invokes a module the host does not register
- **THEN** the process exits 2 and the refusal says the module is not registered on this host

### Requirement: Legacy write verbs are not table verbs

The live `sandbox create|delete|grant|revoke`, project write and board write
client paths MUST stay outside the module table until their slices migrate
them. They MUST NOT be counted as registered verbs, and each module's
unknown-verb message MUST list only the read verbs it registered.

#### Scenario: legacy writes are outside the table

- **WHEN** the module table is inspected in slice 1a
- **THEN** it contains only the read verbs listed above
- **AND** the live legacy `create|delete|grant|revoke` commands are not table verbs

### Requirement: Success output is one JSON document

A `--json` command MUST write exactly one JSON document to stdout, newline
terminated, with no logs or progress. A list is `{"<plural>":[...]}` and a
single resource is `{"<singular>":{...}}`. Human mode MUST render a stable
tabwriter table for a list and key/value lines for one resource, without
color when stdout is not a TTY or `NO_COLOR` is set.

#### Scenario: one document, not two

- **WHEN** a `--json` command succeeds
- **THEN** stdout decodes as exactly one JSON document and stderr is empty

#### Scenario: human output is stable

- **WHEN** the same rows are listed twice in human mode
- **THEN** the table header and column order are byte-identical

### Requirement: Failure output is one error document

With `--json`, a failure MUST leave stdout empty and write exactly one
`{"error":{...}}` document to stderr. The document MUST carry only the fields
the owning layer supplied: `code`, `message`, `hint`, `requiredKey`, `reason`,
`scope`, `fields`, `retryable`.

#### Scenario: failed JSON has an empty stdout

- **WHEN** a `--json` command fails
- **THEN** stdout is empty and stderr decodes as exactly one error document

#### Scenario: absent fields are omitted

- **WHEN** a handler refuses without a hint or retryable fact
- **THEN** the document omits those fields instead of inventing a value

### Requirement: Error codes are never relabelled

The CLI MUST NOT translate one layer's code into another's: `forbidden` stays
`forbidden`, `sandbox_not_found` stays itself, and `board_disabled` is not
relabelled. It MUST decode both the flat accessgate body and the nested board
body `{"error":{"code","message","hint"}}` unchanged. Human mode MUST keep the
error on stderr as `keel: <message>` plus `required permission: <key>` when the
refusal named one.

#### Scenario: layer vocabulary is preserved

- **WHEN** the accessgate refuses with `403 forbidden` and `requiredKey`
- **THEN** the error document carries `code:"forbidden"` and the same `requiredKey`
- **AND** a missing sandbox keeps `code:"sandbox_not_found"`

#### Scenario: the nested board envelope keeps its code

- **WHEN** the board answers 404 with `{"error":{"code":"message_not_found","message":"...","hint":"..."}}`
- **THEN** the error document carries `code:"message_not_found"` and the board's `hint`
- **AND** the CLI does not rewrite it to `not_found` or `forbidden`

### Requirement: Exit codes are bounded to 0/1/2/3

Every read command MUST use only: 0 success, 1 refused or failed, 2 usage or
argument error before any request, 3 pending human/owner approval. Exit codes
125/126/127 MUST remain reserved for `sandbox run` (slice 3) and MUST NOT be
produced by any other verb; a handler that tries to return one MUST be
normalized to 1.

#### Scenario: no reserved leak

- **WHEN** a non-run command maps a failure
- **THEN** the process exits 0, 1, 2 or 3 only

### Requirement: Composition selectors are exclusive and header-free

Every list command MUST accept `--ids` (one id per line) and, for address-keyed
lists, `--addresses` (one sandbox address per line). Both MUST be mutually
exclusive with `--json` and with each other; a violation MUST be a usage error
(exit 2) before any request. Selector output MUST contain one token per line,
no header and no JSON wrapper, so a shell pipe works without `jq`.

#### Scenario: selector exclusivity

- **WHEN** a caller passes `--json --addresses` or `--ids --addresses`
- **THEN** the process exits 2, writes nothing to stdout and makes no request

#### Scenario: pipe shape

- **WHEN** a caller runs `keel sandbox list --addresses`
- **THEN** stdout is one address per line with no header

### Requirement: Project detail is one included document

`GET /v1/projects/{id}?include=` MUST answer one document with the project and
exactly the named sections from the closed vocabulary `members`, `sessions`,
`sandboxes`, `board`. An unknown or empty token MUST be a 400
`invalid_request` with field `include`/`invalid_include` before any section is
read. A request without `include` MUST keep the historical document (`project`,
`members`, `sessions`, `bots`); an included array section MUST be `[]` when
empty.

#### Scenario: the sections are the requested ones

- **WHEN** a caller requests `?include=members,sessions,sandboxes,board`
- **THEN** the document carries those five keys and no `bots` projection
- **AND** `?include=sandboxes` carries `project` and `sandboxes` only

#### Scenario: the vocabulary is closed before any read

- **WHEN** a caller requests `?include=members,bogus`
- **THEN** the server answers 400 `invalid_request` with `invalid_include`

### Requirement: An included board section is a state

An included `board` section MUST report `enabled`, `mapped`, `channelPrefix`,
`channelExists` and `channelStatus`, and MUST never be a failed section. A
disabled module MUST be `enabled:false` with `channelStatus:"board_disabled"`.
An enabled project with no mapping MUST be `mapped:false`,
`channelPrefix:""`, `channelStatus:"unmapped"`. `channelExists` MUST stay
`null` unless a stored mapping was verified for a `board.manage` holder; no
filtered list may be used to assert existence.

#### Scenario: a disabled board is a state

- **WHEN** the board module is off and the caller includes `board`
- **THEN** the document still answers 200 with `board.enabled=false`
- **AND** `channelStatus` is `board_disabled` and `channelExists` is `null`

#### Scenario: no mapping means unmapped

- **WHEN** the module is enabled and the project stores no channel prefix
- **THEN** `mapped:false`, `channelPrefix:""` and `channelStatus:"unmapped"`
- **AND** `channelExists` is `null`, even for a `board.manage` holder

### Requirement: project show never renders a half document

`keel project show` MUST request all four sections and MUST fail as a whole
with the failing section's own code when any included section is refused; it
MUST NOT print the sections that succeeded. A disabled board is not a section
failure.

#### Scenario: a refused section fails the command

- **WHEN** the members section is answered but the sessions section is refused with `forbidden`
- **THEN** the command exits 1 with `code:"forbidden"` and the same `requiredKey`
- **AND** stdout carries no project document

#### Scenario: a disabled board is not a failure

- **WHEN** the board module is off and the other sections succeed
- **THEN** the command exits 0 and prints the board state in the document

### Requirement: Board status composes only carried facts

`keel board status` MUST read `GET /v1/board` and `/v1/board/me` and MUST call
`/v1/board/sync/status` only when `can.board.manage` and `syncConfigured` both
hold. It MUST report `enabled`, `version`, `syncConfigured`, `can.board`,
`syncEnabled` and `syncStatus`. Without the role, `syncEnabled` MUST be `null`
and `syncStatus` `not_authorized`; without sync configured it MUST be
`not_configured` and no sync request is made. Status MUST NOT report a head or
a channel count.

#### Scenario: a read-only caller gets no sync facts

- **WHEN** `can.board.manage` is false
- **THEN** `syncEnabled` is `null` and `syncStatus` is `not_authorized`
- **AND** no request is made to `/v1/board/sync/status`

#### Scenario: a manager sees the sync facts

- **WHEN** `can.board.manage` is true and `syncConfigured` is true
- **THEN** `syncEnabled` is the boolean from the sync status route
- **AND** `syncStatus` is `ok`

#### Scenario: sync is not configured

- **WHEN** discovery reports `syncConfigured:false`
- **THEN** `syncStatus` is `not_configured` and no sync request is made

### Requirement: Board reads are a pass-through subset

`keel board channels|tasks|task|messages` MUST pass the board's documents
through without a second schema: tasks are the board's `ThreadSummary` wrapped
as `{"tasks":[...],"cursor":"..."}`, a thread is the root plus replies, and
ids, paths and cursors MUST NOT be re-encoded. `--channel` MUST be passed
through unchanged (bare is exact, trailing `/` is the subtree) and the CLI MUST
NOT add or remove a slash. `--ids` MUST print one id per line.

#### Scenario: exact and subtree are the caller's choice

- **WHEN** the caller passes `--channel acme`
- **THEN** the request carries `channel=acme`
- **AND** `--channel acme/` carries `channel=acme%2F`

#### Scenario: the cursor returns unchanged

- **WHEN** the board answers `{"tasks":[...],"cursor":"c2"}`
- **THEN** the CLI prints `cursor:"c2"` and `--ids` prints only the task ids

### Requirement: Board read states are preserved

On a disabled deployment every board read MUST exit 1 with `board_disabled`.
`keel board task` MUST never answer 403: an unknown id or unreadable channel is
the board's `404 message_not_found`. `keel board messages` MUST keep the list
vocabulary: an unknown child under a readable ancestor is `200` with
`messages:[]`, no readable ancestor is `404 not_found`, and `403 forbidden`
appears only when the key is absent but a relation is held.

#### Scenario: a disabled board is not an empty board

- **WHEN** any board read runs against a disabled deployment
- **THEN** the command exits 1 with `code:"board_disabled"`
- **AND** it does not print an empty page that looks like a working board

#### Scenario: a thread denial is the board's 404

- **WHEN** `keel board task` names an unknown or unreadable thread
- **THEN** the command exits 1 with `code:"message_not_found"` and never 403

#### Scenario: the message list distinguishes unknown from forbidden

- **WHEN** the channel is an unknown child of a readable ancestor
- **THEN** the command exits 0 with `messages:[]`
- **AND** without a readable ancestor the board's `404 not_found` is preserved
- **AND** `403 forbidden` appears only when a relation is held
