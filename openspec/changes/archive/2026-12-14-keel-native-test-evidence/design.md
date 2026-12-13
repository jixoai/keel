# Design: keel-native-test-evidence

> Issue: jixoai/keel#198. Baseline: `origin/main` @ `684c4b3d` (rebased from
> `b0136da6`; the only new main commit archived #189 and updated its evidence
> path). Behavior contract:
> `specs/native-shell/spec.md`.

## Context

NSH 0.9.0 (`24aaed6`) exposes both `test.skip(name, body, timeout)` and
`describe.skip(name, body)`; `nsh-testing` reports them as `TestStatus::Skipped`
and prints `○ ... skipped` (verified locally under `--target tui`; JUnit writes
`<skipped/>`). A plain `return` inside a test body is instead a passed test with
0ms, which is the false green this change removes.

The native signal at test-file load time is `isNativeShell()` from
`web/src/data/native-origin.ts`: under `nsh test` the test engine reports
`host.available() === false`, `platform.os === "ios"`, and a `process.env` shim;
the launch is native only when `KEEL_AGENT_URL` is present. Under
`--target macos` with the variable set, the suite runs; under `--target tui`
without it, the suite skips. Both were measured before choosing the mechanism.

## Decisions

### D1: Conditional `describe.skip`, not a split directory

`nsh test` takes one PATH per invocation and discovers `*.test.ts(x)`; a
`*.native.test.tsx` would still be collected by a directory/full-suite run.
Registering the suite as `describe.skip` when `isNativeShell()` is false keeps
the case in the file list, prints an explicit `skipped` status, and cannot be
mistaken for a pass. It also leaves the native command in the file header
unchanged.

### D2: Split the native-shell test into native and Web-fallback suites

The old file had one test name claiming native coverage while its TUI branch
asserted Web behavior. The fallback assertions are valuable (they prove the
product keeps the Web gate), so they stay, under `Web 回退（TUI/headless 非原生
宿主） › 保持登录门，不渲染设置卡`; the native case lives under a
`native-only（KEEL_AGENT_URL + --target macos）` suite. The two suites are
mutually exclusive `describe`/`describe.skip` registrations, so exactly one
runs on any target.

### D3: Cover the claim failure at both store and gate layers

`store.local-admin.test.ts` drives the real `KeelStore` with the existing test
seam (`useHTTPForTest` + `setNativeShellForTest`). It can assert the state
machine precisely: one claim, no `POST /v1/auth/login`, no identity, native flag
true, and recovery on a second `reconnect()`. `auth-gate.test.tsx` adds the
UI-level guarantee: the real `AuthGate` renders `native-admin-unavailable` and
the retry button, never `id:login-username`; pressing 重试 enters after the
harness's first POST fails and the second succeeds. No product code changes: the
failure path already exists in `store.ts` `claimNativeAdmin`.

### D4: Document in `docs/WEBUI.md`, leave CI alone

`docs/WEBUI.md` is the client build/test document next to `docs/MULTI-PROFILE.md`
and already links `nsh test --target tui`; §8 holds the exact native commands,
what each file proves, and the CI gap (#199). `.github/workflows/ci.yml` is not
modified, per the issue.

## Risks

- Running `native-settings.test.tsx` writes
  `openspec/changes/archive/2026-12-11-keel-native-admin/evidence/native-settings-after.png`
  (a tracked #189 artifact). The verification run may change the binary; the
  implementation restores that tracked file so this PR does not alter #189's
  evidence. The command still proves the native page by test assertions.
- The TUI/headless test engine's `platform.os` is `"ios"`, not the real host; the
  only reliable native switch is the launcher's `KEEL_AGENT_URL`, which is the
  same launch contract the packaged app uses. The tests keep relying on it.
- CI does not run `nsh test` (#199), so a future regression in these tests is
  still caught only by a manual `--target macos` run plus the TUI suite.
