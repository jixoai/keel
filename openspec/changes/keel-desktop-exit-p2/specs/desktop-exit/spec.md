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
work, while the known P2 exceptions still open are superagent provider/join
order, boardSurface.Close, static-plugin closers, the fileStore closed-write
gate, DecisionBroker close callbacks, hooks/triggers WaitGroup joins,
Runtime.Close plugin cleanup, storage manager Store.Close, and bashbridge
Session.Close detach. The teardown MUST NOT claim an exception was joined; the
supervisor's grace remains the last resort. The supervisor's grace MUST outlast
the total deadline, and that grace (not the teardown budget) is the forced-exit
threshold. When the teardown overruns the supervisor's grace, the host MUST
force-terminate the desktop process tree instead of hanging. A normal exit MUST
complete `store.Close` (the SQLite WAL checkpoint) and return status 0; the
forced path is only for a genuinely hung teardown and MUST log `forced=true`. A
second trigger while the first teardown is running MUST be recorded and MUST NOT
start a second teardown.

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

## ADDED Requirements

### Requirement: Detached job work is cancelled and bounded-joined

Detached closer work (a background job's output upload, workspace capture or
terminal write) MUST be cancelled when the closer's bounded wait is spent.
Context-aware job goroutines MUST get a bounded join inside the same teardown
deadline; a goroutine still running at the deadline MUST be recorded as
abandoned (AbandonedJoins counter plus a warning logging live jobs) and the
teardown proceeds. It may still write when the store closes and the host MUST
NOT claim it was joined.

#### Scenario: stuck job goroutine is recorded and abandoned
- **WHEN** a job goroutine ignores cancellation past the deadline
- **THEN** `AbandonedJoins` increments and the warning names the live job count,
  the teardown returns near the deadline, and the store close still runs

#### Scenario: blocked output upload is cancelled
- **WHEN** the upload context is cancelled while the uploader is blocked
- **THEN** `outputSink.Close` returns the bounded head/tail window with the
  cancellation error, the job goroutine joins, and the uploader goroutine is
  not waited on

#### Scenario: job start races close
- **WHEN** a job start finds the manager already closed
- **THEN** the interrupted terminal write runs on the manager flush context
  capped by a short timeout, not an unbounded background context

### Requirement: A forced HTTP close joins in-flight handlers

After `http.Server.Shutdown` times out, the host MUST close the listener's
connections so request contexts cancel, then MUST bounded-join the in-flight
HTTP handlers inside the same teardown deadline before the store close. A
handler still active at the deadline MUST be recorded as abandoned (a warning
with the active count) and the teardown proceeds; the host MUST NOT claim
every handler finished.

#### Scenario: timed-out shutdown with an in-flight handler
- **WHEN** `http.Server.Shutdown` times out while a handler still runs
- **THEN** `Close` drops connections, the host waits for handlers within the
  remaining deadline, an active handler at the deadline is logged with its
  count, and the store still closes without the forced path

### Requirement: Non-context closers are audited

In-process resource closers that cannot accept a context MUST be audited
against their implementation. Closers with a shared deadline or bounded wait
MUST use it and record abandoned work. The teardown MUST NOT describe a
non-context closer as bounded by construction without that audit; the MCP stdio
path is fixed by #418 (producers cancelled; transports closed/unblocked before
bounded joins; stuck work recorded and abandoned).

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
bounded: superagent provider/join order, boardSurface.Close, static-plugin
closers, fileStore closed-write gate, DecisionBroker close callbacks,
hooks/triggers joins, Runtime.Close plugin cleanup, storage manager Store.Close,
and bashbridge Session.Close detach.

#### Scenario: known exception remains visible
- **WHEN** a listed non-context closer runs during teardown
- **THEN** it is treated as a P2 exception rather than bounded by construction,
  and the supervisor grace is the only remaining upper bound
