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
- **THEN** the closers cancel and join it inside the same deadline (a blocked
  output upload, workspace capture or terminal write is cancelled at the end of
  the job manager's bounded wait), the store still closes, and the host does not
  take the forced `os.Exit` path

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

### Requirement: MCP stdio transport writes are interruptible

The MCP stdio transport `Send` MUST honor its context deadline/cancellation and
transport close: on streams supporting write deadlines (Unix pipes) it MUST set
a write deadline; where `SetWriteDeadline` is unavailable (Windows pipes) it
MUST use a close/stream watchdog. A canceled/expired context or transport close
MUST unblock a blocked `stdin.Write`, including a second sender waiting behind
it.

#### Scenario: blocked stdin write is interrupted by ctx or close
- **WHEN** an MCP stdio child stays alive without reading stdin and `Send`
  blocks in `stdin.Write`
- **THEN** canceling/expiring the Send context or closing/unblocking the
  transport makes `Send` return promptly on both deadline-capable and
  close-watchdog platforms

### Requirement: MCP service shutdown is ordered and bounded

MCP service shutdown MUST cancel monitor/listen producers, close/unblock
transports before joining them, and bound producer/monitor/client-close joins
inside the caller's teardown deadline (or a documented default bound). Stuck
work at the deadline MUST be recorded (AbandonedJoins counter plus a warning
naming the step) and abandoned. Debounced catalogue refresh goroutines MUST be
tracked by the dispatcher's bounded join. MCP shutdown MUST NOT leave a
wait-forever-then-close inversion.

#### Scenario: blocked write during Runtime.Close
- **WHEN** a blocked Send and a queued debounce refresh exist while
  `Runtime.Close(ctx)` runs with a deadline
- **THEN** shutdown cancels producers, closes/unblocks the transport before the
  bounded join, returns within/near the deadline with zero abandoned joins in
  the normal path, and the helper child process is stopped

#### Scenario: stuck producer is recorded and abandoned
- **WHEN** a tracked monitor/listen/debounce producer does not exit by the
  shared deadline
- **THEN** the corresponding `AbandonedJoins` counter increments with a warning
  naming the active count/step, and the teardown still proceeds and closes the
  remaining work instead of blocking forever
