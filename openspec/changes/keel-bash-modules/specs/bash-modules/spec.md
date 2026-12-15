# Spec delta: bash-modules (keel-bash-modules)

## ADDED Requirements

### Requirement: The module table is closed

`internal/modulecli` MUST dispatch from one closed table of (module, verb)
pairs. Slice 1a MUST register exactly `sandbox list` and `sandbox show`.
Project and board verbs MUST NOT exist until their slices register them. An
unregistered module or verb MUST be a usage error (exit 2) before any transport
request, MUST NOT be looked up dynamically, and MUST NOT fall back to another
verb.

#### Scenario: unknown verb

- **WHEN** a caller runs `keel sandbox update` before the write slice registers it
- **THEN** the process exits 2 and no HTTP request is made
- **AND** the message lists the registered verbs (`list`, `show`)

#### Scenario: project and board are absent

- **WHEN** a caller invokes a project or board verb in slice 1a
- **THEN** the process exits 2 and the refusal says the module is not registered on this host

### Requirement: Legacy write verbs are not table verbs

The live `sandbox create|delete|grant|revoke` client paths MUST stay outside
the module table until their slices migrate them. They MUST NOT be counted as
registered verbs, and the table's unknown-verb message MUST list only `list`
and `show` in slice 1a.

#### Scenario: legacy writes are outside the table

- **WHEN** the module table is inspected in slice 1a
- **THEN** it contains only `sandbox list` and `sandbox show`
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

The CLI MUST NOT translate one layer's code into another's: an accessgate
refusal stays `forbidden`, a missing sandbox stays `sandbox_not_found`. In
human mode the error MUST stay on stderr as `keel: <message>` plus
`required permission: <key>` when the refusal named one.

#### Scenario: layer vocabulary is preserved

- **WHEN** the accessgate refuses with `403 forbidden` and `requiredKey`
- **THEN** the error document carries `code:"forbidden"` and the same `requiredKey`
- **AND** a missing sandbox keeps `code:"sandbox_not_found"`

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
