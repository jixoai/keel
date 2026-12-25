# run-lifecycle

## Purpose

Keel 的执行身份与停止语义：Task（复用 task_cards）/Run/RunAttempt 一等持久身份、不可变 lineage、明确 Run 粒度与 session queue、per-tenant StopEpoch 事务化停止批次、Commit/Finish durable cancel fence、canceling/lease 恢复、破坏性 stop API/事件身份字段，以及 Task/CU 身份与逻辑动作幂等台账。

## ADDED Requirements

### Requirement: Task identity is the task card

Logical Task identity MUST be the `task_cards` row, NOT a second `tasks` table or a FK to the durable scheduler. One Task MUST map to one card (1:1) and MAY own many Runs (1:N); `runs.task_id` MUST reference the card by value, validated at creation and in tests. `sessions.active_task_id` MUST be the active pointer; a Task MUST span Runs/turns and a Run MUST NOT create a per-turn Task. Task close MUST be terminal and MUST NOT cancel a Run.

#### Scenario: task identity is opaque and stable across runs
- **GIVEN** an open active Task T has Run R1 and later Run R2
- **WHEN** both Runs and their tool calls read the task identity
- **THEN** both read the same `task_id`
- **AND** the id is not a session, run or request identifier

#### Scenario: closing a task does not stop its run
- **GIVEN** a running Run R is bound to active Task T
- **WHEN** T is closed
- **THEN** R continues under its immutable `task_id`
- **AND** cancellation happens only through `BeginStop`

#### Scenario: successor task after close
- **GIVEN** the active Task T of session S is closed
- **WHEN** a new input arrives
- **THEN** `EnsureActiveTask` creates a successor card with `parent_task_id = T.task_id`, `idempotency_key="successor:"+T.task_id`, and rotates `active_task_id`
- **AND** the successor is not a second initial card

#### Scenario: concurrent post-close inputs converge
- **GIVEN** two inputs arrive concurrently after the active Task was closed
- **WHEN** both run `EnsureActiveTask`
- **THEN** the session lock and successor idempotency key converge on one successor card
- **AND** only one `task.created` exists for it

#### Scenario: child session uses its own task card
- **GIVEN** a subagent child session has its initial card with `parentTaskId=parent card`, created before the spawn link transaction
- **WHEN** its spawn placeholder Run is created
- **THEN** `sessions.active_task_id = placeholder.task_id = child card`
- **AND** later child turns and CU calls use the same child task id, never the parent Task
- **AND** `EnsureActiveTask` never mints a second initial card
- **AND** the post-StartTurn `HookSubagentStarted` only verifies/links, never creates the card

#### Scenario: active pointer is repaired after projection rebuild
- **GIVEN** `task_cards` was rebuilt and `active_task_id` points at a missing row
- **WHEN** `EnsureActiveTask` runs
- **THEN** it repairs the pointer from the ledger/initial or successor key
- **AND** no Run is created with an empty Task

#### Scenario: compaction and fork task selection
- **WHEN** a standalone compaction Run is created, or a fork session's first Run starts
- **THEN** compaction binds the current active Task without rotating it
- **AND** the fork Run uses the fork card, never the origin Task

#### Scenario: standalone compaction with a closed active task
- **GIVEN** the session's active Task card is already closed and no new input has created a successor
- **WHEN** a standalone background compaction would create a Run
- **THEN** it fails closed with `task_closed` and creates no Run
- **AND** it neither reuses the closed Task nor rotates `active_task_id`
- **AND** the next user input establishes a successor before a later compaction can run

### Requirement: Task ids are minted and idempotent

A new Task id MUST be minted by the task layer and MUST NOT be derived from `session_id`, `run_id` or `request_id`. Initial-card and caller-idempotent creation MUST be idempotent through durable unique keys and the ledger, never a derived id; concurrent or replayed creation MUST return the same card and MUST NOT append a second `task.created`.

#### Scenario: concurrent initial creation yields one card
- **GIVEN** two processes ensure the initial card of one session with different minted ids
- **WHEN** both creation attempts commit
- **THEN** the durable initial-card unique key and ledger key leave exactly one `task.created`
- **AND** both callers return the same card id

### Requirement: Runs are created atomically with their triggering fact

Every accepted logical execution MUST create a new immutable Run bound to tenant, session, task, kind, parent, root and `created_epoch`. The Run row MUST be created in the same transaction as the input or fact that triggers it: there MUST be no committed input without its Run and no Run without its triggering fact. A Run MUST bind to an existing non-closed active Task; a missing or closed Task is a typed failure, never an implicit card mint.

#### Scenario: input and run commit together
- **GIVEN** a session has an open active Task and no active Run
- **WHEN** the edge commits a user message
- **THEN** the same transaction creates a pending Run with `start_seq` equal to that message's seq
- **AND** the Run has `cursor_seq=read_watermark=start_seq-1` and `pending_input=true`
- **AND** a crash cannot leave the message without a Run

#### Scenario: second queued run has its own read point
- **GIVEN** Run R1 completed and a second input created queued Run R2
- **WHEN** R2 is promoted and claimed
- **THEN** R2 has `start_seq` equal to the second input's seq and `pending_input=true`
- **AND** R2 does not inherit R1's `read_watermark` or cursor

#### Scenario: deduped input does not create a second run
- **GIVEN** a user message was already committed with its request id
- **WHEN** the same request id is replayed
- **THEN** the existing event is reused and no second Run is created
- **AND** the session queue is unchanged

#### Scenario: external session never gets a run
- **GIVEN** a session is owned by an external backend
- **WHEN** input or a fact arrives
- **THEN** no Run or Attempt is created
- **AND** the existing external-session refusal path is preserved

#### Scenario: pre-input placement crash leaves no run
- **GIVEN** the edge performs a read-only placement preflight before committing a user message
- **WHEN** the process dies between preflight and commit
- **THEN** no Run, queue row, Attempt or placement slot is created
- **AND** a retry commits the input and its Run together

### Requirement: Run granularity is one accepted input or fact

One accepted `user.message`, trigger fire, or standalone compaction execution MUST produce exactly one Run. A subagent/team spawn MUST create one placeholder Run in the link transaction; the child's first input MUST attach to it and MUST NOT create a second Run. Guide input MUST join a head Run in `pending|running`; otherwise it MUST take queue semantics. Queue input MUST create a `queued` Run behind a non-terminal head (including a queued head), or a `pending` Run when the head is empty.

