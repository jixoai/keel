# storage-sqlite

## ADDED Requirements

### Requirement: SQLite persists the session fork fact on the tenant row

SQLite MUST persist a child session's fork origin in the tenant `sessions` row:
`fork_parent_session_id` (TEXT UUID), `fork_origin_seq` (INTEGER), `fork_tree_hash`,
`fork_config_hash`, `fork_tool_manifest_hash` (TEXT) and `fork_anchor_seq` (INTEGER),
backed by an index on `(tenant_id, fork_parent_session_id)` for non-NULL parents.
The columns MUST be added by an append-only tenant migration (schema v19 in this
change) so an existing v18 file keeps every row and value. `SessionFork` MUST
preserve the PostgreSQL three-way answer: `found=true` with the fact for a fork,
`found=false` with a nil error for a session that is not a fork, and
`ErrNoSession` when the tenant/session row does not exist. `RecordSessionFork`
MUST be idempotent for the same parent and MUST refuse to re-point a child that
already names another parent; a missing session MUST answer `ErrNoSession`.
`ClearSessionFork`, `EnsureSessionActive` and `DeleteSessionIfEmpty` MUST operate
on the tenant file with the same missing-session/no-op and guarded-write rules as
their PostgreSQL counterparts.

#### Scenario: fork, plain and missing sessions

- **WHEN** `SessionFork` reads a recorded fork, a plain session and a missing session
- **THEN** it returns `(fact, true, nil)`, `(Fact{}, false, nil)` and
  `ErrNoSession` respectively
- **AND** the same results hold after reopening the store

#### Scenario: retried and re-pointed fork writes

- **WHEN** `RecordSessionFork` is called twice with the same parent
- **THEN** both calls succeed and the fact is unchanged
- **WHEN** it is called for a child already forked from another parent
- **THEN** it returns an error and the stored fact is not re-pointed

### Requirement: SQLite persists the per-session checkpoint policy override

SQLite MUST store a session's checkpoint policy override in
`session_checkpoint_policies(tenant_id, session_id, policy, revision, updated_at)`
with `(tenant_id, session_id)` as the key. `GetSessionCheckpointPolicy` MUST read
the override first and, on a miss, probe the `sessions` row so that
`found=false, err=nil` means "session exists, no override" and `ErrNoSession`
means "tenant/session does not exist". `SetSessionCheckpointPolicy` MUST refuse
to create an override for a missing session and MUST increment `revision` on
every accepted write. `DeleteSessionCheckpointPolicy` MUST delete the row (not
write an empty document); a missing session MUST answer `ErrNoSession` and a
session without an override MUST be a no-op. The stored document MUST be valid
JSON; SQLite MUST compact insignificant whitespace before storing so a read-back
has the same stable shape as PostgreSQL's jsonb form.

#### Scenario: override, no override and missing session

- **WHEN** a session has no override
- **THEN** `GetSessionCheckpointPolicy` returns `found=false, err=nil`
- **WHEN** a session has an override
- **THEN** the write bumps `revision` and the read returns the effective document
- **WHEN** the session does not exist
- **THEN** get, set and delete answer `ErrNoSession` and never create an orphan row

#### Scenario: JSON shape is stable

- **WHEN** a caller writes a JSON document containing insignificant whitespace
- **THEN** the stored and read-back document is the compact form

### Requirement: DeleteSessionIfEmpty counts every durable session reference

`DeleteSessionIfEmpty` MUST delete a session only when no durable row refers to
it. The durable-reference set MUST include events, runs, task cards, placement,
submissions and checkpoint policy overrides. A session that has only a
submission or only a checkpoint policy override MUST NOT be deleted, because
doing so would leave orphan rows and lose the request/policy audit facts. The
same boundary MUST apply to the PostgreSQL and SQLite implementations.

#### Scenario: policy-only and submission-only sessions

- **WHEN** a session has only a checkpoint policy override or only a submission
- **THEN** `DeleteSessionIfEmpty` returns `deleted=false` with no error
- **AND** the policy/submission row remains readable

#### Scenario: truly empty session

- **WHEN** a session has no event, run, task card, placement, submission or policy
- **THEN** `DeleteSessionIfEmpty` deletes it and returns `deleted=true`
