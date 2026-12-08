# Proposal: keel-upgrade-in-place

## Why

A downloaded Windows `keel.exe` refuses to start over a running instance:

```
keel start: move old runtime aside: rename C:\Users\gaube\.keel\runtime\0.11.0\client
C:\Users\gaube\.keel\runtime\0.11.0\client.old-86976: The process cannot access the file
because it is being used by another process.
```

The old `client/` (which holds the running `Keel.exe` and `bundle.nshc`) is open,
so `ensureRuntime`'s "rename the old runtime aside" step fails and the upgrade
stops. Windows holds an image file open for the life of its process, so any
attempt to replace a runtime directory under a running app fails the same way.

The issue asks for the in-app update's sequence: a downloaded binary must first
find the instance serving its own `KEEL_HOME`, ask the reader, stop it, wait for
the process and port to be released, install, and restart. It must not silently
replace (or delete) a live instance's runtime.

Fixes: jixoai/keel#74. Owner evidence: Windows runtime acceptance in #8.

## What Changes

### Detection reuses the running instance's own facts

`/v1/health` gains two optional fields: `homeId` (the absolute, cleaned
`KEEL_HOME`) and `version`. A `keel start` (and a bare `keel`) probes
`/v1/health` at its address before touching the runtime directory:

- no answer → normal first start;
- same home and this binary's runtime already installed → reuse: report the
running instance, open its UI, install nothing (no second server, no pointless
rename);
- a different home → refuse to stop another install's server;
- same home, older runtime → the upgrade path below.

There is no second fact source: health, the runtime control routes, the drain
and the pid are all the process's existing public surface.

### Confirmation and non-interactive policy

- An interactive terminal gets one explicit question naming the running
  version/pid/address and saying the window closes and the new version starts.
  The default is **No**; declining changes nothing.
- `--yes` answers that question ahead of time (the non-interactive upgrade
  switch).
- A double-click or any run without a terminal, without `--yes`, **refuses**
  and prints the manual sequence (`关闭托盘 退出 Keel` → run again, or
  `keel start --yes`). A window-less host raises the same text as a native
  dialog (Windows message box, macOS `osascript`) and still refuses if nobody
  answers.

### Graceful stop, then wait for the release

`POST /v1/runtime/stop` begins a **shutdown** drain (SSE clients flush, new
writes answer 503) and acknowledges before the host ends the process, so the
caller never sees a dropped connection. A desktop instance (`LocallyOwned`)
accepts a loopback caller without `KEEL_ADMIN_KEY` (there is no operator key to
configure); a daemon/multi-tenant deployment keeps the operator key and answers
501 when it has no stop path. For an older peer that predates the route, the
stop falls back to the pid `/v1/health` reports (SIGTERM on Unix; on Windows,
termination, which the crash-safe ledger already recovers from).

The upgrade then waits (bounded, 30s) until the health probe stops answering,
the pid is dead **and** the address no longer accepts connections — a timeout
names the pid and the retry command.

`keel stop` exposes the same contract for an operator or script.

### Install keeps the old tree and names the lock

`replaceDir` moves the old tree to `<dir>.previous` (one generation kept for
rollback) instead of `<dir>.old-<pid>` that was deleted after a happy path. A
rename that fails because a file is open is retried a bounded number of times
(the native client may still be exiting). On final failure the error names the
directory, the rename target and **the pid + image path holding it**
(`holdersOfRuntimeDir` walks the Windows process table and resolves each
process image; other platforms report no holders, where renames cannot be
blocked this way). The old tree is never deleted, so the same command resumes
after the holder exits; a failed install rename restores the old tree instead
of leaving it aside.

The processes still holding the runtime directory after the stop (the native
client that outlived the server) are ended before the install, so the retry
loop is not fighting a lock the wait cannot observe.

### Lifecycle: the window owns the server

The native client's exit now ends the desktop server (through the same drain a
SIGTERM uses), and the desktop stop channel (`POST /v1/runtime/stop`) ends it
too. Previously closing `Keel.exe` left a headless server holding the runtime
directory — the precondition for the reported failure. The in-app update path
is unchanged: it stages, replaces and relaunches exactly as before.

### Five states, one wording

`running` → `waiting-for-exit` → `installing` → `success` / `failed-retryable`,
printed as `keel start: <state>: <detail>` and reused verbatim in the native
dialog. The failure text names the holder and the command that resumes.

## Impact

- `cmd/keel/upgrade.go` (new): detection, confirmation, stop, wait, install,
  the five states and `keel stop`.
- `cmd/keel/upgrade_windows.go` / `upgrade_unix.go` (new): process liveness and
  termination, native confirm, the holder scan and the lock classification.
- `cmd/keel/bundle.go`: `replaceDir`/`moveAsideDir` (rollback backup, bounded
  retry, diagnosable lock error) and the rename/holder/lock seams.
- `cmd/keel/start.go`, `cmd/keel/main.go`: the preflight before `ensureRuntime`,
  `--yes`/`--no-open`, the stop channel, the native-client exit watcher, and
  `keel stop`.
- `cmd/keel/serve.go`: `LocalDesktop`/`StopRequested`/`OnStopRequest` and the
  health/stop wiring.
- `internal/httpapi`: `/v1/health` identity fields, `POST /v1/runtime/stop`,
  loopback local-admin for the stop route on a `LocallyOwned` instance.
- `internal/accessgate/matrix.go`: the stop route as operator mode.
- No wire change to sessions/events/runs; no new storage; no new dependency.

## Verified / unverified

The state machine (detect → confirm/refuse → stop → wait → install → retry),
the refusal's non-destructiveness, the same-home reuse, the foreign-home
refusal, and the lock diagnostic/retry now run on any OS with a fake sharing
violation. A real Windows file lock on a live `Keel.exe` (`move old runtime
aside` on a running app) cannot be reproduced on this darwin machine; it is
listed as a CI/real-machine gap and is not claimed verified.