#### Scenario: guide joins and queue follows
- **GIVEN** Run R is running in session S
- **WHEN** a guide message and then a queue message are accepted
- **THEN** the guide joins R without a new Run
- **AND** the queue message creates a distinct queued Run in S's queue

#### Scenario: spawn placeholder attaches its first input
- **GIVEN** a subagent spawn created a queued placeholder Run in the child session
- **WHEN** the child's first input is committed
- **THEN** it attaches to that Run and promotes it to pending
- **AND** no second Run is created
- **AND** the child session's `active_task_id`, the placeholder's `task_id`, and the first input's Task are the same child card
- **AND** no second initial or second child card is minted

#### Scenario: spawn attach validation fails closed
- **GIVEN** a spawn placeholder is pending but its head no longer matches, or the child card is closed
- **WHEN** the first input is committed
- **THEN** the placeholder is terminalized canceled with `spawn_state='canceled'` and one `run.canceled`
- **AND** if it was `head_run_id`, the same transaction promotes the next queue row or clears the head
- **AND** a later retry receives `run_canceled` and creates no Run
- **AND** a transient store failure instead rolls back and still allows a later attach

#### Scenario: stop between spawn and first input
- **GIVEN** a spawn link committed a queued placeholder Run and no first input yet
- **WHEN** a `session_subtree` or `root_run` stop targets it
- **THEN** the placeholder Run becomes canceled and `spawn_state='canceled'`
- **AND** the later first input is refused with `run_canceled`, not turned into a new Run

#### Scenario: unstarted spawn timeout clears the head
- **GIVEN** a spawn placeholder is head and receives no first input within the window
- **WHEN** the recovery sweep runs
- **THEN** it is canceled with `spawn_state='canceled'`
- **AND** the same transaction promotes the next queue row or clears the head

#### Scenario: no input path bypasses spawn attach
- **GIVEN** a child session has a pending spawn placeholder
- **WHEN** guide, HTTP or retry input arrives instead of a fresh StartTurn
- **THEN** each goes through the same attach/spawn-state check and epoch-first lock order
- **AND** none creates a second Run or bypasses a canceled state

### Requirement: A session has one head Run and a durable FIFO queue

A session MUST have one `head_run_id` pointing at its head, which MAY be `pending|running|canceling|queued`; it is NULL only when no non-terminal Run exists. At most one Run may be `pending|running|canceling`, and new input MUST queue behind any non-terminal head, never create a pending bypass. A terminal head MUST promote the lowest non-canceled queue row or clear. Only a pending head or an expired running head is claimable; a queued head is not claimable and holds no slot.

#### Scenario: rapid messages keep order
- **GIVEN** session S has a pending head R1 and no active attempt
- **WHEN** two more queue inputs are accepted
- **THEN** R2 and R3 are queued in arrival order behind R1
- **AND** only R1 is claimable until it reaches a terminal state

#### Scenario: placement-queued head is not bypassed
- **GIVEN** head R1 is queued for placement and session queue holds R2
- **WHEN** a new input R3 is accepted
- **THEN** R3 queues behind R2 and the head remains R1
- **AND** no pending Run is created

#### Scenario: promotion after queued head
- **WHEN** queued head R1 reaches done/failed/canceled
- **THEN** the same transaction promotes the lowest non-canceled queue row to pending and makes it head
- **AND** if no queue row remains, the head is NULL

#### Scenario: claim verifies placement admission
- **GIVEN** head R1 is pending and its group has no free slot
- **WHEN** a worker claims R1
- **THEN** the same transaction moves it to `queued/placement` with queue_seq/group_id, not running
- **AND** no side effect starts before a later promotion and slot-checked claim

#### Scenario: zero group limit admits without placement queue
- **GIVEN** head R1 is pending and its active group has `max_concurrent_runs=0`
- **WHEN** a worker claims R1
- **THEN** it starts with an Attempt and does not enter the placement queue
- **AND** tenant quota and other placement checks are still enforced

#### Scenario: non-head pending is rejected
- **GIVEN** a pending Run is not `sessions.head_run_id`
- **WHEN** the invariant test or claim runs
- **THEN** the invariant test fails / the Run is not claimable
- **AND** there is never a second claimable Run in the session

#### Scenario: leaving queued clears queue_reason
- **GIVEN** a queued Run with reason session, placement or spawn and a queue block reason
- **WHEN** it is stopped, promoted, attached or timeout-canceled
- **THEN** the same UPDATE sets `queue_reason=NULL` and `queue_block_reason=NULL`
- **AND** the CHECK passes and group_id/queue_seq remain diagnostic only

### Requirement: Run identity is immutable while status is not

A Run's `run_id`, `task_id`, `session_id`, `kind`, `parent_run_id`, `root_run_id` and `created_epoch` MUST NOT change after creation. `status` is mutable and MUST NOT be used as identity. Retry, takeover, promotion, heartbeat and finish MUST preserve those fields.

#### Scenario: retry and promotion preserve identity
- **GIVEN** Run R was promoted, retried and claimed by another worker
- **WHEN** the Run is read after those changes
- **THEN** its identity fields equal the creation values
- **AND** only status/attempt metadata differ

### Requirement: Attempts are immutable and fenced per Run

Each attempt MUST have an immutable `attempt_id`, a Run-scoped monotonic `lease_epoch`, an owner and a status from `running|canceling|settled|canceled|abandoned|failed`. A Run MUST have at most one active attempt. Retry/takeover MUST create a new attempt with a larger lease epoch while retaining Run identity; writes MUST present `(attempt_id, lease_epoch)` and be rejected after takeover.

#### Scenario: retry creates a new attempt only
- **GIVEN** Run R has Attempt A1 that fails or expires
- **WHEN** Attempt A2 starts by retry or takeover
- **THEN** A2 has a new attempt id and a larger lease epoch
- **AND** A2 retains R's run/task/lineage/created_epoch

#### Scenario: stale attempt cannot write
- **WHEN** an old attempt presents its lease epoch after a newer attempt was inserted
- **THEN** the write is rejected and the Run is not modified

### Requirement: Run lineage is frozen and durable

Top-level session user-turn Runs MUST have `parent_run_id=NULL` and `root_run_id=self`; a later turn is not a child of an earlier turn. A spawned child's first Run MUST have `parent_run_id=spawn parent` and `root_run_id=spawn root`; later user-turn Runs in that child MUST have `parent_run_id=NULL` and `root_run_id=spawn root`. `parent_run_id` records only the direct creator. Session lineage pointers MUST be persisted before the child's first Run; fork MUST NOT inherit spawn lineage.

