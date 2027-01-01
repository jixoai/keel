# Proposal: keel-windows-tray-lnk-launch (#774)

> Owner 2027-01-01（issue #774，Windows 真机）：
> 「我关闭了KEEL窗口，从托盘中尝试打开，根本开不了。」
> 「我退出了托盘中的keel，然从任务栏的keel.ink中启动，也启动不了」
> 「以前有Web-Wasm的时候，我点击keel.ink，是启动Web版本。后来我要求你把Web-Wasm砍掉……结果你只是简单砍掉，根本没细看后果。」

Baseline `origin/main` `308ad37c6`.

## Why

Three separate defects combine into the Windows restart failure:

1. **Close destroyed the main window (shell).** `installDesktopShell` runs at
   module evaluation time, before `mount(App)` creates the implicit first
   window. It read `windows()[0]` once, found nothing (`windows()` lists only
   open windows on a desktop), and never set `closeOnPress: false` on the
   main window. In NSH window model v2 a plain root's implicit `main` window
   is an app window of its own: a close press with `closeOnPress: true`
   destroys it. After the first close the window is gone; `focusMain()` (tray
   `显示 Keel`, tray click, second launch / `reopen`, wake shortcut) finds
   `windows()[0] === undefined` and is a no-op — "关窗后托盘根本开不了".
   The manifest's `window.closeOnPress` is not the lever for the implicit app
   window (not separately proven here), so the shell wires the policy on the
   mounted handle itself.

2. **Relaunch reused a host that was draining (Go start preflight).**
   Tray `退出 Keel` posts `POST /v1/runtime/shutdown` and calls
   `Application.quit()`; the host runs an ordered teardown up to ~63s and
   keeps answering `/v1/health` 200 while draining (probes are drain-exempt).
   Clicking `Keel.lnk` immediately after asks `handleRunningInstance`:
   `/v1/health` says running + `runtimeReadyForPayload()` true → it takes the
   reuse branch and calls `openExistingInstance`, which launches a **second**
   native client pointing at the dying host. `singleInstance: true` makes that
   second client forward into the first instance's window and exit; that first
   instance is already quitting. Result: no window, exit 0, "启动不了".
   `instanceInfo` could not tell a draining host from a healthy one because
   `/v1/health` did not report drain state. The reuse branch also launched
   nothing visible when the native client failed to start (spawn error or an
   immediate exit): it printed to a console nobody reads (or no console at all).

3. **The removed Web-Wasm fallback left no fallback.** The native app never
   embedded a second wasm runtime after the raw-only web payload work (PR #65;
   #59 was the Windows binary size breakdown); the web client lives as the
   embedded `web.tar.gz` served on loopback by the same binary.
   Previously the launcher opened the browser when no native client could be
   launched. Today `keel start`'s own launch path (`desktopLaunchFor == nil`)
   still opens the browser, but once a native client is selected, a launch
   failure (`launchNativeWhenReady` returns nil: spawn error, or the client
   exits before attaching) leaves the server running with no window and no
   browser — the "只是简单砍掉，没细看后果" consequence. A changing host
   (in-place upgrade, stale runtime) also hits the native launch path.

## What Changes

- **Desktop shell wires close-to-hide after the window exists**:
  `web/src/desktop/shell.ts` replaces the module-time `windows()[0]` read with
  a root `effect` over `windows()` that picks the main window (`win.main`,
  else first), sets `closeOnPress: false` and binds `closePress → hide()` once
  per window handle. `focusMain` re-reads the current window list on every
  wake (tray menu/click, `reopen`, `secondInstance`, `UrlScheme.open`,
  wake shortcut), so it shows and focuses the window whether it is hidden,
  minimized or reopened.
- **Relaunch waits out a draining host**: `/v1/health` adds
  `"draining": true` while the desktop instance is in its teardown drain
  (`httpapi.Server.health`); `instanceInfo` carries `Draining`; the preflight
  (`handleRunningInstance`) waits (`waitInstanceExit`) for a draining
  same-home instance to exit and then continues the normal fresh start
  instead of reusing it. Wait failure is reported through the existing
  retryable failure path (`notifyFailure`).
- **Visible fallback on native launch failure**: `keel start` launches the
  native window through `launchNativeWithBrowserFallback`: when the native
  launch returns no client while the host is still alive, it opens the
  embedded web client in the system browser (`openWhenReady`), the same
  fallback the no-native-client start already uses. The reuse path
  (`openExistingInstance`) shares the same launch observation: a spawn error or
  a client that exits inside the startup settle window on either path opens
  the browser. A readiness timeout prints its failure once and does not wait
  a second full budget. This reuses the web payload the
  binary already embeds; it adds no wasm runtime to the native client.
- **Tests**: TUI/headless desktop tests pin close→hide→reopen→show on
  `windows` and `macos` (`web/src/desktop/shell.test.tsx`), failing on the
  pre-fix shell and passing on the fix. Go tests pin draining detection, wait
  then fresh start, wait failure, probe wire field, the health `draining`
  flag, native launch failure browser fallback and the positive controls
  (healthy host unchanged, running client opens no browser).

## Impact

- Affected specs: `client-shell`, `distribution`.
- Affected code: `web/src/desktop/shell.ts` (+ harness/test),
  `cmd/keel/upgrade.go` (+ tests), `cmd/keel/start.go` (+ tests),
  `internal/httpapi/server.go` (+ runtime test).
- Not changed: tray menu items/labels, exit protocol, single-instance
  semantics, native packaging layout, `Keel.lnk` target (`keel.exe start`).
- Windows real-machine verification is **not** claimed by this change; the
  automated gates run on macOS/Linux/headless desktops. The issue's Windows
  acceptance steps remain with the Owner.
