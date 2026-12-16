# board-evidence Specification

## Purpose
Board layout evidence: a reproducible capture contract for the board queue and
task surfaces, pinned before/after revisions, comparable five-state sets,
browser clipping geometry, the phone touch floor and the disclosure wiring.

## Requirements

### Requirement: Board layout evidence is reproducible from the checkout

The board layout evidence MUST be reproducible by the committed capture script
from pinned revisions. It MUST read a committed manifest for revisions,
entries, viewports, themes and states, MUST use the real `web/nsh.json` entry
and the committed `web/BoardStates.tsx` harness entry, and MUST NOT require an
untracked file. A rebuild MUST be deterministic and MUST fail closed when a
required revision, entry, package or cell is missing.

#### Scenario: Clean checkout rebuild

- **WHEN** the capture script runs from a clean checkout with the committed
  before/after revisions available
- **THEN** it builds both product and both state packages from those revisions,
  captures every required cell, writes the script-generated HTML report with
  `UNCOVERED=0`, and exits 0

#### Scenario: Missing provenance fails closed

- **WHEN** a manifest revision, entry, package or required capture is missing
- **THEN** the script exits non-zero and the report names the missing cell or
  revision instead of writing a passing report

### Requirement: Before and after state sets are comparable

The evidence MUST capture the same five-state set (loading, empty, error,
permission, success) from both before and after builds, in addition to the
queue/task product scenes and the sync/automation tabs, so a reviewer can
compare the same state on both sides rather than reading a one-sided matrix.

#### Scenario: Five states on both sides

- **WHEN** the evidence report is generated at 1280×900 and 390×844 in dark and
  light
- **THEN** each of the five states has a before and an after image from the
  same viewport and theme, and the coverage matrix has UNCOVERED=0

### Requirement: Queue and task geometry use browser clipping semantics

The browser board geometry gate MUST cover both the queue and the task page at
1280×900 and 390×844. The task case MUST assert the task page's share, that
both surfaces are unclipped, and that the 390 card's copy link stays inside the
card and page. The browser suite MUST assert `clipped === false` in a real
browser viewport, and CI MUST run it with `--target web` alongside the TUI
layout smoke.

#### Scenario: Task page at both widths

- **WHEN** a task is opened from the queue at 1280×900 or 390×844
- **THEN** the task page meets its share floor, the copy link stays inside the
  card and page, and the browser reports the copy link as unclipped

#### Scenario: Browser gate runs in CI

- **WHEN** a pull request reaches the web-tests job
- **THEN** shard a applies the guarded `nsh-testing 0.9.0` wasm32 workaround
  (upstream longbridge/nsh#5348, fixed by #5115; remove when the nsh CLI pins
  `nsh-testing >= 0.10.0`) and runs `nsh test --target web
  src/screens/board/board.web.test.tsx` after the TUI suite, and its failure
  fails the job

### Requirement: Phone board state tabs meet the touch floor

At phone widths (≤767px), every primary board state tab MUST be at least
44×44 px and stay unclipped inside its tablist. The 44px floor MUST be a
minimum width on the control, not left to label text plus horizontal padding,
so a two-character tab such as 打开 cannot fall below it under another font.

#### Scenario: 390px queue tabs

- **WHEN** the queue is opened at 390×844
- **THEN** each primary state tab is at least 44px wide and tall, unclipped,
  and entirely inside the tablist

### Requirement: Disclosure controls mapping is asserted

The board context disclosure MUST expose its expanded state and MUST map
`accessibilityControls` to the controlled content region only while expanded.
That mapping MUST be covered by a test, because the test API's
`AccessibilityNode` does not expose the controls relation.

#### Scenario: Collapsed and expanded

- **WHEN** the disclosure is collapsed
- **THEN** its controls mapping names no region
- **WHEN** it is expanded
- **THEN** its controls mapping names the mounted `board-context-content` ref,
  while the press stays on the native kit button