#### Scenario: restart recovers spawn lineage
- **GIVEN** a child session was spawned and the process died before its first Run
- **WHEN** a new process creates the child's first Run
- **THEN** it reads the persisted spawn parent session/run and root and fills lineage
- **AND** no ambient in-process RunScope is required

#### Scenario: later top-level turn is not a root child
- **GIVEN** top-level Run R1 and a pending Run R2 from a later turn
- **WHEN** a stop targets `root_run` for R1
- **THEN** R2 is not a target
- **AND** a `session_subtree` stop still covers both

#### Scenario: descendants inherit the frozen root
- **GIVEN** a Run R in session S spawns a child session
- **WHEN** the child's first Run is created
- **THEN** its `parent_run_id` is R and its `root_run_id` is R's root
- **AND** no lineage is inferred from the current session snapshot

#### Scenario: later child turn keeps the spawn root after placeholder cleanup
- **GIVEN** a child placeholder Run is terminal/pruned and the child later creates a user-turn Run
- **WHEN** a `root_run` stop targets the spawn root
- **THEN** the later child Run has `root_run_id` equal to the spawn root
- **AND** it is included in the stop targets

### Requirement: Stop scopes are explicit

Stop scopes MUST be exactly `run`, `root_run`, `session`, `session_subtree` and `tenant`. `session` MUST contain only that session's Runs. `session_subtree` MUST start from the scope session, expand sessions through stored `spawn_parent_session_id`/`spawn_parent_run_id`/`parent_run_id` links, then target all Runs in included sessions; no parents/siblings, over-limit fail closed. Targeting MUST use stored lineage/status only.

#### Scenario: root stop covers descendants
- **GIVEN** a root Run and subagent descendant Runs form a persisted tree
- **WHEN** a stop targets `root_run`
- **THEN** every non-terminal Run with that `root_run_id` is a target
- **AND** no dynamic lineage query or session-only guess is used

#### Scenario: child stop covers its own subtree
- **GIVEN** subagent session C was spawned by Run P in session A
- **WHEN** a stop targets `session_subtree` for C
- **THEN** C and its descendants are targets
- **AND** P and C's siblings are untouched

#### Scenario: parent subtree includes child later turns
- **GIVEN** child session C has a spawn placeholder Run and a later user-turn Run
- **WHEN** a stop targets `session_subtree` for parent session A
- **THEN** both C Runs are targets
- **AND** the later user-turn Run is included because its whole session is in the subtree set

#### Scenario: HTTP child with a parent session is included
- **GIVEN** an HTTP-created child session C recorded parent session P, has no placeholder Run, and already has a Run
- **WHEN** a `session_subtree` stop targets P
- **THEN** C's existing Runs are targets through `spawn_parent_session_id`
- **AND** C's creation with no Run is not a target; a later first input is a new task, not pre-stop work
- **AND** a parentless standalone session is not guessed into the tree

### Requirement: Stop epoch is linearized with Run creation

A per-tenant `tenant_stop_epochs` row MUST exist before Run creation and never be deleted. Run creation MUST share-lock it before the session lock, then insert the Run; non-Run commits take no epoch. BeginStop MUST exclusive-lock/increment it in one atomic upsert. PostgreSQL creation uses `FOR SHARE`; stop uses `INSERT ... ON CONFLICT DO UPDATE ... RETURNING` under `READ COMMITTED`. Pre-batch `created_epoch < E`; post-batch `>= E` is not targeted.

#### Scenario: create first, stop sees the run
- **GIVEN** a Run creation transaction holds the epoch shared lock at E0
- **WHEN** BeginStop waits for the shared lock, then commits epoch E0+1
- **THEN** the stop sees the committed Run and may target it

#### Scenario: stop first, create reads the new epoch
- **GIVEN** BeginStop holds the epoch exclusive lock and has incremented to E
- **WHEN** a Run creation waits, then reads the epoch after commit
- **THEN** it inserts `created_epoch = E`
- **AND** the new Run is not in that stop's targets

#### Scenario: epoch-before-session avoids deadlock
- **GIVEN** BeginStop holds epoch E and waits for a session lock
- **WHEN** a concurrent Run-creating input starts
- **THEN** it blocks at the epoch lock before taking the session lock
- **AND** no session↔epoch cycle forms; both transactions make progress

#### Scenario: spawn attach also takes epoch before the session
- **GIVEN** a pending spawn placeholder is being attached while BeginStop holds epoch E
- **WHEN** StartTurn commits the child's first input
- **THEN** it shares the epoch lock before locking the child session
- **AND** it never takes session then epoch, so no deadlock forms

### Requirement: SQLite stop and Run creation serialize

On SQLite, BeginStop and every Run creation/input-append transaction MUST use `BEGIN IMMEDIATE` with bounded busy retry, so epoch read and Run insert happen under one write lock. A deferred transaction MUST NOT read the epoch and later upgrade; a failed upgrade MUST roll back and retry the whole transaction.

#### Scenario: SQLite serializes both directions
- **WHEN** stop and Run creation run on two SQLite connections
- **THEN** `BEGIN IMMEDIATE` serializes them with no read-old-epoch upgrade window
- **AND** the same pre/post invariants hold

### Requirement: Stop targets are selected and mutated under one lock

`BeginStop` MUST select and mutate targets in one transaction. Run selection MUST lock scope `queued|pending|running|canceling` candidates with `SELECT ... FOR UPDATE`; the locked candidate set, after the status update and including no-op canceling rows, IS the target set, never an unlocked snapshot. Attempt selection MUST lock `running|canceling` attempts. Sessions/Runs/attempts MUST be locked in ascending key order. Terminal Runs MUST NOT be targets.

#### Scenario: claim interleaving cannot escape
- **GIVEN** a pending Run is being claimed concurrently with BeginStop
- **WHEN** either acquires the Run row first
- **THEN** claim-before-stop yields a running target set to canceling
- **AND** stop-before-claim leaves a canceled Run that the claim predicate cannot select

#### Scenario: targets are the locked candidates
- **GIVEN** a Run settles before locking and an already-canceling Run stays unchanged
- **WHEN** BeginStop locks candidates and applies updates
- **THEN** the settled Run is not a target
- **AND** the already-canceling Run is a target through its no-op update
- **AND** no target comes from an unlocked snapshot

