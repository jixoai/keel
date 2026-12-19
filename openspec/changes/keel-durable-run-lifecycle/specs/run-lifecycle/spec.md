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
- **THEN** the input path creates a successor card with `parent_task_id = T.task_id` and rotates `active_task_id`
- **AND** the successor is not a second initial card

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
- **AND** a crash cannot leave the message without a Run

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

### Requirement: Run granularity is one accepted input or fact

One accepted `user.message`, trigger fire, subagent/team child first input, or standalone compaction execution MUST produce exactly one Run. Guide input MUST join an active `pending|running` Run without creating a Run; guide that cannot join MUST take queue semantics and create a Run. Queue input MUST create a new `queued` Run when an active Run exists, or a `pending` Run when none exists.

#### Scenario: guide joins and queue follows
- **GIVEN** Run R is running in session S
- **WHEN** a guide message and then a queue message are accepted
- **THEN** the guide joins R without a new Run
- **AND** the queue message creates a distinct queued Run in S's queue

### Requirement: A session has one active Run and a durable FIFO queue

A session MUST have at most one active Run (`pending|running|canceling`) and one active Attempt. `sessions.active_run_id` MUST point at it; additional Runs MUST be in `session_run_queue` with a per-session increasing `seq`. Promotion MUST be in the same transaction that terminalizes the active Run, set the queue row `promoted` and the Run `pending`. `queued` Runs MUST NOT be claimable or hold a slot.

#### Scenario: rapid messages keep order
- **GIVEN** session S has a pending Run R1 and no active attempt
- **WHEN** two more queue inputs are accepted
- **THEN** R2 and R3 are queued in arrival order behind R1
- **AND** only R1 is claimable until it reaches a terminal state

#### Scenario: promotion is atomic with settlement
- **WHEN** active Run R1 reaches done/failed/canceled
- **THEN** the same transaction clears `active_run_id`, promotes the queue head to pending
- **AND** no second Run becomes active or claimable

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

Descendant Runs MUST record immutable `parent_run_id` and `root_run_id` at creation. A session's lineage pointers (`lineage_root_run_id`, `spawn_parent_run_id`, `spawn_root_run_id`) MUST be persisted before a child session's first Run, so cross-process and post-restart spawning does not depend on memory. Fork MUST NOT inherit spawn lineage.

#### Scenario: restart recovers spawn lineage
- **GIVEN** a child session was spawned and the process died before its first Run
- **WHEN** a new process creates the child's first Run
- **THEN** it reads the persisted spawn parent/root and fills lineage
- **AND** no ambient in-process RunScope is required

#### Scenario: descendants inherit the frozen root
- **GIVEN** a Run R in session S spawns a child session
- **WHEN** the child's first Run is created
- **THEN** its `parent_run_id` is R and its `root_run_id` is R's root
- **AND** no lineage is inferred from the current session snapshot

### Requirement: Stop scopes are explicit

Stop scopes MUST be exactly `run`, `root_run`, `session`, `session_subtree` and `tenant`. `session` MUST contain only that session's Runs; `session_subtree` MUST seed from the scope session's Runs and traverse durable `parent_run_id` links (bounded) to cover that session and descendants without parent or siblings; over-limit MUST fail closed. Targeting MUST use stored lineage and status only.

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

### Requirement: Stop epoch is linearized with Run creation

A per-tenant `tenant_stop_epochs` row MUST exist before Run creation and never be deleted. Run creation MUST share-lock it and read the epoch before inserting the Run; BeginStop MUST exclusive-lock and increment it in one atomic upsert. PostgreSQL creation MUST use `FOR SHARE`; stop MUST use `INSERT ... ON CONFLICT DO UPDATE ... RETURNING` under `READ COMMITTED`. Pre-batch Runs MUST have `created_epoch < E`; post-batch Runs MUST have `created_epoch >= E` and MUST NOT be targeted.

#### Scenario: create first, stop sees the run
- **GIVEN** a Run creation transaction holds the epoch shared lock at E0
- **WHEN** BeginStop waits for the shared lock, then commits epoch E0+1
- **THEN** the stop sees the committed Run and may target it

#### Scenario: stop first, create reads the new epoch
- **GIVEN** BeginStop holds the epoch exclusive lock and has incremented to E
- **WHEN** a Run creation waits, then reads the epoch after commit
- **THEN** it inserts `created_epoch = E`
- **AND** the new Run is not in that stop's targets

### Requirement: SQLite stop and Run creation serialize

