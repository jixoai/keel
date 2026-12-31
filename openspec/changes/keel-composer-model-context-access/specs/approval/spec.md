# Approval delta (keel-composer-model-context-access)

## ADDED Requirements

### Requirement: Session access mode is a persisted session field

A session MUST carry an `accessMode` in the closed set `ask` (default) |
`auto` | `full`, exposed on `GET /v1/sessions/{id}` and written through
`PATCH /v1/sessions/{id}/access-mode` (`session.write`, session resource,
metadata action not refused by freeze, audited as `session.access_mode`). The
write MUST be human-only: an authenticated human principal (including the local
desktop administrator) is required; a bot or service key holding
`session.write` MUST be refused 403 `machine_principal_forbidden`, an
anonymous call 401, and an unwired authorization surface 503 `access_unwired`.
The audit write is fail-closed: a failed audit MUST roll the mode back and
answer 500 `audit_failed`. An unknown value MUST be refused with 400
`invalid_access_mode`.

#### Scenario: default and round-trip

- **WHEN** a session created before this change is read, or the PATCH body
  carries an unknown mode
- **THEN** the session reports `ask`; the unknown value is refused 400 and the
  stored mode is unchanged

### Requirement: Access mode ask and auto semantics

`ask` MUST send every guardian or destructive-tool confirmation to a human,
unchanged from before. `auto` MUST auto-allow non-destructive confirmations
(sandbox file `read`/`stat`/`lstat`/`readlink`/`readdir`) with an audit record
and MUST still ask a human for destructive ones (writes, host-exec guardian
commands, destructive MCP tools).

#### Scenario: ask asks the human

- **WHEN** the session mode is `ask` and a guardian or destructive MCP call is
  made
- **THEN** a durable human decision is opened as before

#### Scenario: auto allows non-destructive only

- **WHEN** the session mode is `auto`
- **THEN** a sandbox guardian file read/stat/readdir request is allowed and
  audited with the mode
- **AND** a write/remove/rename request, a host-exec guardian command and a
  destructive MCP tool still open a human decision

### Requirement: Access mode full auto-allows under hard policy denies

`full` MUST auto-allow guardian and destructive-MCP confirmations without a
human question, still subject to hard policy denies (deny rules are evaluated
before any guardian or approval is consulted) and still audited. The agent's
own `approve` tool questions MUST NOT be auto-answered by any mode.

#### Scenario: full allows without a human question

- **WHEN** the session mode is `full`
- **THEN** a host-exec guardian command or a destructive MCP tool is allowed
  without a decision row and the auto-allow is recorded as a completed allow in
  the approval provenance (actor `access_mode`, channel `mode`, status
  answered, option allow), visible through the session approvals API
- **AND** when the provenance seam is unwired or its write fails the action is
  refused (fail closed), never allowed unaudited

#### Scenario: a bot cannot lift its own gate

- **WHEN** a bot or service key holding `session.write` on the session calls
  the access-mode PATCH
- **THEN** the request is refused 403 `machine_principal_forbidden` and the
  stored mode is unchanged

#### Scenario: deny and agent questions unchanged

- **WHEN** a deny rule matches in `full` mode, or the agent calls `approve`
- **THEN** the deny still refuses and the `approve` question still waits for a
  human answer