### Requirement: Stop target status mapping is exact

`queued|pending` targets MUST become `canceled`; `running` with a live attempt MUST become `canceling` with `run_cancels`, else `canceled`. Only active `running|canceling` with expired/NULL lease becomes `abandoned`; abandoned/terminal historical attempts are preserved (`attempt_abandoned`/`attempt_terminal`); missing attempts are not rewritten. Already `canceling` gets targets under the same rule. Targets MUST carry `status_before`/`status_after`; no timestamp status.

#### Scenario: queued and running targets get exact status
- **GIVEN** queued Run Q and running Run R with a live attempt belong to the stop scope
- **WHEN** BeginStop commits
- **THEN** Q has before/after queued→canceled and R has running→canceling with its attempt id
- **AND** no target status is guessed from timestamps

#### Scenario: already-canceling targets are not dropped
- **GIVEN** Run C is already canceling with a live attempt and Run D is canceling with no live attempt
- **WHEN** a stop scope includes both
- **THEN** C has a cancels row canceling→canceling and keeps the response at 202
- **AND** D has a cancels row canceling→canceled and gets one `run.canceled`
- **AND** neither Run is omitted from the target list

#### Scenario: historical attempts select the latest lease epoch
- **GIVEN** a running/canceling target has no active attempt but several historical attempts
- **WHEN** stop snapshots it
- **THEN** `run_cancels.attempt_id` is the attempt with greatest `lease_epoch` (tie by attempt_id)
- **AND** its pre-mutation status/lease selects the outcome
- **AND** queued/pending targets never select historical attempts

#### Scenario: finish interleaving is terminal
- **GIVEN** a running Run is finishing concurrently with BeginStop
- **WHEN** either acquires the Run row first
- **THEN** finish-before-stop yields a terminal Run that is not targeted
- **AND** stop-before-finish makes Finish settle the Run as canceled

### Requirement: Stop requests are idempotent

`BeginStop` MUST require a durable `request_id` unique per tenant. A replay with the same request id and scope MUST return the original `stop_id`, epoch and target identities without incrementing the epoch or changing targets. Reusing the id with a different scope MUST return a typed conflict. Concurrent same-id requests MUST serialize on the unique row and increment the epoch exactly once.

#### Scenario: replay returns the same batch
- **WHEN** the same stop request id and scope is submitted twice
- **THEN** both responses carry the same stop id and epoch
- **AND** the second submission adds no epoch increment or duplicate cancel rows

#### Scenario: conflicting scope is rejected
- **WHEN** a request id is reused with a different scope
- **THEN** the call fails with a typed conflict
- **AND** the original batch and epoch are unchanged

#### Scenario: replay after batch retention is a new stop
- **GIVEN** a stop batch has been pruned after the retention/replay window
- **WHEN** the same request id is submitted again
- **THEN** it is treated as a new stop with a new stop id and epoch
- **AND** it does not return the old batch or a spurious 409

### Requirement: Stopped runs cannot be claimed or retried

Claim MUST exclude `queued|canceling|canceled` Runs and any Run with a `run_cancels` row. A running Run may be taken over only when its active attempt lease is expired and no cancel state exists. Retry/takeover of a stopped Run MUST refuse and publish no side effects. Queued/pending targets canceled without an attempt MUST never gain one later.

#### Scenario: retry cannot escape an old stop
- **GIVEN** Run R was targeted by stop epoch E
- **WHEN** R is retried or claimed by another worker
- **THEN** the claim rejects R because of its tombstone/status
- **AND** no attempt is inserted

#### Scenario: canceled queued input is terminal
- **GIVEN** a queued Run Q was canceled by a stop
- **WHEN** a worker polls for work
- **THEN** Q is never returned as a candidate
- **AND** its input is not re-executed automatically

### Requirement: Commit is durably fenced by cancel state

Every owner-scoped commit MUST lock the target Run row and verify `(attempt_id, lease_epoch)` and cancel state. If the Run is `canceling|canceled` or has a `run_cancels` row, the commit MUST fail with a typed canceled error and append nothing; worker cooperation or an in-memory gate MUST NOT be the only fence. A commit that wins the Run lock before stop MUST be accepted; stop that wins first MUST reject later commits. Cancellation MUST NOT publish new assistant messages or tool calls.

#### Scenario: publish after stop is rejected
- **GIVEN** a stop committed a `run_cancels` row for Run R
- **WHEN** the old attempt commits an assistant message or new tool call
- **THEN** the commit fails with the typed canceled error
- **AND** the ledger is unchanged

#### Scenario: commit before stop is ordered before it
- **GIVEN** an attempt holds the Run lock and is committing a final answer
- **WHEN** a stop waits for that lock
- **THEN** the answer commits before the stop linearizes
- **AND** the stop then records the cancel state for the same Run

### Requirement: Finish owns terminal status

`Finish` MUST be the only writer of `run.finished`, under the attempt fence. Final status MUST be `canceled` on cancel state, `done` on success, `pending` for unread guide or retriable failure, `failed` on exhausted budget. `run.finished` MUST be written only for `done|failed|canceled`; `pending` continuations settle only the attempt and write none, and moreInput rounds MUST NOT consume the failure budget. Live attempts end `canceled`; abandoned or already-terminal attempts stay as-is.

#### Scenario: canceled run settles canceled
- **GIVEN** Run R is canceling with a live attempt
- **WHEN** the attempt calls Finish
- **THEN** R becomes canceled and the attempt ends canceled
- **AND** `run.finished` and `run.canceled` are committed once

#### Scenario: retriable failure keeps the same Run
- **GIVEN** an attempt fails before the attempt budget is exhausted
- **WHEN** Finish settles
- **THEN** the Run returns to pending for a new attempt
- **AND** the Run identity and task id are unchanged
- **AND** no `run.finished` is written for the failed attempt

#### Scenario: moreInput continues without finishing
- **GIVEN** an attempt succeeds but unread guide input remains
- **WHEN** Finish settles
- **THEN** the Run stays pending and the attempt ends settled
- **AND** no `run.finished` is written and the failure budget is unchanged
- **AND** the next attempt runs under the same Run and Task

### Requirement: run.finished is attempt-scoped and idempotent

`run.finished` MUST carry `run_id`, `attempt_id` and `task_id`, MUST be idempotent by `attempt_id`, and MUST NOT use a random attempt-local run id as its key. A completion checkpoint MUST be skipped for canceled attempts and MUST be idempotent by attempt.

