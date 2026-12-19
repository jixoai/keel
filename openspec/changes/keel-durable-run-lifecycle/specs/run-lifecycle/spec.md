# run-lifecycle

## Purpose

Keel 的执行身份与停止语义：Task/Run/RunAttempt 一等持久身份、不可变 lineage、per-tenant StopEpoch 事务化停止批次、取消跨进程收敛、破坏性 API/事件身份字段，以及工具/任务身份来源。

## ADDED Requirements

### Requirement: Tasks have stable first-class identity

Keel MUST persist Task identity as `task_id`. A `task_id` MUST identify one logical task across runs and attempts and MUST NOT be derived from `session_id`, `run_id` or `request_id`.

#### Scenario: task identity survives runs
- **GIVEN** a logical Task has multiple Runs or Attempts
- **WHEN** callers read the task identity
- **THEN** all Runs/Attempts for that Task reference the same `task_id`
- **AND** the id is not a session/run/request identifier

### Requirement: Every logical execution creates a new immutable Run

Every new logical execution MUST create a new `run_id` bound to tenant, session, task, kind, parent, root and `created_epoch`. A Run row MUST NEVER be reused for a later task.

#### Scenario: reused session gets a new run
- **GIVEN** session S has completed Run R1
- **WHEN** a later user turn starts in S
- **THEN** a new Run R2 with distinct `run_id` and its own lifecycle row is created
- **AND** R1 remains immutable and queryable as completed

### Requirement: Retries keep Run identity and create new Attempts

Each execution attempt MUST have an immutable `attempt_id` with monotonic fencing `lease_epoch`. Retry or lease takeover MUST create a new attempt while retaining the Run's `run_id`, `task_id`, `root_run_id` and `created_epoch`.

#### Scenario: retry creates new attempt only
- **GIVEN** Run R has Attempt A1 that fails or expires
- **WHEN** Attempt A2 starts by retry or takeover
- **THEN** A2 has a new `attempt_id` and `lease_epoch`
- **AND** A2 retains R's `run_id`, `task_id`, lineage and `created_epoch`

### Requirement: Run lineage is frozen at creation

Descendant Runs MUST record immutable `parent_run_id` and `root_run_id` when created. Stop targeting MUST use stored lineage, never business-layer lineage queries or guesses.

#### Scenario: root stop covers descendants
- **GIVEN** Captain/Team/subagent Runs form a persisted root/parent tree
- **WHEN** a stop targets the root
- **THEN** non-terminal descendants can be enumerated from stored `root_run_id`/`parent_run_id`
- **AND** no dynamic lineage lookup is required to find them

### Requirement: Stop increments a durable tenant epoch in one transaction

Keel MUST provide transactional `BeginStop(scope)` using a per-tenant monotonic durable `stop_epoch`. The transaction MUST increment the epoch and return a unique `stop_id`/`epoch`.

#### Scenario: stop allocates durable epoch
- **GIVEN** a tenant has current stop epoch E0
- **WHEN** `BeginStop` commits
- **THEN** the tenant epoch is E0+1
- **AND** the result carries a unique `stop_id` and the new epoch

### Requirement: Stop targets are selected in the stop transaction

The stop transaction MUST snapshot non-terminal target Runs for the scope (`run`, `root_run`, `session`, `tenant`) and return exact `run_id`/`attempt_id`/status targets. Queued/pending targets MUST become terminal canceled; running targets MUST receive durable cancel state (`canceling` plus cancel tombstone with `stop_id`/`epoch`/`reason`).

#### Scenario: queued and running targets are canceled
- **GIVEN** queued Run Q and running Run R belong to the stop scope
- **WHEN** `BeginStop` commits
- **THEN** the result lists Q and R with exact identities
- **AND** Q is terminal canceled while R has a durable cancel tombstone and `canceling` state

### Requirement: New Runs after stop are never targets

A new Run MUST receive `created_epoch` from the current tenant stop epoch at creation. After `BeginStop` commits epoch E, new Runs MUST have `created_epoch >= E` and MUST NOT be targeted or canceled by batch E.

#### Scenario: post-stop task is allowed
- **GIVEN** `BeginStop` committed epoch E
- **WHEN** a new Run R' starts in the same session or lineage
- **THEN** R' has `created_epoch >= E`
- **AND** R' is absent from E's targets and receives no cancel tombstone from E
- **AND** R' is not canceled or blocked by the old stop

### Requirement: Run identity is immune to promotion and retry updates

Promotion, heartbeat, lease renewal, retry, takeover and other row updates MUST NOT change a Run's `run_id`, `task_id`, `root_run_id` or `created_epoch`. An old stop MUST still match the Run after those changes.

