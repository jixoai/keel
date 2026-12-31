# Spec delta: builtin-skills (keel-builtin-skills)

## ADDED Requirements

### Requirement: Embedded built-in Keel manuals

The `keel` binary MUST embed eight self-contained Keel usage manuals (`keel-overview`,
`keel-cli`, `keel-settings`, `keel-models`, `keel-skills`, `keel-bots-teams`,
`keel-access-sandbox`, `keel-board-sessions`), materialize them read-only with
`source=builtin`, and expose every manual to every tenant without a manual install.
Each manual MUST use agentskills frontmatter and contain the six sections (what it is,
when to use, how to use, boundaries and forbidden, example commands, on failure).

#### Scenario: default assembly lists every built-in manual

- **WHEN** a default servicehost assembly boots and the system prompt is read
- **THEN** the `<skills>` index contains all eight `<name>` entries with
  `<source>builtin</source>`

#### Scenario: skills tool views a built-in without installation

- **WHEN** the model calls `skills {action:"view", name:"keel-settings"}`
- **THEN** the tool returns the full manual body and `source:"builtin"`

#### Scenario: tenant skills switch removes built-ins

- **WHEN** a tenant document sets `skills.enabled=false`
- **THEN** built-ins are absent from the system prompt index and `skills ls`

### Requirement: Discovery precedence and source attribution

Built-ins MUST be the lowest-priority discovery root: configured roots and tenant skills
with the same name MUST override them without collision warnings, duplicates or errors;
`disable-model-invocation` semantics MUST stay unchanged. Prompt, `skills ls`/`view`,
settings and CLI MUST attribute the built-in source distinctly.

#### Scenario: configured root shadows a built-in without warning

- **WHEN** a configured skill root contains `keel-overview`
- **THEN** discovery lists `keel-overview` once from the configured root, using the root
  path and no builtin source, and emits no warning

#### Scenario: tenant skill shadows a built-in

- **WHEN** a tenant installs a skill named `keel-overview`
- **THEN** `GET /v1/settings/skills/keel-overview` and `skills view` return the tenant
  body instead of the built-in, and removing the tenant skill restores the built-in

#### Scenario: source is visible on every surface

- **WHEN** built-in records are read in the prompt, `skills ls`, settings list or
  `keel skills list`
- **THEN** each built-in is marked `source=builtin` / `trust=builtin` with logical path
  `builtin/<name>`

### Requirement: Built-in library records are read-only

Built-in manuals MUST appear in the tenant skill list as read-only records and MUST NOT be
updated, pinned, unpinned, removed or bundled directly; those operations MUST refuse with
`builtin_read_only` (HTTP 409). A tenant skill with the same name is a normal tenant
record, is writable, and shadows the built-in until removed.

#### Scenario: direct write to a built-in is refused

- **WHEN** a caller posts update/pin/unpin or DELETE for `keel-overview`
- **THEN** the server answers 409 `builtin_read_only` and the built-in record is unchanged

#### Scenario: tenant override is writable

- **WHEN** a tenant installs its own `keel-overview`
- **THEN** update, pin and unpin operate on the tenant record, and DELETE restores the
  built-in fallback

### Requirement: OwnerBot discovers built-in skills and can self-configure

The default `keel serve`/`keel start` assembly MUST index built-in manuals for the Owner
Bot, and the Owner Bot role instruction MUST direct loading `keel-overview` first, then
the task-specific manual, and changing its own configuration through
`owner update_bot botId=owner`. A scripted-model OwnerBot turn MUST be able to list and
view built-ins, update its own default model and instruction, and have the next session
use the updated model and instruction without a restart.

#### Scenario: fresh install OwnerBot prompt includes built-in index

- **WHEN** the real lite `keel serve` project boots with the default local admin
- **THEN** the seeded Owner Bot Harness includes the `skills` and `owner` tools, and its
  instruction names the built-in manuals

#### Scenario: OwnerBot changes its own configuration from the manual

- **WHEN** a scripted model calls `skills ls`, `skills view keel-settings`,
  `owner update_bot botId=owner` (new provider/model and instruction), then
  `owner list_bots`
- **THEN** each tool result succeeds, the stored Bot row carries the new default model and
  instruction, and the next session's model request uses them

### Requirement: Manual truth is gated against live registries

Manuals MUST be checked by automated gates so every referenced CLI command resolves to a
real command grammar, every `/v1` route and HTTP method exists in the server route tables,
every backticked permission token exists in the permission registry, and every tool or
owner action example belongs to its closed action set. Any unknown reference MUST fail the
gate.

#### Scenario: drift in a route or command fails the gate

- **WHEN** a manual references an unknown `/v1` route, CLI command or action
- **THEN** the consistency or CLI grammar test fails and names the unknown token