#### Scenario: finish replay is idempotent
- **WHEN** the same attempt calls Finish twice
- **THEN** only one `run.finished` exists for that attempt
- **AND** the second call reports the settled result

### Requirement: Admission failure terminals are run-scoped and attemptless

Claim admission closing a Run as unschedulable MUST write exactly one registered `run.admission_failed` (key `run-admission-failed:<run_id>`) with run/task, outcome/reason and no attempt id, in the same transaction that sets Run failed and applies head promotion/clear plus queue cleanup. It MUST NOT write `run.finished`, which remains Finish-only and attempt-scoped. Migration done/failed rows are status-only imports; other terminal paths use `run.canceled` or Finish.

#### Scenario: failed head promotes its successor
- **GIVEN** pending head H is unschedulable and queued Run Q is its successor
- **WHEN** claim closes H
- **THEN** H is failed with one attemptless `run.admission_failed` and no `run.finished`
- **AND** Q becomes head pending in the same transaction
- **AND** if H is a direct pending head with no session queue row, queue cleanup is a no-op
- **AND** no later claim can observe H as runnable

#### Scenario: migration done row has no execution event
- **GIVEN** a legacy done/failed row is imported
- **WHEN** migration commits
- **THEN** its terminal status is readable from the Run/session projection
- **AND** no `run.finished` or `run.admission_failed` is fabricated for it

### Requirement: Leases fail closed and takeover is fenced

A worker MUST fail closed at its local lease deadline: when the deadline passes or renewal fails, it MUST stop starting new side effects without a DB round trip. Long tools MUST keep the lease renewed; a lost lease MUST stop the attempt. Takeover MUST occur only when the old attempt lease is expired, no cancel state exists, and the Run is non-terminal; the old attempt MUST be terminalized in the same transaction that inserts a new attempt with larger `lease_epoch`.

#### Scenario: unreachable DB stops the attempt
- **GIVEN** the lease deadline passes because renewal cannot reach the store
- **WHEN** the worker reaches a tool boundary or commit
- **THEN** it starts no new side effect and abandons the attempt

#### Scenario: expired lease is taken over once
- **GIVEN** an attempt's lease expired and no cancel state exists
- **WHEN** another worker takes over
- **THEN** the old attempt is marked abandoned and exactly one new attempt is inserted
- **AND** the old worker's later writes are rejected by its fencing epoch

### Requirement: Side-effect idempotency is task-scoped

Duplicate side effects MUST be prevented by both the takeover rule and attempt-independent `(task_id, logical action)` idempotency keys. An attempt-scoped key MUST NOT be used as the side-effect idempotency key.

#### Scenario: duplicate side effects converge
- **GIVEN** a side-effect tool was dispatched by an attempt that lost its lease
- **WHEN** the next attempt retries the same logical action
- **THEN** it reuses the same task-scoped idempotency key
- **AND** the external core can deduplicate the effect

### Requirement: Canceling runs with no live attempt converge

A `canceling` Run with no active attempt or all leases expired MUST be terminalized `canceled` by recovery with `run.canceled`; only a live-status attempt with expired/NULL lease becomes abandoned, abandoned/terminal attempts are preserved (terminal as `attempt_terminal`), and absent attempts are not mutated. Head is promoted/cleared and slot released. Sweep MUST be idempotent; canceled/canceling Runs MUST NOT resume; normal interrupted Runs resume as a new attempt.

#### Scenario: kill -9 after stop converges
- **GIVEN** a stop marked Run R canceling and the worker died
- **WHEN** the recovery sweep runs
- **THEN** R becomes canceled with its old active attempt abandoned
- **AND** the group slot is released and the next queued Run is promoted

#### Scenario: recovery preserves terminal and abandoned attempts
- **GIVEN** a canceling Run has no active attempt and its latest historical attempt is settled/failed/canceled or already abandoned
- **WHEN** the recovery sweep runs
- **THEN** the Run becomes canceled and the historical attempt is not rewritten
- **AND** a terminal attempt yields outcome `attempt_terminal`; an abandoned one stays abandoned

#### Scenario: normal crash resumes the same run
- **GIVEN** a running Run R without cancel state lost its worker
- **WHEN** recovery resumes it
- **THEN** a new attempt runs under the same Run and Task
- **AND** no new Run or Task is created

### Requirement: Local cancellation targets exact attempts

Local cancellation MUST be keyed by `attempt_id` plus Run id. It MUST cancel only the matching local attempt, MUST NOT cancel a newer Run in the same session, and MUST NOT report a missing or replaced attempt as settled without durable proof. RunControl MUST be keyed by attempt identity, not session scope.

#### Scenario: new same-session run survives old cancel
- **GIVEN** stop targets Run R1 in session S while Run R2 starts concurrently in S
- **WHEN** local cancellation runs
- **THEN** only R1's matching attempt is canceled
- **AND** R2's context and Run are untouched

### Requirement: Stop and cancel events are durable

The registry MUST include `run.cancel_requested`, `run.canceled` and `run.admission_failed`. `run.cancel_requested` MUST be written once per live-attempt canceling target, keyed `stop-run:<stop_id>:<run_id>`. `run.canceled` MUST be written once per Run at terminal canceled, keyed `run-canceled:<run_id>`.

#### Scenario: queued target gets a terminal event without an attempt
- **GIVEN** a queued Run has no attempt
- **WHEN** a stop cancels it
- **THEN** its session ledger receives one `run.canceled` with stop id, epoch, statusBefore and statusAfter
- **AND** no attempt id is fabricated

#### Scenario: spawn placeholder stopped before input is queued_canceled
- **GIVEN** a queued spawn placeholder has no attempt and no first input
- **WHEN** a stop directly cancels it
- **THEN** outcome is `queued_canceled`, not `attempt_missing`
- **AND** the child session gets `spawn_state='canceled'`

#### Scenario: running target gets requested then terminal
- **GIVEN** a running Run with a live attempt is stopped
- **WHEN** the stop commits and the attempt later finishes
- **THEN** `run.cancel_requested` is committed at stop time with statusBefore/statusAfter
- **AND** `run.canceled` is committed at terminal time with statusBefore/statusAfter
- **AND** replaying the same stop request adds neither twice

