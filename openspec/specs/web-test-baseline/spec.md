# web-test-baseline Specification

## Purpose
Define the web/TUI client's test-gate baseline: the full TUI suite is a zero-failure
gate, localized expectations read the one locale table, TUI geometry assertions follow
the terminal host's measured layout, and asynchronous tests are deterministic without
retry loops or allowed-failure lists.

## Requirements

### Requirement: The full TUI suite is a zero-failure gate

`cd web && nsh test --target tui` MUST exit 0 on a clean run. The suite MUST NOT rely on
an allowed-failures list, a retry loop or a conditionally removed assertion. Native-only
suites MAY be reported as skipped when the native launch contract is absent; every other
test MUST pass or assert the host's documented capability refusal.

#### Scenario: clean full run
- **WHEN** the suite runs on the committed tree with no native launch contract
- **THEN** every non-native test passes and the command exits 0
- **AND** the skip count is only the native-only suites that already declare themselves

#### Scenario: no hidden failure list
- **WHEN** a test would fail for an environment reason
- **THEN** it asserts the documented refusal or host fact in the test body
- **AND** it is not omitted from the run or retried until green

### Requirement: Localized expectations share one source

A test that asserts displayed text MUST either open the app with the locale it asserts or
derive the expected string from `t(key)` in `nsh/i18n`. A production display helper MUST
NOT mix a translated fragment with a hardcoded Chinese sentence.

#### Scenario: unit test of a display helper
- **WHEN** a test checks `scopeDisabledReason`, `relationLabel` or `sharedBadgeOf`
- **THEN** the expected sentence comes from the same key the helper reads
- **AND** both `en.json` and `zh-CN.json` define the key with the same parameters

#### Scenario: Chinese TUI suite
- **WHEN** a TUI test asserts Chinese labels
- **THEN** it sets `setLocale("zh-CN")` and opens the app with `locale: "zh-CN"`
- **AND** it resets the locale after the test

#### Scenario: shell chrome exclusion is scoped
- **WHEN** an English-surface guard ignores a terminal global header-action label
- **THEN** it counts that label inside the action's own testID and subtracts only those occurrences
- **AND** the same string elsewhere (NativeShell's localized `shell.settings` label, a plugin
  panel, a delivered surface) still fails the guard
- **AND** a negative test pins zero chrome counts, one chrome count plus a duplicate, and
  exactly one chrome count

### Requirement: TUI geometry follows the terminal host

Geometry assertions MUST use stable semantic nodes (`role`, `testID`) and a fixed viewport.
They MUST account for the terminal host's measured facts: an avatar is an `image` node and
does not enter its cell's accessible name; a native splitter occupies 8px in the flow; and
panel widths are laid on an 8px cell grid. A test MUST NOT be reduced to no assertion.

#### Scenario: table column alignment
- **WHEN** the identity tables render at 1024/1280/1440
- **THEN** each header cell and its data cell are selected by role and current accessible name
- **AND** their x/width deltas are asserted as zero

#### Scenario: pane split at the tablet breakpoint
- **WHEN** the three-column fixture renders at 768
- **THEN** the left navigation is 168, the secondary navigation 264 and the main column 320
- **AND** the 320 floor is asserted, not assumed

#### Scenario: restored width on the terminal grid
- **WHEN** a 260px left navigation is restored
- **THEN** the committed/read-out width is 260
- **AND** the drawn box is 256 because the terminal snaps to its 8px grid

#### Scenario: constrained breakpoint squeeze
- **WHEN** a stored 320px left navigation is opened at 768 (or a default column opens at a
  constrained width)
- **THEN** the clamped read-out is 168 (`168|264|0`), but `storage` still holds `320`
- **AND** a default 1280/768 open writes no key; because `app.setViewport` is rejected under
  `--target tui`, the fixed constrained opens plus the drag-persistence test are the
  equivalence for the squeeze and the reader-drag branches

### Requirement: Asynchronous TUI tests are deterministic

A test MUST NOT retry to hide a race. A target capability probe MUST be cached when the
same answer applies to every case in the file, and a case MUST NOT open a rejected app and
then a second app.

#### Scenario: realtime host capability
- **WHEN** the realtime surface runs under `--target tui`
- **THEN** `host.handlers` is probed once and the terminal branch asserts the unsupported
  state
- **AND** each case opens one app, not a rejected app and then a second one

#### Scenario: headless-only module stand-ins
- **WHEN** a target run reaches a test that needs `open`'s `modules` option
- **THEN** it asserts `ERR_NSH_TEST_UNSUPPORTED` for that option
- **AND** the headless run still exercises the module stand-in path