On SQLite, BeginStop and every Run creation/input-append transaction MUST use `BEGIN IMMEDIATE` with bounded busy retry, so epoch read and Run insert happen under one write lock. A deferred transaction MUST NOT read the epoch and later upgrade; a failed upgrade MUST roll back and retry the whole transaction.

#### Scenario: SQLite serializes both directions
- **WHEN** stop and Run creation run on two SQLite connections
- **THEN** `BEGIN IMMEDIATE` serializes them with no read-old-epoch upgrade window
- **AND** the same pre/post invariants hold

### Requirement: Stop targets are selected and mutated under one lock

`BeginStop` MUST select and mutate targets in one transaction. Run selection MUST be a conditional `UPDATE ... RETURNING`; attempt selection MUST be `SELECT ... FOR UPDATE` followed by a status-predicated update in the same transaction. Targets MUST come from affected rows, never an unlocked snapshot. Sessions MUST be locked in `(tenant_id, session_id)` order, Runs in `(tenant_id, run_id)` order, attempts in `(tenant_id, attempt_id)` order. Terminal Runs MUST NOT be targets.

#### Scenario: claim interleaving cannot escape
- **GIVEN** a pending Run is being claimed concurrently with BeginStop
- **WHEN** either acquires the Run row first
- **THEN** claim-before-stop yields a running target set to canceling
- **AND** stop-before-claim leaves a canceled Run that the claim predicate cannot select

#### Scenario: targets come from the affected rows
- **GIVEN** a Run settles between scope resolution and the target update
- **WHEN** BeginStop applies its conditional update
- **THEN** the settled Run matches no target update
- **AND** the returned target list contains no terminal Run

### Requirement: Stop target status mapping is exact

`queued|pending` targets MUST become terminal `canceled`; `running` targets with a live attempt MUST become `canceling` with a `run_cancels` row; `running` targets without a live/expired attempt MUST become `canceled` with the old attempt `abandoned`. Already `canceling` targets MUST follow the same live-attempt rule. Stop-terminalized attempts MUST become `abandoned`; Finish-terminalized attempts MUST become `canceled`. Targets MUST carry the exact status at commit.

#### Scenario: queued and running targets get exact status
- **GIVEN** queued Run Q and running Run R with a live attempt belong to the stop scope
- **WHEN** BeginStop commits
- **THEN** the returned targets identify Q as canceled and R as canceling with its attempt id
- **AND** no target status is guessed from timestamps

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

`Finish` MUST be the only path that writes `run.finished`, in the same transaction that settles the Run. It MUST lock session, Run and attempt, verify the attempt fence, and choose the final status: `canceled` on cancel state; `done` on success; `pending` for a retriable failure or unread guide; `failed` on exhausted budget. A canceled Run's live attempt MUST end `canceled`; an attempt already abandoned MUST stay `abandoned`; neither may retry.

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

### Requirement: run.finished is attempt-scoped and idempotent

`run.finished` MUST carry `run_id`, `attempt_id` and `task_id`, MUST be idempotent by `attempt_id`, and MUST NOT use a random attempt-local run id as its key. A completion checkpoint MUST be skipped for canceled attempts and MUST be idempotent by attempt.

#### Scenario: finish replay is idempotent
- **WHEN** the same attempt calls Finish twice
- **THEN** only one `run.finished` exists for that attempt
- **AND** the second call reports the settled result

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

A `canceling` Run with no active attempt or all attempt leases expired MUST be terminalized `canceled` by recovery, with old attempts `abandoned`, `run.canceled` written, `active_run_id` cleared, slot released and queue promoted. The sweep MUST be idempotent across workers. Recovery MUST NOT resume canceled/canceling Runs; normal interrupted Runs resume as a new attempt of the same Run/Task.

#### Scenario: kill -9 after stop converges
- **GIVEN** a stop marked Run R canceling and the worker died
- **WHEN** the recovery sweep runs
- **THEN** R becomes canceled with its old attempt abandoned
- **AND** the group slot is released and the next queued Run is promoted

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

The registry MUST include `run.cancel_requested` and `run.canceled`. `run.cancel_requested` MUST be written once per target that remains canceling with a live attempt, in the stop transaction, with key `stop-run:<stop_id>:<run_id>`. `run.canceled` MUST be written once per Run at terminal canceled, including queued/pending Runs without an attempt, with key `run-canceled:<run_id>`. Payloads MUST carry stop/epoch/run/attempt/task/status/reason as applicable.

