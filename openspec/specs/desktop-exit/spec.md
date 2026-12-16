# desktop-exit Specification

## Purpose
Keel 桌面产品的「退出」语义：托盘「退出 Keel」必须结束整个产品——原生窗口、持有
server/storage/worker 的 Go host，以及它们派生的全部进程——在有界时间内，不留孤儿进程、
监听或端口。协议由 native 客户端向 host 的一次显式请求、加上 host 对客户端退出的观察组成，
任一方向失败都仍然结束产品。Windows 用 Job Object 约束桌面子树；serve/daemon 部署没有该
路由，tenant 凭据永远不能结束别人的进程。

## Requirements

### Requirement: Tray quit ends the product

The packaged desktop app SHALL treat the tray's "退出 Keel", the platform quit
key and the Dock's Quit as a product exit: the native client MUST ask its host
to stop before quitting itself, and the host MUST stop the server, the worker
and the recovery supervisor in that order, release the listener, and terminate
the native client subtree. The tray's interaction design (menu items, icon,
wake shortcut, close-to-hide) MUST NOT change.

#### Scenario: tray quit on Windows
- **WHEN** the reader chooses 退出 Keel from the tray
- **THEN** the native client posts the host exit request, the host drains and
  stops the server, releases the listener and terminates the native subtree
- **AND** no `Keel.exe`, `keel.exe` or WebView2 helper remains
- **AND** a fresh start immediately afterwards succeeds with no lock conflict

#### Scenario: quit key and Dock Quit
- **WHEN** the reader presses the platform quit key or chooses Quit from the
  Dock or application menu
- **THEN** the same exit request runs, not only the window's teardown

### Requirement: The exit request is token-authoritative and host-scoped

The host MUST accept `POST /v1/runtime/shutdown` only when three conditions
hold: the request carries the per-launch capability the launcher exported to
the native client, the transport peer is loopback, and this process was
started by the desktop launcher. A missing or wrong token MUST answer 401 and
MUST NOT start any teardown. A deployment without a desktop (a `keel serve`,
`keel daemon` or browser-fallback launch) MUST answer 503 on the route, so a
tenant credential can never end a process it does not own. The capability
MUST be regenerated every launch, MUST travel in the child's environment (never
argv, a URL or disk), and MUST NOT be logged. The capability IS the product
exit right for that launch: presenting it over the loopback transport
authorizes ending this host with no account session, and it grants nothing
else (no tenant read/write, no reuse across launches).

#### Scenario: bad token
- **WHEN** a request presents a missing or wrong token
- **THEN** the route answers 401 and no shutdown begins

#### Scenario: non-loopback caller
- **WHEN** a request arrives over a non-loopback peer, even with a leaked token
- **THEN** the route answers 403 and no shutdown begins

#### Scenario: server or daemon deployment
- **WHEN** a `keel serve` or `keel daemon` process receives the route
- **THEN** it answers 503 and keeps running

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

### Requirement: One teardown, two authenticated triggers

Besides the native client's token request, the desktop host MUST accept
`POST /v1/runtime/stop` from the same teardown: the in-place upgrade
(docs: distribution spec) and `keel stop` end the product through it. That
route MUST be authoritative by the operator credential, and a locally owned
desktop instance MUST additionally accept a loopback caller without
`KEEL_ADMIN_KEY`. Both routes MUST call the same internal exit request
(differing only in the logged source, `native-request` versus
`operator-stop`) and MUST NOT run a second, parallel teardown. A deployment
that wires no stop path (`keel serve`, `keel daemon`) MUST answer 501 on
`/v1/runtime/stop` and 503 on `/v1/runtime/shutdown`.

#### Scenario: upgrade stops the desktop instance
- **WHEN** a downloaded newer binary (or `keel stop`) posts `/v1/runtime/stop`
  to a locally owned desktop instance over loopback
- **THEN** one shutdown drain begins and the same teardown runs as a tray quit,
  logged with the operator trigger

#### Scenario: stop and quit race
- **WHEN** a stop request and the native client's exit request arrive during
  one teardown
- **THEN** exactly one teardown runs and the duplicate is logged with both
  sources

### Requirement: Either direction of failure still ends the product

The host MUST observe the native client's exit and treat it as the same trigger:
a tray quit that never reached the HTTP route (a crash, a kill, a racing
request) MUST still stop the host. Conversely, when serve returns for any other
reason (a host signal, an update relaunch, a failed start), the host MUST
terminate the native client after a short grace instead of leaving a window with
no server. A native client that finishes launching after the exit started MUST
be terminated, not attached.

#### Scenario: client crashes before requesting
- **WHEN** the native client process ends without posting the request
- **THEN** the host stops and logs the trigger as the observed child exit

#### Scenario: host stops first
- **WHEN** the host's serve loop returns without a deskop exit request
- **THEN** the native client is asked to leave and terminated after the grace
  instead of being orphaned in the other direction

#### Scenario: late launch
- **WHEN** the client finishes launching after the exit already started
- **THEN** it is terminated instead of being attached to a stopping host

### Requirement: Windows confines the desktop subtree to a Job Object

On Windows the launcher MUST create a Job Object with
`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, assign the native client to it immediately
after the client starts, and close the handle once the client exited or was
terminated. Closing the last handle MUST terminate every process still in the
job, including WebView2 and renderer children the host never observed. The
force path MUST terminate the job before signalling the client's process group.
The host itself and its detached self-update helper MUST NOT join the job: the
update helper must outlive the host to replace its binary.

#### Scenario: host killed while the client runs
- **WHEN** the host process ends without running its exit teardown
- **THEN** closing the job handle terminates the client and its WebView2
  helpers

#### Scenario: update relaunch
- **WHEN** an update relaunch replaces the host binary
- **THEN** the detached update helper survives, and only the native client
  subtree was in the job

### Requirement: Exit diagnostics are observable

The host MUST log the trigger (`native-request`, `native-exit`,
`serve-returned`), the ordered steps with elapsed time, the timeout with the
budget it exceeded, and any duplicate trigger with the first source. The log
MUST be emitted through the existing credential-redacting handler.

#### Scenario: diagnosing a future orphan
- **WHEN** an operator reads the host log after a quit
- **THEN** the trigger, every ordered step and any forced termination are
  visible with sources and durations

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
