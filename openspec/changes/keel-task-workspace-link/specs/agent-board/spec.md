# agent-board

## ADDED Requirements

### Requirement: Keel-owned workspace augmentation on board tasks

Keel's board task JSON augmentation MUST add
`workspace:{sandboxId,sessionId,channel,mountPath,mode,state,selectedFile?}` when
the caller can read a `ready` task-workspace association. It MUST NOT include
`hostPath`, modify the external board module/schema/events, or rewrite SSE. A
task without a visible ready association MUST keep its existing shape, including
`archived` and `moves`.

#### Scenario: visible bound task gains workspace metadata

- **WHEN** a caller who can read the task workspace fetches a board task with a ready association as JSON
- **THEN** the task includes `workspace.sandboxId`, `sessionId`, `channel`, `mountPath`, `mode`, `state` and optional `selectedFile`
- **AND** the response does not include `hostPath`

#### Scenario: unbound task keeps the old shape

- **WHEN** a board task has no task-workspace association
- **THEN** its JSON contains no `workspace` field
- **AND** its existing `archived`, `moves` and task fields are unchanged

#### Scenario: unreadable association is omitted

- **WHEN** the caller can read the board task but not its task-workspace association
- **THEN** the `workspace` field is omitted
- **AND** the board response does not reveal the association's existence

#### Scenario: board protocol and SSE stay untouched

- **WHEN** the augmentation is enabled
- **THEN** no board module schema, event kind or SSE payload is modified
- **AND** SSE output for the same board event is byte-identical to the pre-change output
