# task-workspace

## Purpose

Define the tenant-scoped link between a board task and a writable host workspace:
one idempotent orchestration call provisions the OwnerBot session, workspace
sandbox, grant, selection, dedicated channel and root task; the association is
durable, readable, permission-checked and cleaned only at irreversible terminal
task states.

## ADDED Requirements

### Requirement: Idempotent task-workspace orchestration

Keel MUST expose `POST /v1/task-workspaces` with a required `Idempotency-Key` and
body `{text, workspace:{hostPath, denyPaths?, allowPaths?}}`; unknown fields MUST
be rejected. It MUST create or resume an OwnerBot session, workspace sandbox,
grant, selection, channel and root task, returning `{taskId, channel, sessionId,
sandboxId, workspace, state, replayed}`. New returns `201`; replay returns `200`
with `replayed:true`. Host content MUST NOT be copied, moved or deleted.

#### Scenario: one call returns the complete binding

- **WHEN** an authorized caller posts a valid absolute host directory and text with a new `Idempotency-Key`
- **THEN** the response is `201` with a non-empty `taskId`, `channel`, `sessionId`, `sandboxId`, `workspace.mountPath:"/workspace"` and `state:"ready"`
- **AND** the board contains a root task in that channel tied to the returned session and sandbox

#### Scenario: replay returns the original binding

- **WHEN** the same caller repeats the request with the same key and canonical host path
- **THEN** the response is `200`, `replayed:true`, and the same task/channel/session/sandbox identifiers
- **AND** no second channel, task, session or sandbox is created

#### Scenario: missing key is refused before side effects

- **WHEN** the request has no `Idempotency-Key`
- **THEN** it fails with `400 task_workspace_idempotency_required`
- **AND** no session, sandbox, channel or task is created

### Requirement: Convergence without cross-store transactions

Board and Keel stores MUST NOT be assumed to share a transaction. A tenant
request row MUST key `Idempotency-Key` to a digest of tenant, caller, text,
channel, canonical host path and guards. Same key and digest MUST resume; a
different digest MUST return `409 task_workspace_idempotency_conflict`. IDs MUST
be deterministic per request. Every step and the board write MUST be idempotent;
a crash before finalization MUST converge on retry and MUST NOT report ready
early.

#### Scenario: same key with different request is rejected

- **WHEN** a key is reused with a different host path or text
- **THEN** the response is `409 task_workspace_idempotency_conflict`
- **AND** the original binding and board task are unchanged

#### Scenario: crash after board commit converges on retry

- **WHEN** the process stops after the board task commit but before the association row is finalized
- **THEN** a retry with the same key finds the board replay result
- **AND** finalizes the original task/channel/session/sandbox without creating duplicates

#### Scenario: stale provisioning is not reported ready

- **WHEN** a request remains in `provisioning` beyond its retry window without a board task
- **THEN** the reconciler marks it `failed` or cleans its partial rows
- **AND** no readback reports `ready` for it

### Requirement: Durable tenant-scoped association

Every successful link MUST store `task_workspaces` with tenant, opaque board
`task_id`, channel, session, sandbox, canonical host path, mount path, mode,
state, creator and OwnerBot. The key MUST be `(tenant_id, task_id)`; channel
MUST be tenant-unique; non-cleaned sandbox and session MUST each be
tenant-unique. The row MUST survive restart, MUST NOT copy host content, and
MUST be invisible across tenants.

#### Scenario: association survives restart

- **WHEN** the server restarts after a successful link and the task is read back
- **THEN** the same task, channel, session, sandbox and workspace are returned
- **AND** no host folder content was copied into the store

#### Scenario: tenant isolation

- **WHEN** a caller in another tenant requests the task ID
- **THEN** the response is `404 task_workspace_not_found`
- **AND** no identifier or host path leaks

#### Scenario: one sandbox cannot back two live tasks

- **WHEN** a second live association would reuse an existing non-cleaned sandbox or session
- **THEN** the write is refused with `409 task_workspace_conflict`
- **AND** the existing association is unchanged

### Requirement: Composite authorization and audit

Creation MUST require tenant `sandbox.manage`, `session.write`, board write
ability (`board.write` or `board.manage`) and `bot.invoke` on the OwnerBot, with
no new key. The handler MUST re-check all before the first side effect. Every
create, refusal and cleanup MUST audit tenant, actor, ids, result and code.
Tenant-visible audit MUST use a host-path SHA-256 fingerprint and mount point,
never the absolute path.

