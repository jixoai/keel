# desktop-exit

## MODIFIED Requirements

### Requirement: The exit is ordered, bounded and idempotent

The host MUST run one ordered teardown: cancel the serve context, drain SSE
streams, stop the worker, shut the HTTP server down, then close stores, plugins
and sidecars in reverse dependency order. Drain, HTTP shutdown and every closer
that accepts a context MUST draw from ONE total deadline whose upper bound
covers all of them (the closer stage included). Work a closer detached from the
run (a background job's output upload, workspace capture or terminal write) MUST
be cancelled once the closer's bounded wait is spent, and the manager MUST join
its context-aware job goroutines within that bound before the store close so no
live writer races the WAL checkpoint.
The store close is the deliberate exception: it is a critical close that still
runs after the deadline is spent, covered by a reserve inside the budget.
Non-context closers MUST be audited against their implementation, not assumed
bounded by construction: the MCP stdio shutdown path (#418) cancels producers,
closes/unblocks transports before bounded joins, and records/abandons stuck
work; the trigger engine (#419) drains in-flight fires before cancelling its
context; the fileStore close gate refuses post-close object/journal writes; the
DecisionBroker close cancels and bounded-joins its timer callbacks; and the
HookBus close bounded-joins its workers and records abandoned handlers. The
known P2 exceptions still open are boardSurface.Close, static-plugin closers,
storage-manager closes (the mount manager and the superagent provider
namespace), and bashbridge Session.Close detach. The teardown MUST NOT claim an
exception was joined; the supervisor's grace remains the last resort. The
supervisor's grace MUST outlast the total deadline, and that grace (not the
teardown budget) is the forced-exit threshold. When the teardown overruns the
supervisor's grace, the host MUST force-terminate the desktop process tree
instead of hanging. A normal exit MUST complete `store.Close` (the SQLite WAL
checkpoint) and return status 0; the forced path is only for a genuinely hung
teardown and MUST log `forced=true`. A second trigger while the first teardown
is running MUST be recorded and MUST NOT start a second teardown.

#### Scenario: normal exit
- **WHEN** the exit request arrives and the server stops inside the total budget
- **THEN** the host logs the ordered steps, closes the store (WAL checkpoint)
  and returns a zero exit status

#### Scenario: in-flight run or background bash job
- **WHEN** a quit arrives while a run or a background bash job is still live
- **THEN** the closers cancel and bounded-join it inside the same deadline (a
  blocked output upload, workspace capture or terminal write is cancelled at
  the end of the job manager's bounded wait), the store still closes, and the
  host does not take the forced `os.Exit` path

#### Scenario: teardown overruns
- **WHEN** the teardown does not stop inside the supervisor's grace
- **THEN** the host logs the timeout and `forced=true`, and force-terminates the
  desktop process tree instead of hanging

#### Scenario: request races the observed exit
- **WHEN** the native client exits while its request is in flight, or the
  host observes the child exit first
- **THEN** exactly one teardown runs and the duplicate is logged with both
  sources

#### Scenario: blocked MCP stdio write during exit
- **WHEN** an MCP stdio child stops reading stdin while a Send is blocked and a
  producer is queued behind it
- **THEN** teardown cancels the monitor/listen producers, closes/unblocks the
  transport before joining, returns near the deadline, records any abandoned
  producer, and stops the child

### Requirement: Non-context closers are audited

In-process resource closers that cannot accept a context MUST be audited
against their implementation. A closer with a shared deadline or bounded wait
MUST use it and record abandoned work. The teardown MUST NOT call a non-context
closer bounded by construction without that audit; MCP stdio (#418), the
trigger drain (#419), the fileStore close gate, the DecisionBroker callback
drain and the HookBus worker join are fixed. The remaining exceptions are
listed below.

#### Scenario: contextless bounded closer finishes inside the closer stage
- **WHEN** a closer that accepts no context has a documented bound
- **THEN** it completes synchronously inside the closer stage before the store
  close and cannot outlive the deadline

#### Scenario: audit gap remains visible
- **WHEN** a non-context closer has no documented bound
- **THEN** it is not claimed bounded by construction and stays listed as an
  open audit item

### Requirement: Known non-context P2 exceptions are tracked

Until fixed, the known P2 exceptions MUST remain listed rather than claimed
bounded: boardSurface.Close, static-plugin closers, storage-manager closes
(the mount manager and the superagent provider namespace), and
bashbridge Session.Close detach.

#### Scenario: known exception remains visible
- **WHEN** a listed non-context closer runs during teardown
- **THEN** it is treated as a P2 exception rather than bounded by construction,
  and the supervisor grace is the only remaining upper bound

## ADDED Requirements

### Requirement: The file store close is a write barrier

`layerfs.Store.Close` MUST synchronize with the object commit point and the
refs journal so `Put`, `PutStatus`, `PutFile`, `Collect`, `Retain`,
`RetainBatch`, `Release` and `ReleaseSession` fail with the typed unavailable
error once close has run; `Collect` MUST NOT reopen the refs journal after
close.

#### Scenario: file store close races an in-flight put
- **WHEN** a Put is spooling while `Store.Close` runs
- **THEN** the Put fails with `ErrUnavailable` and no object becomes visible
  after close

#### Scenario: file store close races a collection
- **WHEN** `Collect` races `Store.Close`
- **THEN** either the collection finishes before close or it is refused, and
  the refs journal is closed (not reopened) when `Close` returns

### Requirement: Decision timeout callbacks are gated by close

A `DecisionBroker` timer callback MUST re-check the closed gate after its read
and before the expiry write; that gate check is the linearization point. A
write whose check passed may complete after `Close` returns; a callback
observing the gate skips the write. `Close` MUST stop the timers, cancel and
bounded-join callbacks within the caller's deadline or its default; a
still-active callback at the budget is recorded as abandoned, while an
expired context with no active callback is not.

#### Scenario: decision timer fires while the broker closes
- **WHEN** a timeout callback is blocked in the store while `Close` runs
- **THEN** the callback's context is cancelled, the callback re-checks the
  closed gate and skips the expiry write, and a callback still blocked at the
  close budget is counted and warned as abandoned

### Requirement: Hook worker close is bounded

`HookBus.Close` MUST keep the cancel-first ordering and MUST bound the worker
join by the caller's teardown deadline (or a documented default). A handler
still running at the budget MUST be recorded as abandoned (counter plus a
warning naming the active handler count) instead of blocking the closer.

#### Scenario: hook handler blocks past the close budget
- **WHEN** a hook handler ignores cancellation past the close budget
- **THEN** `Close` returns near the budget, `AbandonedWorkers` increments, and
  the teardown does not wait without bound

### Requirement: Plugin stop is bounded

`Runtime.Close(ctx)` MUST bound each plugin `Stop` and each declared
`Effect.Stop` callback by the remaining caller budget (or a documented
default) and record an abandoned stop when the callback ignores cancellation;
it MUST NOT wait on `context.WithoutCancel` without a bound. A callback that
returns as the budget expires is not abandoned.

#### Scenario: plugin or effect stop blocks past the close budget
- **WHEN** a plugin `Stop` or `Effect.Stop` callback ignores cancellation past
  its budget
- **THEN** `Runtime.Close` returns near the budget, `AbandonedStops` or
  `AbandonedEffectStops` increments, and the teardown does not wait without
  bound

#### Scenario: sidecar effect honors the caller budget
- **WHEN** the sidecar-process effect receives a 100ms caller budget
- **THEN** its close notification and grace wait end at that budget instead of
  a fixed 2s