#### Scenario: terminal outcome is path-specific
- **GIVEN** a queued Run, a running Run with no attempt row, and a canceling Run with an expired attempt
- **WHEN** one stop terminalizes all three
- **THEN** outcomes are `queued_canceled`, `attempt_missing`, and `attempt_expired`
- **AND** each gets exactly one `run.canceled` with its own statusBefore/statusAfter

#### Scenario: abandoned and terminal attempts are not live
- **GIVEN** an abandoned attempt with an unexpired lease, a settled attempt on a non-terminal Run, and a recovery sweep over an expired attempt
- **WHEN** they are terminalized
- **THEN** outcomes are `attempt_abandoned`, `attempt_terminal`, and `recovered` by the ordered table
- **AND** recovery outcome takes precedence over the expired attempt

#### Scenario: spawn timeout outranks recovery
- **GIVEN** an unstarted spawn placeholder with no first input
- **WHEN** recovery sweep terminalizes it
- **THEN** its outcome is `spawn_timeout`, not `recovered`
- **AND** the spawn-specific row is evaluated before the recovery row

#### Scenario: pre-terminalization snapshot sets the outcome
- **GIVEN** a stop target's attempt is running with an expired lease, then the stop marks it abandoned
- **WHEN** `run.canceled` is written
- **THEN** outcome is `attempt_expired` from the pre-mutation snapshot, not `attempt_abandoned`
- **AND** Finish on a live running attempt with an expired lease still yields `attempt_canceled`

#### Scenario: release abandons a live canceling attempt
- **GIVEN** a canceling Run still has a live running attempt and Release is called
- **WHEN** Release commits
- **THEN** the attempt becomes abandoned and Run becomes canceled in the same transaction
- **AND** `run.canceled` outcome is `attempt_abandoned`; Run does not remain canceling
- **AND** if it was head, the successor queue row is promoted or the head is cleared

### Requirement: Cancel event payloads are attempt-conditional

`run.canceled` MUST carry run/task and statusBefore/After. `attemptId` appears only when an applicable attempt exists; genuinely attemptless queued/pending/spawn/recovery/migration omit it. Migration canceled's synthetic attempt is audit-only and omitted; a canceling recovery with expired attempt MAY include it. Stop-triggered events also carry stop id/epoch/scope; recovery/migration omit them. `run.admission_failed` carries run/task, outcome/reason and no attempt.

#### Scenario: attemptless cancel payloads omit attempt
- **GIVEN** genuinely attemptless queued/pending/spawn paths and migration canceled (synthetic audit)
- **WHEN** their `run.canceled` event is written
- **THEN** statusBefore/statusAfter are present and attemptId is absent
- **AND** recovery of a canceling Run with an expired attempt may carry that attemptId

#### Scenario: admission failure payload is attemptless
- **WHEN** `run.admission_failed` is written
- **THEN** it carries run/task, outcome/reason and no attemptId
- **AND** it is distinct from `run.finished`

#### Scenario: release and spawn events use their locked status
- **GIVEN** a Release/abandon terminalizing a canceling Run and a spawn attach/timeout terminalizing a queued placeholder
- **WHEN** their `run.canceled` events are written
- **THEN** Release uses canceling→canceled and spawn uses queued→canceled
- **AND** neither carries stop id or scope

### Requirement: Stop events replay without synthetic merge

Stop events MUST be written to the target Run's session ledger and replayed by SSE in seq order with no synthetic event. They MUST NOT enter the model transcript.

#### Scenario: reconnect replays the stop
- **GIVEN** a client disconnected before a stop event committed
- **WHEN** it reconnects with its last event id
- **THEN** it receives the committed stop event in order
- **AND** no duplicate or synthesized event is emitted

### Requirement: Stop API reports the truth and partial state

Stop endpoints MUST require a durable request id and a route-allowed scope: session routes `session|session_subtree`, run routes `run|root_run`, tenant routes `tenant`; mismatch MUST be 400. 200 means all targets terminal; any canceling is 202 with `cancelWaitMs`. Replay MUST return the same stop id/epoch/targets, keeping `statusBefore/statusAfter` historical while `status/terminal` are re-read current. Open decisions MUST cancel by target run/attempt, not a session-wide sweep.

#### Scenario: all terminal
- **WHEN** a stop cancels only queued/pending targets
- **THEN** the response is 200 with `allTerminal:true` and exact targets
- **AND** no target is reported with a guessed status

#### Scenario: running target still canceling
- **WHEN** a running target has not settled within the wait window
- **THEN** the response is 202 with `status:"canceling"` and `allTerminal:false`
- **AND** only local attempts were awaited; the target remains identifiable for later status reads

#### Scenario: replay reports current truth without rewriting history
- **GIVEN** the first stop response reported a target `statusAfter:"canceling"`
- **WHEN** the same request id is replayed after the Run reaches canceled
- **THEN** `statusBefore/statusAfter` still show the historical stop-time values
- **AND** `status` is `canceled` and `terminal` is true in the replay response

#### Scenario: request id is bound to the route scope
- **WHEN** one request id is replayed on another route, scope or resource id
- **THEN** the call fails with 409 and the original stop is unchanged
- **AND** the idempotency hash includes tenant, route kind, scope kind and resource id

#### Scenario: route and scope mismatch is rejected
- **WHEN** a session route receives `tenant`, a run route receives `session`, or `root_run` names a Run whose `root_run_id` differs
- **THEN** the call fails with 400 `scope_route_mismatch`
- **AND** no stop batch or epoch is created

#### Scenario: external session stop is refused
- **GIVEN** a session is owned by an external backend
- **WHEN** a session or subagent stop targets that session or its subtree
- **THEN** the call fails with 409 `external_session`
- **AND** no stop batch, epoch or run cancel row is created

#### Scenario: subagent cancel maps to child subtree
- **GIVEN** child session C has its own Runs and parent session P also has Runs
- **WHEN** `/v1/subagents/C/cancel` is called twice with the same requestId
- **THEN** both calls return one stop id/epoch targeting C's subtree, not P
- **AND** missing requestId is 400 and reusing it for another child is 409

#### Scenario: run stop only cancels its own approval
- **GIVEN** Run R1 has an open approval and newer Run R2 in the same session has another
- **WHEN** a run-scoped stop targets R1
- **THEN** only R1's approval is canceled
- **AND** R2's approval remains open

### Requirement: Execution identity is typed with no heuristic flags

