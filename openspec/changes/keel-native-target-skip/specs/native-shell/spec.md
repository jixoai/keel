# native-shell delta (keel-native-target-skip)

## ADDED Requirements

### Requirement: Native suites follow the test target, not only the launcher env

A native-only test file MUST decide its native registration from the test target, not
from `isNativeShell()` alone. `nsh/test` 0.9.0 does not expose `--target` to the test
file, so the file MUST probe the app it opens (`platform.os`, `platform.idiom`,
`app.windowIds()`). The macOS native target (`macos` + `desktop`) runs the native suite;
TUI (`terminal`) and headless MUST skip it even when `KEEL_AGENT_URL` is exported.

#### Scenario: TUI exports the launcher variable

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target tui
  src/screens/native-shell.test.tsx` runs
- **THEN** the native suite is reported skipped and no native evidence is written
- **AND** the Web-fallback suite reports that the launcher variable must be
  removed with `env -u KEEL_AGENT_URL`, so the misconfigured command is not green

#### Scenario: macOS native run

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-shell.test.tsx` runs
- **THEN** the native suite runs and passes, and the Web-fallback suite is skipped

### Requirement: A macOS native evidence run must execute native cases

A native-only test file run on the macOS target MUST NOT exit successfully when its
native cases did not execute. In particular, `nsh test --target macos` without
`KEEL_AGENT_URL` MUST fail explicitly (non-zero exit) rather than report
`0 passed, 1 skipped`.

#### Scenario: macOS target without the launcher variable

- **WHEN** `env -u KEEL_AGENT_URL nsh test --target macos
  src/screens/native-settings.test.tsx` runs
- **THEN** the native case fails with an instruction to export `KEEL_AGENT_URL`
- **AND** the process exits non-zero; `0 passed` is not accepted as native evidence

### Requirement: Archived native evidence is written only by the native target

The screenshot-writing path for archived native evidence MUST refuse to write unless
the probed target is macOS with a real native window. A TUI run MUST leave the archived
`native-settings-after.png` byte-identical.

#### Scenario: TUI run does not dirty the archive

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target tui
  src/screens/native-settings.test.tsx` runs
- **THEN** the native suite is skipped and the archived PNG's bytes are unchanged