#### Scenario: missing composite capability creates nothing

- **WHEN** a caller holds `sandbox.manage` but cannot invoke the OwnerBot
- **THEN** the request fails with `403 forbidden`
- **AND** no request, session, sandbox, grant, selection, channel or task is created
- **AND** a refusal audit row records the code

#### Scenario: denial is audited without host path

- **WHEN** a host path is refused by root policy
- **THEN** the audit event records the refusal code and path fingerprint
- **AND** it does not record the absolute host path

#### Scenario: success is audited in the finalization transaction

- **WHEN** a link becomes ready
- **THEN** the association and its `task_workspace.created` audit event commit in one store transaction
- **AND** a crash cannot leave a ready association without its audit event

### Requirement: Task-workspace readback and board augmentation

`GET /v1/task-workspaces/{taskId}` MUST return the authoritative association,
including `hostPath`, to the creator or a tenant `sandbox.manage` holder after
the `sandbox.read` gate. Missing or invisible rows MUST return `404
task_workspace_not_found`. A visible board task MUST gain
`workspace:{sandboxId,sessionId,channel,mountPath,mode,state}` but never
`hostPath`, a board schema change or a rewritten SSE frame.

#### Scenario: creator reads the absolute workspace path

- **WHEN** the creator gets the task-workspace by task ID
- **THEN** the response contains the stored absolute `workspace.hostPath`
- **AND** the state matches the association

#### Scenario: board JSON omits host path

- **WHEN** a board task with a ready workspace is read as JSON by a caller allowed to see the task
- **THEN** the task includes `workspace.sandboxId`, `sessionId`, `channel`, `mountPath`, `mode` and `state`
- **AND** it does not include `hostPath`

#### Scenario: invisible readback is indistinguishable from missing

- **WHEN** a caller without creator or `sandbox.manage` scope requests the task ID
- **THEN** the response is `404 task_workspace_not_found`
- **AND** no session, sandbox or workspace metadata is returned

### Requirement: Lifecycle cleanup preserves host and history

On irreversible `completed` or `canceled`, the cleaner MUST remove only the
session selection, provisioning grant and workspace sandbox/profile binding,
retaining a `cleaned` association. It MUST NOT alter the host folder, board
history, session row or session ledger. `failed` MUST keep its binding while
reopen is legal. Cleanup MUST be atomic per replica, retryable, and MUST NOT
report `cleaned` before deletes finish or during an active run.

#### Scenario: completed task cleans runtime only

- **WHEN** a bound task becomes `completed`
- **THEN** the selection, provisioning grant and workspace sandbox/profile are removed
- **AND** the host folder content is byte-identical and the board history and session remain readable
- **AND** the association reads `state:"cleaned"` with `cleanedAt`

#### Scenario: failed task stays bound while reopen is legal

- **WHEN** a bound task becomes `failed`
- **THEN** the session selection, grant, sandbox and workspace remain valid
- **AND** the association is not marked `cleaned`

#### Scenario: active run defers cleanup

- **WHEN** cleanup starts while a workspace sandbox run is active
- **THEN** cleanup is retried later and does not interrupt or corrupt the run
- **AND** the association is not reported cleaned until the runtime rows are gone

### Requirement: Typed refusals and no silent success

The surfaces MUST return typed codes for malformed input, idempotency conflict,
disabled workspace policy, denied host root, unavailable OwnerBot, board
failure, association conflict, unsupported platform, missing row, cleaned
binding and retryable cleanup failure. A refusal MUST create no partial success,
and a cleanup failure MUST NOT be reported as `cleaned`.

#### Scenario: disabled workspace policy is explicit

- **WHEN** host workspaces are not enabled by the operator
- **THEN** creation fails with `403 sandbox_host_workspace_disabled`
- **AND** no workspace row or board task is created

#### Scenario: outside-root path is refused

- **WHEN** `hostPath` is outside all configured host roots or overlaps a forbidden root
- **THEN** creation fails with `422 sandbox_host_root_denied`
- **AND** the canonical path is not stored or returned

#### Scenario: cleanup failure is not success

- **WHEN** a runtime delete fails during cleanup
- **THEN** the association remains `cleaning` or `failed` with `last_error`
- **AND** it is not returned as `cleaned`