Run/attempt identity MUST be passed as typed values through kernel, worker, hooks, tools, subagent/team and plugins. The type MUST NOT contain `Automatic`, `RunGeneration`, `LatchState`, `SkipCancel`, `DurableOnly` or equivalents. Cancellation MUST use durable run/attempt identity, status and cancel rows only. Former `scope.RunID` consumers MUST be audited: Run-scoped facts use RunID, attempt summaries use AttemptID.

#### Scenario: contexts expose both identities
- **WHEN** a worker starts an attempt
- **THEN** hooks, tools and subagent/team calls see typed RunIdentity and AttemptIdentity
- **AND** no field bag or session-keyed map is used for cancellation

#### Scenario: no heuristic symbols remain
- **WHEN** the repository is searched for the prohibited heuristic fields or timestamp pre/post decisions
- **THEN** none exist in the new path
- **AND** the acceptance test fails if one is introduced

### Requirement: CU task identity comes from durable Task identity

`computer_use` MUST derive `command.task_id` from the durable Task identity plus an explicit app/segment; the durable identity MUST win and the model MUST supply only the app segment. A conflicting model-supplied full `task_id` MUST fail with `task_id_conflict`; a missing app segment MUST fail with `task_id_required`. Missing durable identity MUST fail with `task_id_required`; `session_id/run_id/request_id` MUST NOT substitute. The Desk contract v1 wire fields MUST remain unchanged.

#### Scenario: durable task wins over model
- **GIVEN** the attempt has durable Task T and the model supplies a different task id
- **WHEN** the CU adapter injects identity
- **THEN** it returns `task_id_conflict` without calling Desk
- **AND** no session/run/request id is used

#### Scenario: missing app segment fails closed
- **GIVEN** the attempt has durable Task T but no app segment
- **WHEN** the CU adapter injects identity
- **THEN** it returns `task_id_required` without calling Desk
- **AND** it does not send a partial task id

#### Scenario: composed task id over 128 fails closed
- **GIVEN** `task_id + "/" + app-segment` exceeds 128 characters
- **WHEN** the CU adapter injects identity
- **THEN** it returns `task_id_required` without truncating or hashing
- **AND** Desk is not called

### Requirement: CU single-task env fallback is explicit

`DESK_CU_TASK_ID` MUST be used only in an explicitly configured single-task deployment. Outside it, a missing durable Task MUST fail closed; inside it, the env value supplies the single task identity but MUST NOT override a present durable Task.

#### Scenario: missing identity fails closed
- **WHEN** no durable Task identity exists and the deployment is not single-task
- **THEN** the adapter rejects with `task_id_required`
- **AND** Desk is not called

### Requirement: CU logical action idempotency is ledgered

CU dispatch MUST persist one ledger row per `(task_id, logical_action_id)` with key/state/owner lease/fingerprint before a side-effect command. Keys derive from task/action, never content/random/time. A supplied key MUST look up `(tenant_id, key)` first and reuse that row/action; otherwise `(task_id, logical_action_id)` or mint. Timeout/disconnect/crash leave `unknown`; recovery marks only own/expired rows and MUST NOT auto-replay; same action reuses key and equal fingerprint or conflicts.

#### Scenario: timeout retry reuses the key
- **GIVEN** an act command timed out after dispatch
- **WHEN** the same logical action is retried
- **THEN** it sends the original task id and idempotency key
- **AND** the ledger records the same logical action

#### Scenario: new tool call echoing an old key reuses the action
- **GIVEN** a timed-out action has ledger key K
- **WHEN** the model retries with a new tool-call id but echoes K
- **THEN** the lookup by key reuses the original ledger row/logical action
- **AND** no second action or key is created

#### Scenario: restart does not replay unknown
- **GIVEN** the process crashed with an action in dispatched/unknown state and its owner lease expired
- **WHEN** the tool layer restarts
- **THEN** it marks only that owned/expired action unknown and does not resend it automatically
- **AND** a later same-action retry reads the same key

### Requirement: CU ledger owner leases define every hit state

An executing CU dispatch MUST refresh `owner_lease_until`, and every ledger transition MUST CAS on `(owner, owner_epoch)`. Hits MUST be state-specific: a live `prepared`/`dispatched` row returns `in_progress` and never re-dispatches; `succeeded` returns its stored result; `failed` returns its stored failure; `unknown` may be reclaimed once and re-sent only while `resend_count=0`, then returns `action_unresolved`. Recovery MUST NOT replay.

#### Scenario: live owner hit is in progress
- **GIVEN** a ledger row is `prepared` or `dispatched` with a live owner lease
- **WHEN** the same key is used again
- **THEN** the caller receives `in_progress`
- **AND** the owner/state is unchanged and no command is dispatched

#### Scenario: expired dispatched owner becomes unknown
- **GIVEN** a `dispatched` row's owner lease expired
- **WHEN** recovery or another worker inspects it
- **THEN** the row is CAS-marked `unknown` and no command is resent
- **AND** one same-key retry may take ownership with `resend_count=1`
- **AND** a further same-key retry returns `action_unresolved` without re-sending

#### Scenario: terminal hits do not resend
- **GIVEN** a ledger row is `succeeded` or `failed`
- **WHEN** a caller reuses its key
- **THEN** `succeeded` returns the stored result and `failed` returns the stored failure
- **AND** neither state resends the command or resets the row implicitly
- **AND** an explicit same-key failed retry is bounded by `resend_count <= 1`, then `action_unresolved`

#### Scenario: payloads and leases are state-bound
- **GIVEN** a ledger row is prepared, dispatched, succeeded or failed
- **WHEN** the row is read or transitioned
- **THEN** only `succeeded` carries a non-empty result payload and only `failed` carries a non-empty failure payload
- **AND** prepared/dispatched rows have a non-null owner lease; null counts as expired

### Requirement: Migration preserves truth and session projections

Legacy per-session `runs` MUST migrate to Run/Attempt/Queue. Legacy `done/failed` keep status; `pending/running/queued` MUST become terminal `canceled` with a reopen reason. Cursor, read watermark, pending input, group/queue and loadout MUST be preserved; `attempt_count` MUST preserve the legacy count and one synthetic attempt MUST represent the legacy row. Session list/summary MUST use `head_run_id`/`last_run_id`; old interrupted sessions MUST show canceled and MUST NOT duplicate.

#### Scenario: old interrupted session is canceled once
- **GIVEN** a legacy session row is running/pending at migration
- **WHEN** migration commits
- **THEN** exactly one migrated Run is canceled with a reopen reason
- **AND** its `run.canceled` carries statusBefore=pending/running and statusAfter=canceled, outcome=migration
- **AND** the session list shows one canceled row