#### Scenario: queued target gets a terminal event without an attempt
- **GIVEN** a queued Run has no attempt
- **WHEN** a stop cancels it
- **THEN** its session ledger receives one `run.canceled` with stop id and epoch
- **AND** no attempt id is fabricated

#### Scenario: running target gets requested then terminal
- **GIVEN** a running Run with a live attempt is stopped
- **WHEN** the stop commits and the attempt later finishes
- **THEN** `run.cancel_requested` is committed at stop time
- **AND** `run.canceled` is committed at terminal time
- **AND** replaying the same stop request adds neither twice

### Requirement: Stop events replay without synthetic merge

Stop events MUST be written to the target Run's session ledger and replayed by SSE in seq order with no synthetic event. They MUST NOT enter the model transcript.

#### Scenario: reconnect replays the stop
- **GIVEN** a client disconnected before a stop event committed
- **WHEN** it reconnects with its last event id
- **THEN** it receives the committed stop event in order
- **AND** no duplicate or synthesized event is emitted

### Requirement: Stop API reports the truth and partial state

Stop endpoints MUST require a durable request id, translate a session route to an explicit scope, and return `stop_id`, `epoch` and exact targets. 200 MUST mean every target is terminal; any still-canceling target MUST yield 202 with `cancelWaitMs` and per-target status. The server MUST wait only for attempts registered in its process, bounded by the configured timeout. A repeated request id MUST return the same stop id/epoch and target identities, never claiming non-terminal targets stopped.

#### Scenario: all terminal
- **WHEN** a stop cancels only queued/pending targets
- **THEN** the response is 200 with `allTerminal:true` and exact targets
- **AND** no target is reported with a guessed status

#### Scenario: running target still canceling
- **WHEN** a running target has not settled within the wait window
- **THEN** the response is 202 with `status:"canceling"` and `allTerminal:false`
- **AND** the target remains identifiable for later status reads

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

### Requirement: CU single-task env fallback is explicit

`DESK_CU_TASK_ID` MUST be used only in an explicitly configured single-task deployment. Outside it, a missing durable Task MUST fail closed; inside it, the env value supplies the single task identity but MUST NOT override a present durable Task.

#### Scenario: missing identity fails closed
- **WHEN** no durable Task identity exists and the deployment is not single-task
- **THEN** the adapter rejects with `task_id_required`
- **AND** Desk is not called

### Requirement: CU logical action idempotency is ledgered

CU dispatch MUST persist one ledger row per `(task_id, logical_action_id)` with a stable `idempotency_key` and state before a side-effect command. Keys MUST derive from task and logical action identity, never content/random/time. A retry of the same action MUST reuse the key; a new action MUST get a new key. `E_TIMEOUT`, disconnect and crash MUST leave `unknown`; recovery MUST NOT auto-replay; same-action retry reuses the key or fails closed on a conflicting supplied key.

#### Scenario: timeout retry reuses the key
- **GIVEN** an act command timed out after dispatch
- **WHEN** the same logical action is retried
- **THEN** it sends the original task id and idempotency key
- **AND** the ledger records the same logical action

#### Scenario: new action gets a new key
- **WHEN** the model starts a distinct logical action
- **THEN** it receives a distinct stable key
- **AND** it does not inherit the previous action's key

#### Scenario: restart does not replay unknown
- **GIVEN** the process crashed with an action in dispatched/unknown state
- **WHEN** the tool layer restarts
- **THEN** it marks the action unknown and does not resend it automatically
- **AND** a later same-action retry reads the same key

### Requirement: Migration preserves truth and session projections

Legacy per-session `runs` MUST migrate to Run/Attempt/Queue. Legacy `done/failed` keep status; `pending/running/queued` MUST become terminal `canceled` with a reopen reason. Cursor, read watermark, pending input, group/queue and loadout MUST be preserved; `attempt_count` MUST preserve the legacy count and one synthetic attempt MUST represent the legacy row. Session list/summary MUST use `active_run_id`/`last_run_id`; old interrupted sessions MUST show canceled and MUST NOT duplicate.

#### Scenario: old interrupted session is canceled once
- **GIVEN** a legacy session row is running/pending at migration
- **WHEN** migration commits
- **THEN** exactly one migrated Run is canceled with a reopen reason
- **AND** the session list shows one canceled row

#### Scenario: legacy done row remains auditable
- **GIVEN** a legacy run row is done
- **WHEN** migration commits
- **THEN** the migrated Run is done with its cursor and attempt metadata
- **AND** its task card is present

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
