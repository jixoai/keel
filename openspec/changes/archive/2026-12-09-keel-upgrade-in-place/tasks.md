# Tasks: keel-upgrade-in-place

## 1. Running-instance detection (one fact source)

- [x] 1.1 `/v1/health` reports optional `homeId` (absolute cleaned `KEEL_HOME`)
      and `version`; empty values are omitted so an older peer and an embedder
      answer the same shape.
- [x] 1.2 `keel start` (and a bare `keel`) probes `/v1/health` before
      `ensureRuntime`; no answer is a normal first start.
- [x] 1.3 Same home + this binary's runtime already installed (markers match,
      read-only check) → reuse: report the running instance, open its UI,
      install nothing.
- [x] 1.4 A different `homeId` → refuse; the instance is not this binary's to
      stop.

## 2. Confirmation and the non-interactive policy

- [x] 2.1 Terminal: one y/N prompt naming version, pid and address; the default
      is No and declining leaves the instance and runtime untouched.
- [x] 2.2 `--yes` skips the prompt (the non-interactive upgrade switch);
      `--no-open` still suppresses the window/browser.
- [x] 2.3 A double-click or any run without a terminal and without `--yes`
      refuses with the manual sequence and `--yes`, instead of replacing a live
      runtime.
- [x] 2.4 A window-less host shows the same question as a native dialog
      (Windows message box, macOS `osascript`), and a missing/unanswered dialog
      is a refusal.

## 3. Graceful stop → wait → install

- [x] 3.1 `POST /v1/runtime/stop` begins a shutdown drain, acknowledges, then
      calls the host stop; a deployment without a stop path answers 501.
- [x] 3.2 A `LocallyOwned` desktop instance accepts a loopback caller without
      `KEEL_ADMIN_KEY`; the same request without local ownership still needs
      the key.
- [x] 3.3 An older peer without the route is stopped through the health pid
      (SIGTERM on Unix, termination on Windows).
- [x] 3.4 The wait is bounded (30s) and requires all three release facts:
      health stops answering, the pid is dead, the port refuses connections.
      A timeout names the pid and the retry command.
- [x] 3.5 `keel stop [--addr]` exposes the same stop/wait contract.
- [x] 3.6 Clients still holding the runtime directory after the stop are ended
      before the install.

## 4. Install: rollback preservation and a diagnosable lock

- [x] 4.1 `replaceDir` keeps exactly one generation at `<dir>.previous` (the
      previous `<dir>.old-<pid>` was deleted on the happy path); stale
      per-pid leftovers are swept.
- [x] 4.2 A rename failure that a lock explains is retried a bounded number of
      times (a native client still exiting); a non-lock failure switches
      target instead of spinning.
- [x] 4.3 On final failure the error names the directory, the rename target and
      the holding pids + image paths; the old tree is untouched and usable, and
      the same command resumes.
- [x] 4.4 A failed install rename restores the old tree instead of leaving it
      aside.
- [x] 4.5 After the install the caller continues into its own start, so the
      reader sees the new version.

## 5. Lifecycle: no orphaned server

- [x] 5.1 The desktop stop channel (`POST /v1/runtime/stop`) ends the serve
      through the same drain a SIGTERM uses.
- [x] 5.2 The launched native client's pid is tracked; its exit ends the
      desktop server, so closing the window no longer leaves a headless
      process holding the runtime directory.
- [x] 5.3 The in-app update path (`internal/selfupdate`) is unchanged.

## 6. Five states, one wording

- [x] 6.1 `running` / `waiting-for-exit` / `installing` / `success` /
      `failed-retryable` are printed as `keel start: <state>: <detail>` and
      reused verbatim by the native dialog.
- [x] 6.2 The failed state names the holder (pid + file) and the command that
      resumes.

## 7. Tests

- [x] 7.1 The preflight state machine: no instance, non-interactive refusal
      (nothing stopped/installed, runtime intact), interactive decline,
      confirmed stop → wait → install → continue with states in order, same-home
      reuse, foreign-home refusal, stop timeout (retryable, no install),
      install lock failure (pid + file + retry text, old tree intact).
- [x] 7.2 Runtime swap with a fake Windows sharing violation: retry → success,
      persistent lock → diagnosable `*runtimeLockedError` with both trees
      intact, failed install rename restores the old tree, first install has
      no backup, stale pid leftovers are swept.
- [x] 7.3 Router: stop begins a shutdown drain and calls the host, a second
      stop is not an error, a missing host answers 501, a loopback local
      instance stops without a key while a non-local one does not, health
      identity is present on a desktop and absent otherwise.
- [x] 7.4 End-to-end against a real listener: `/v1/health` detection, real
      `POST /v1/runtime/stop` + drain, wait sees the closed port, install runs
      with a fake one-shot lock; the refusal negative control leaves the live
      instance answering.
- [x] 7.5 `go test ./cmd/keel -count=1`, `go test ./internal/httpapi
      ./internal/accessgate -count=1`, `go vet ./...`, `gofmt -l`,
      `GOOS=windows GOARCH=amd64 go build ./...` and `go test -c` for the
      Windows test binary.

## 8. Windows real-machine gap

- [ ] 8.1 Real Windows: start an older release, run a newer `keel.exe` with no
      arguments → confirm dialog → old window closes → install with no rename
      error → new version starts. **Not verified on this darwin machine; a
      real `Keel.exe` file lock cannot be reproduced here.** CI covers only
      the modeled state machine.
- [ ] 8.2 Real Windows: decline the dialog → the old instance and its runtime
      keep running. (Modeled by the fake-lock/refusal tests; the OS dialog
      itself is unverified.)
- [ ] 8.3 Real Windows: interrupt the upgrade (kill the new process during
      install), then rerun → it resumes and `<version>.previous` is the usable
      rollback tree.

## 9. Delivery

- [x] 9.1 OpenSpec change (proposal + tasks + specs delta) and archive onto
      the specs.
- [x] 9.2 `docs/RUNBOOK.md` and `docs/RELEASE.md` describe the in-place
      upgrade, the refusal policy and the rollback tree.
- [x] 9.3 Commit with `🤖`, push the branch, open a PR to `main` naming the
      Owner evidence, the implementation, the tests and the Windows gap. The PR
      is not merged here.
