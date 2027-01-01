# Tasks: keel-windows-tray-lnk-launch (#774)

## 1. Root cause and reproduction

- [x] 1.1 Prove the shell read `windows()[0]` before `mount(App)` creates the
      implicit main window: headless desktop probe with the old `shell.ts`
      shows `windows()` empty at install time; after `pressClose()` the list
      is `[]` and `reopen()` does not restore a window (test fails on HEAD).
- [x] 1.2 Confirm the shell must wire the window handle itself: the policy
      applied from the host (`nsh.json` window key) is not what fixed it; only
      post-mount `win.set({ closeOnPress: false })` on the handle passed the
      probe (the manifest path was not separately proven).
- [x] 1.3 Trace the relaunch path: `/v1/health` stays 200 while draining
      (`drainExempt`), so `handleRunningInstance` takes the reuse branch and
      `openExistingInstance` launches a second client that `singleInstance`
      forwards to the quitting first instance.
- [x] 1.4 Trace the fallback gap: `launchNativeWhenReady` returning nil left
      the server up with neither native window nor browser; `openExistingInstance`
      only printed to stderr on a launch error or early child exit.

## 2. Shell fix (close-to-hide after mount)

- [x] 2.1 `web/src/desktop/shell.ts`: `mainWindow()` reads tracked `windows()`
      (`win.main` else first); root `effect` wires `closeOnPress: false` and
      `closePress → hide()` once per window handle; `focusMain` re-resolves
      the current window on every wake; cleanup unlistens every wired window
      (the `on()` return), gates the effect off and clears the set.
- [x] 2.2 `web/src/desktop/shell.test.tsx` + harness: `windows` and `macos`
      cases cover close → hidden → reopen → visible+focused → second cycle →
      cleanup (listener removed, no stale hide) → reinstall, failed on the old
      shell and pass on the fix.

## 3. Go relaunch and fallback fixes

- [x] 3.1 `internal/httpapi/server.go`: `/v1/health` reports
      `"draining": true` while the drainer is draining (identity fields kept).
- [x] 3.2 `cmd/keel/upgrade.go`: `instanceInfo.Draining` from health; a
      draining same-home instance is waited out (`waitInstanceExit`) and the
      start continues fresh; wait failure reports the retryable failure.
- [x] 3.3 `cmd/keel/upgrade.go` and `cmd/keel/start.go`: one shared startup
      observation (`nativeExitedEarly`, `nativeStartupSettle`): a spawn error
      or a client that exits inside the settle window opens the embedded web
      client in the browser on both the first-start and reuse paths; a
      running client opens no browser; `--no-open` opens nothing.
- [x] 3.4 `cmd/keel/start.go`: a readiness timeout reports once and does not
      call `openWhenReady` a second time (no double 120s wait).
- [x] 3.5 Go tests: draining wait/fresh start, draining wait failure, health
      wire field, httpapi draining flag, reuse browser fallback (launch error,
      early exit, late exit after the old 50ms window, running client), start
      fallback (spawn error, early error exit, clean early exit, success, no
      double wait after readiness timeout), `--no-open` opens nothing.

## 4. Verification and hand-off

- [x] 4.1 `cd web && nsh test src/desktop/shell.test.tsx src/desktop/exit.test.ts`.
      The shell cases run headless (TUI self-skips: no desktop windows); CI
      `web-extras` runs them headless as a gate and the shard suite skips them.
- [x] 4.2 `go test ./cmd/keel ./internal/httpapi` targeted runs.
- [x] 4.3 `openspec validate keel-windows-tray-lnk-launch --strict`.
- [ ] 4.4 Windows real-machine acceptance (Owner): close window → tray 显示
      Keel reopens; tray 退出 Keel → immediate `Keel.lnk` launch opens a fresh
      window; no double client / silent exit. Not verified on this host.
- [ ] 4.5 Commit, push `fix/windows-tray-lnk-launch`, open PR for issue #774
      (do not merge or tag).
