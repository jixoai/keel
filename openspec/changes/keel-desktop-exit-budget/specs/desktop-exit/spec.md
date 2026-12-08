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
In-process resource closers that cannot accept a context MUST be synchronous and
bounded by construction. The supervisor's grace MUST outlast the total deadline,
and that grace (not the teardown budget) is the forced-exit threshold. When the
teardown overruns the supervisor's grace, the host MUST force-terminate the
desktop process tree. A normal exit MUST complete `store.Close` (the SQLite WAL
checkpoint) and return status 0; the forced path is only for a genuinely hung
teardown and MUST log `forced=true`. A second trigger while the first teardown
is running MUST be recorded and MUST NOT start a second teardown.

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
