# native-shell delta (keel-native-header-actions)

## ADDED Requirements

### Requirement: NativeShell header controls work on native macOS

Every control in `NativeShell`'s `headerMeta` and `headerActions` slots MUST open
its panel or toggle its state on `nsh test --target macos` (real AppKit window):
sound menu, notifications, command palette, model picker, share dialog and the
right status pane. A `--target tui` pass MUST NOT count as evidence.

#### Scenario: headerMeta controls open their panels on macOS

- **WHEN** `KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos
  src/screens/native-header.test.tsx` runs
- **THEN** pressing `app-chrome-notifications`, `app-chrome-command` and
  `app-chrome-sound` opens the notifications panel, the command palette and the
  sound menu respectively

#### Scenario: headerActions controls work for an active session on macOS

- **WHEN** a fixture session is opened in the same native run
- **THEN** pressing `session-model-chip` opens the model picker, pressing
  `workspace-header-share` opens the share dialog, and pressing
  `workspace-header-side-pane` mounts the session status pane

#### Scenario: TUI is not native evidence

- **WHEN** `env -u KEEL_AGENT_URL nsh test --target tui
  src/screens/native-header.test.tsx` runs
- **THEN** the native suite is reported skipped and no native claim is made

### Requirement: Native header evidence is written only by the native target

The native header test MUST write its panel screenshots (notifications, command
palette, sound menu, model picker, share dialog, right status pane) only through
the probed macOS native target with a real window, via `writeNativeEvidence`.

#### Scenario: screenshots bind to the native window

- **WHEN** the native suite passes on `--target macos`
- **THEN** each panel screenshot is written under
  `openspec/changes/keel-native-header-actions/evidence/` and captures the opened
  panel over the real window