#### Scenario: legacy done row remains auditable
- **GIVEN** a legacy run row is done
- **WHEN** migration commits
- **THEN** the migrated Run is done with its cursor and attempt metadata
- **AND** its task card is present and no synthetic `run.finished` is written

### Requirement: Migration reuses legacy cards and closes orphan decisions

Migration MUST reuse any existing card of a session, including a legacy child card, as its active Task and MUST NOT mint a second initial card. Legacy open decisions/provenance lacking `run_id` MUST be closed as expired with audit reason `migration:no_run_identity`; post-migration writes MUST carry a Run id. A legacy child session MUST end with exactly one active card.

#### Scenario: legacy child session keeps its card
- **GIVEN** a legacy child session already has a child card
- **WHEN** migration ensures task cards
- **THEN** that card becomes `active_task_id` and no new initial card is minted
- **AND** the child session has exactly one active card

#### Scenario: legacy open decision is expired
- **GIVEN** an open approval/decision row has no `run_id` at migration
- **WHEN** migration commits
- **THEN** it is closed as expired with `migration:no_run_identity`
- **AND** it is not rebound to an arbitrary migrated Run

### Requirement: New lifecycle tables are tenant-isolated and ready

Every new lifecycle table and new column MUST be registered in tenant RLS, readiness and SQLite tenant guards. Status/kind/queue-reason MUST have closed CHECK vocabularies; active Run/Attempt MUST have partial unique indexes. A backend missing a required table or column MUST fail readiness; no legacy fallback.

#### Scenario: cross-tenant stop isolation
- **WHEN** a tenant stops its Runs
- **THEN** another tenant's stop epochs, runs, attempts and cancels are untouched
- **AND** RLS returns zero foreign rows

#### Scenario: missing schema fails readiness
- **WHEN** a required new table or column is absent
- **THEN** readiness fails with the missing object
- **AND** no legacy fallback path is used

### Requirement: Run and Task history retention is bounded

Non-terminal Runs and Attempts MUST NOT be pruned. Terminal Runs/Attempts/`run_cancels` MUST be pruned after an audit window (default 90 days, minimum 30). A stop batch and its `run_cancels` MUST be deleted together when its target Runs are old enough; referenced rows MUST be retained. Pruning MUST clear session pointers. `tenant_stop_epochs` MUST NOT be pruned. Stop request-id idempotency holds while the batch exists; Task cards/ledger MUST NOT be deleted with a Run.

#### Scenario: old terminal history is pruned
- **GIVEN** a terminal Run is older than the retention window, has no unpruned descendant, and is not referenced by a live batch
- **WHEN** the retention job runs
- **THEN** the Run, its attempts and cancels are removed in FK order
- **AND** session pointers to them are cleared

#### Scenario: active work is never pruned
- **GIVEN** a pending/running/canceling Run of any age
- **WHEN** the retention job runs
- **THEN** it is retained
- **AND** its task card and ledger remain readable

### Requirement: Retention cleanup is bounded and drains in production

Each cleanup transaction MUST process at most its `BatchSize` Runs, including any old stop-batch target/scope cluster it expands, and MUST return a continuation (`HasMore`/cursor). The production sweep MUST repeat pages per tenant until drained or its per-sweep page cap is reached, and a guarded or deferred seed page MUST NOT starve later expired Runs.

#### Scenario: guarded oldest page does not starve later history
- **GIVEN** an oldest page of expired terminal Runs is guarded and later expired terminal Runs exist beyond it
- **WHEN** the production retention sweep runs with a `BatchSize` smaller than the backlog
- **THEN** the transaction still processes at most `BatchSize` Runs and returns a continuation
- **AND** the sweep advances past the guarded page and prunes the later expired Runs

#### Scenario: oversized old stop batch is deferred not expanded
- **GIVEN** an old stop batch whose target+scope cluster exceeds the transaction `BatchSize` budget
- **WHEN** retention reaches the batch
- **THEN** the batch and its Runs are left untouched and the batch is reported deferred
- **AND** no transaction locks or prunes more than `BatchSize` Runs

### Requirement: Retention preserves queue and reference integrity

Pruning MUST delete `session_run_queue` rows before the Run (FK has no cascade) and test that order. A Run referenced by another surviving Run (`run_id <> R`, including terminal Runs in the audit window) via `parent_run_id`/`root_run_id`, or by a retained batch through `run_cancels` or its `scope_run_id`, MUST be retained; pointers MUST NOT be cleared/remapped. Every batch, even empty or with `scope_run_id` NULL, MUST keep idempotency for `max(stopReplayWindow,24h)`.

#### Scenario: top-level self-root does not block pruning
- **GIVEN** an old terminal top-level Run has `root_run_id` equal to itself and no other Run references it
- **WHEN** retention prunes it
- **THEN** the self-reference is excluded and the Run is pruned
- **AND** its queue rows and attempts are removed in FK order

#### Scenario: retained batch scope Run survives
- **GIVEN** a run-scoped stop on a terminal Run produced an empty batch whose `scope_run_id` points at it
- **WHEN** retention considers that Run while the batch is still retained
- **THEN** the Run and its queue/attempts are retained as one cluster
- **AND** no `stop_batches.scope_run_id` FK dangles

#### Scenario: queue rows are removed before the run
- **GIVEN** a terminal Run past retention has queued/promoted/canceled queue rows
- **WHEN** the retention job prunes it
- **THEN** those queue rows are deleted before the Run in the same transaction
- **AND** deleting the Run first fails the FK-order test

#### Scenario: referenced root survives
- **GIVEN** a child later turn keeps `root_run_id` pointing at a spawn root but has `parent_run_id=NULL`
- **WHEN** retention considers deleting that root
- **THEN** the root is retained while the child Run survives
- **AND** no surviving `root_run_id` dangles

#### Scenario: retained root keeps its whole cluster
- **GIVEN** the retained root still has queue rows and attempts
- **WHEN** the retention job skips the root
- **THEN** its queue rows, attempts and cancels are not deleted first
- **AND** no partial cluster is left behind

#### Scenario: empty stop batch keeps replay identity
- **GIVEN** a stop batch has no targets or no `scope_run_id`
- **WHEN** the same request id is replayed inside the minimum window
- **THEN** it returns the original stop id and epoch
- **AND** retention has not deleted the batch early
