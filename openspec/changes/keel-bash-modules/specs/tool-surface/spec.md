# Spec delta: tool-surface (keel-bash-modules)

## ADDED Requirements

### Requirement: Slice-1a module reads do not change the model tool surface

The read-only operator CLI added by this change MUST remain outside the
model-visible tool surface. The eleven builtin tool names MUST be unchanged; no
`project`, `board` or module-CLI tool MAY be registered; the aggregate
`sandbox` tool's actions and reference MUST NOT change in slice 1a. The
injected `keel` command inside agent `bash` is slice 1b and MUST NOT be claimed
by slice 1a.

#### Scenario: tool manifest is unchanged

- **WHEN** the tool-surface assertion runs after slice 1a
- **THEN** the builtin set is exactly the eleven names, with no module CLI tool added

#### Scenario: operator CLI is HTTP-only

- **WHEN** `keel sandbox list|show` runs
- **THEN** it reaches the server over `GET /v1/device-sandboxes...` and no model tool is involved
