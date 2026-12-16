# desktop-exit

## MODIFIED Requirements

### Requirement: The exit is ordered, bounded and idempotent

The host MUST run one ordered teardown: cancel the serve context, drain SSE
streams, stop the worker, shut the HTTP server down, then close stores, plugins
and sidecars in reverse dependency order. Drain, HTTP shutdown and every
context-aware closer MUST draw from ONE total deadline. Store close still runs
after the deadline inside a reserve. Supervisor grace MUST outlast the deadline
and is the forced threshold; a normal exit MUST complete store.Close with status
0, a forced exit MUST log forced=true, and a duplicate trigger MUST NOT start a
second teardown.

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

### Requirement: Non-context closers are synchronous and bounded

In-process resource closers that cannot accept a context MUST be synchronous and
bounded by construction, so the closer stage never waits on an unbounded close
and the shared total deadline covers every closer.

#### Scenario: contextless closer finishes inside the closer stage
- **WHEN** a closer that accepts no context runs during teardown
- **THEN** it completes synchronously inside the closer stage before the store
  close and cannot outlive the deadline
