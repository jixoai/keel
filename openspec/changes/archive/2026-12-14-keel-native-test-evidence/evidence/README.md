# Evidence: keel-native-test-evidence (issue #198)

> Baseline: `origin/main` @ `684c4b3d` (rebased from `b0136da6`; the new main
> commit only archived #189 and changed its evidence path). Native host: macOS arm64, NSH 0.9.0
> (`24aaed6`). All outputs below are raw runner output captured on 2026-12-11;
> none is hand-written. The full-suite log predates the rebase; every targeted
> suite below was re-run after it.

## 1. TUI: native-only cases report skipped, not a 0ms pass

- `tests-tui-native-skip.txt` — `nsh test --target tui` for
  `src/screens/native-shell.test.tsx` and `src/screens/native-settings.test.tsx`.
  Native suites show `○ ... skipped`; the Web-fallback suite passes. No
  `✓ ... (0ms)` for a native-only case.
- `full-tui.txt` — the full `nsh test --target tui` suite from `web/`;
  `full-tui-native-skip.txt` is its relevant excerpt. The two native suites are
  reported `skipped`, and the summary counts them as the only 2 skips. **This
  full run also has 20 failures in files this change does not touch** (for
  example `src/data/identity-access.test.ts:28` fails the same way when run
  alone); they are baseline issues of this checkout, not evidence about #198.
  The targeted suites required by the issue are green in the files below.
- `junit-tui-native-shell.xml` — the same TUI run's JUnit report: the native
  case is `<skipped/>` with `time="0.000"`, and the Web-fallback case passed.
  This is the runner's skip status, not a custom `return` convention.

## 2. `claimNativeAdmin` failure paths

- `tests-tui-store-local-admin.txt` — store-level cases:
  `POST /v1/auth/local-session` returning 500 and a network error; `auth=required`,
  `nativeShell()===true`, no identity, one claim, no `POST /v1/auth/login`;
  a later probe after recovery claims once more and enters.
- `tests-tui-auth-gate.txt` — real `AuthGate` through the `native-claim-fails`
  harness scenario: the native retry face renders, the login form does not, and
  pressing 重试 enters after the server recovers.

## 3. Native host

- `tests-native-macos.txt` — `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test
  --target macos` for the two native files. Both native cases execute against
  the AppKit host and pass; the Web-fallback case is skipped there. The
  settings run also writes `native-settings-after.png` in the archived #189
  change; that tracked screenshot was restored, not modified by this change.

## 4. Gates

- `gates.txt` — `cd web && nsh check` (exit 0, no diagnostics) and
  `openspec validate keel-native-test-evidence --strict` (valid).

## CI boundary

`.github/workflows/ci.yml` does not run `nsh test` at all (checked at this
baseline); native evidence remains manual and is tracked by issue #199. A green
TUI/CI run is not native acceptance; see `docs/WEBUI.md` §8.