#### Scenario: retry cannot escape old stop
- **GIVEN** Run R was targeted by stop epoch E
- **WHEN** R is retried or claimed by another worker/attempt
- **THEN** the new attempt still has R's `run_id` and checks R's durable cancel state
- **AND** it MUST NOT execute or produce side effects for canceled R

### Requirement: Stops are idempotent and tenant-scoped

Concurrent or retried stops MUST allocate unique batches without duplicating side effects. A stop for one tenant MUST NOT modify Runs in another tenant.

#### Scenario: concurrent stops isolate tenants
- **WHEN** two workers issue stops for different tenants or overlapping scopes
- **THEN** each committed batch has its own `stop_id`/epoch
- **AND** retries do not duplicate cancellation effects
- **AND** other tenants' Runs are untouched

### Requirement: Leases and contexts carry typed Run and Attempt identities

`kernel.Lease` and execution contexts MUST carry typed identities including tenant, session, task, run, root/parent run, attempt, lease epoch and `created_epoch`. Ad-hoc identity field bags and session-keyed local run maps MUST be removed.

#### Scenario: worker context has complete identity
- **WHEN** a worker starts an Attempt
- **THEN** its Lease and execution context expose the typed RunIdentity/AttemptIdentity
- **AND** hooks, tools and subagent/team calls read identity from that typed source

### Requirement: Local cancellation targets exact Run and Attempt identities

Local cancellation MUST target exact `run_id` and `attempt_id`. It MUST NOT cancel or modify a newer Run in the same session, and a missing/replaced attempt MUST NOT be reported as settled without durable terminal/canceled state.

#### Scenario: new same-session run survives old cancel
- **GIVEN** stop targets Run R1 in session S while Run R2 starts concurrently in S
- **WHEN** local cancellation executes
- **THEN** only R1's matching attempt is canceled
- **AND** R2's context and Run are untouched

### Requirement: Remote workers converge cancellation at lease and tool boundaries

Workers MUST check durable Run cancel state on lease renew/checkpoint and before side-effect tool calls. An attempt observing cancellation MUST stop without starting new side effects, including another worker or restarted process after `kill -9`.

#### Scenario: remote cancel stops before side effects
- **GIVEN** Attempt A1 runs in another process when its Run receives a cancel tombstone
- **WHEN** A1 renews its lease or approaches a side-effect tool boundary
- **THEN** A1 stops without starting new side effects and records truthful outcome
- **AND** a retry/takeover of the same Run also refuses to execute

#### Scenario: killed worker resume cannot duplicate canceled work
- **GIVEN** a worker is killed with `kill -9` during a canceled Run
- **WHEN** another worker or restart resumes the session
- **THEN** durable Run/cancel state prevents executing the canceled Run
- **AND** the event log truth is preserved without duplicate side effects

### Requirement: Stop/cancel API and events expose exact identities without legacy aliases

Stop/cancel responses and SSE events MUST expose `stop_id`, `epoch`, and target `run_id`, `attempt_id` and `root_run_id`. Session-scoped endpoints MUST translate to `BeginStop` and return exact targets; all repo clients MUST be updated in the same breaking change.

#### Scenario: client receives exact stop targets
- **WHEN** a client calls the session stop/cancel endpoint or receives a stop event
- **THEN** the payload identifies `stop_id`/`epoch` and exact target Run/Attempt IDs
- **AND** no legacy timestamp/session-heuristic fields or aliases remain

### Requirement: CU task identity comes from durable Task identity

Tool execution contexts MUST carry typed RunIdentity. `computer_use` MUST derive `command.task_id` from durable `task_id` plus an explicit app/segment, and MUST NOT substitute `session_id`, `run_id` or `request_id`. Missing Task identity MUST fail closed with `task_id_required`.

#### Scenario: task identity survives retries
- **GIVEN** a Task's Run is retried across attempts
- **WHEN** the tool layer injects CU identity
- **THEN** the same `task_id` and same logical action idempotency key are reused for a retried logical action
- **AND** a new logical action receives a new stable key

#### Scenario: missing task identity fails closed
- **WHEN** no durable Task identity exists for a CU command
- **THEN** the adapter rejects with `INVALID_ARGS/task_id_required` without calling Desk
- **AND** no session/run/request ID is used as a fallback

### Requirement: Logical action idempotency keys are stable and ledgered

The tool layer MUST derive one stable `idempotency_key` per `(task_id, logical action identity)` and reuse it across timeout/disconnect retries. Keys MUST NOT be derived from command contents, randomness or timestamps; a new logical action MUST receive a new stable key.

#### Scenario: retry reuses action key
- **GIVEN** an act command times out after being dispatched
- **WHEN** the tool layer retries the same logical action
- **THEN** it sends the same `task_id` and the same `idempotency_key`
- **AND** a distinct logical action sends a distinct stable key
