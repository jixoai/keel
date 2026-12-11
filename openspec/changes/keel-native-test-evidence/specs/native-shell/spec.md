# native-shell delta (keel-native-test-evidence)

## ADDED Requirements

### Requirement: Native-only tests never pass off the native target

A test that asserts native-shell behavior (the launch-contract detection, the automatic
local-administrator claim, the absence of logout controls, or the native settings page)
MUST be registered as a native test only when the test launch is native: `--target macos`
with `KEEL_AGENT_URL` readable. Under any other `nsh test` target (TUI, headless) those
tests MUST be reported with the runner's skipped status — or not be collected at all —
and MUST NOT execute as passing no-ops. Web-fallback assertions MAY remain, but MUST be
named as Web/TUI fallback and MUST NOT claim native coverage.

#### Scenario: TUI run skips native cases

- **WHEN** `nsh test --target tui src/screens/native-shell.test.tsx` runs without
  `KEEL_AGENT_URL`
- **THEN** the native cases are reported skipped and the Web-fallback case runs and passes
- **AND** no native case is reported as passed with an empty 0ms body

#### Scenario: native run executes native cases

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-shell.test.tsx` runs
- **THEN** the native cases run against the AppKit host and pass
- **AND** the Web-fallback case is reported skipped, not falsely passed

### Requirement: A failed native local-admin claim stays native and is retryable

When the native shell's `POST /v1/auth/local-session` fails with a 5xx or a network error,
the store MUST keep `nativeShell` true, MUST clear identity, local-admin state and
permissions, MUST set `auth=required`, and MUST expose the native retry face with the
failure sentence. It MUST NOT render or fall back to the username/password login form,
MUST NOT attempt the claim more than once per boot/probe (no unbounded retry), and MUST
enter as the local administrator on a later retry after the server recovers, without a
credential exchange.

#### Scenario: claim answers 500

- **WHEN** a native boot probes an anonymous local entry and `POST /v1/auth/local-session`
  answers 500
- **THEN** `auth` is `required`, `nativeShell` remains true, and identity is absent
- **AND** the native retry face shows the error, and the Web login form and `POST
  /v1/auth/login` are not used

#### Scenario: claim fails at the network

- **WHEN** the same boot's claim rejects with a network error instead of an HTTP answer
- **THEN** the store follows the same native retry path, with the claim attempted once
  and no identity invented

#### Scenario: retry after recovery

- **WHEN** the server recovers and the reader retries from the native retry face
- **THEN** the claim runs again and the app enters as the local administrator without a
  credential form
