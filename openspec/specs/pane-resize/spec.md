# pane-resize Specification

## Purpose
Defines the resizable content columns of the workspace (issue #147): the
session-list column and the optional right status pane each expose one set of
behaviors — drag, keyboard, reset, persistence, accessible value — and the
conversation panel between them is untouched.

S2-B (#528) deleted the reusable `ResizablePane` settings container and its
fixtures/tests: the settings groups now live in pinned Solid Glass
`NativeShell`'s `secondaryNav`, with section tabs in the content. S2-C (#528)
deleted the legacy `WorkspaceShell`/`Sidebar`/`SidePane` chrome. NativeShell
owns the global primary navigation, toolbar and phone bottom bar; the workspace
content page (`web/src/screens/workspace-columns.tsx`) keeps the split through
the kept `resizable.tsx` content utility + the pure width policy in
`resizable-pane.tsx`. The session-list content column is no longer collapsible
and has no <360px auto-collapse or 4px strip: NativeShell owns primary-nav
collapse (accepted S2-C residual; no `onCollapsedChange` API). The right pane's
<480px auto-collapse remains content policy.

The workspace content page keeps its own native split for the session list and
the status pane: NSH 0.9.0 lays a generic group directly above the conversation
viewport an order of magnitude slower (the long-conversation TUI guard), so the
columns carry the same splitter semantics through the kit's grip and bindings
instead of a second container.

Intended contract: both content columns are adjustable wherever they are
columns (the list at ≥768, the right pane above 1024); the NativeShell primary
sidebar follows its own collapse/drawer rules and is not a content splitter.

## Requirements

### Requirement: One splitter behavior across the content columns

Every adjustable content column MUST expose the same behavior: pointer drag; a
focusable grip with `role="adjustable"` and an accessible name and value;
keyboard steps while the grip has the focus; a reset on a double click/tap on
the grip's own center; and width persistence under one `keel:pane:*` key per
column. The splitter's drag feedback MUST animate only `opacity`/`transform`
through `useMotion()`; the width itself is the core's to move.

#### Scenario: pointer drag

- **WHEN** the reader drags a column boundary with a pointer
- **THEN** NSH's native group moves the panel in the core, frame by frame
- **AND** the splitter's own feedback animates only `opacity`/`transform`

#### Scenario: Keyboard resize

- **GIVEN** the session list's grip has the keyboard focus
- **WHEN** the user presses Right, Shift+Right, Alt+Right, End and Home
- **THEN** the width changes by 16, 64 and 4 points, then to the maximum and to
  the minimum, each clamped to the column's range, and `aria-valuenow` follows
- **AND** the rail's arrows are inverted (the boundary moves, not the pane's
  number)

#### Scenario: Double-click reset

- **GIVEN** the right status pane has been dragged away from its default
- **WHEN** the user double-clicks its grip's center
- **THEN** the pane returns to its default share and the stored width is the
  default again

#### Scenario: The grip's center is reachable

- **WHEN** a grip is drawn beside NSH's native 9pt band
- **THEN** the grip's center lies outside the band's hit area, so a pointer
  reaches the grip (focus and double-click reset), not only the native drag

#### Scenario: No stale value

- **GIVEN** a column was dragged, stepped or reset
- **WHEN** the screen reader reads the grip
- **THEN** `aria-valuenow` equals the width the splitter drew (within the
  layout's 1–2px rounding), at every breakpoint and after a same-page viewport
  trip
- **AND** `aria-valuemin`/`aria-valuemax` equal the column's range and the
  accessible name names the column

### Requirement: Widths persist, without a capability gate

Each column's width MUST persist in the device store under its `keel:pane:*`
key and MUST be restored before the first drag. Alpha is zero-compat: no
earlier key is read and no migration shim remains. The persistence MUST be
capability-neutral: no `can()` gate and no server read. A commit writes; a
group resize never writes. A restore never invents a width outside the
column's range.

The right pane's width MUST be restored before the content auto-collapse policy
judges the layout.

#### Scenario: Reload keeps the width

- **GIVEN** the right status pane was dragged to 300px
- **WHEN** the app is reloaded
- **THEN** the pane mounts at 300px before the first drag
- **AND** the width comes from `Storage` (localStorage on the web)
- **AND** a drag end, keyboard step or reset wrote it; a breakpoint trip did not

#### Scenario: Capability-neutral

- **WHEN** the caller has no plugin, board or share capabilities
- **THEN** the content columns still restore their stored widths

#### Scenario: breakpoint trip keeps the pane open

- **GIVEN** the reader's right pane is at 300px and the conversation has enough room
- **WHEN** a breakpoint trip remounts the pane and the auto-collapse policy runs
- **THEN** the policy judges the restored 300px width, not the 45% default
- **AND** the pane stays open when the conversation keeps its 480px floor

### Requirement: Four breakpoints, the rail's fit gate, and the content rules

The kit MUST name the four breakpoints (1280, 1024, 768, 390) in constants. The
workspace content rule is: the list column is a column from 768 up, the right
status pane above 1024 (the app's `sidePaneFits`), and below 768 the page is one
column. NativeShell's primary sidebar/mobile nav follows its own breakpoints and
collapse/drawer rules; it is not a content splitter.

#### Scenario: 1025–1279 keeps the right status pane (fit gate)

- **GIVEN** the viewport is 1100
- **WHEN** the workspace opens a session and the reader opens the right pane
- **THEN** the right pane is a content column with its grip; the list column and
  the conversation keep their token floors. NativeShell's primary sidebar shows
  its own full/drawer form

#### Scenario: 1024 hides the right rail

- **WHEN** the viewport is 1024 or narrower
- **THEN** the right status pane is not a column (no splitter, no width) even
  though the user left it open at a wider viewport

#### Scenario: 768 keeps the session-list column

- **WHEN** the viewport is exactly 768
- **THEN** the WorkNavigation content column is a column; at 767 the workspace
  content is one column (the app's list/chat switch)

#### Scenario: 390 is one content column

- **WHEN** the viewport is 390
- **THEN** NativeShell shows the phone bottom nav (3 tabs + More), the workspace
  content is one column, and the right status pane is absent

### Requirement: Hidden rails take no width and trips leave no phantom splitters

The workspace session-list column MUST NOT collapse to nothing at any
breakpoint (no strip in S2-C). A hidden right pane MUST NOT take layout width
and MUST leave no splitter behind. Crossing a band MUST NOT leave phantom
splitters: the splitter count and the pane geometry before a same-page viewport
trip equal those after the return.

#### Scenario: A trip returns the same layout

- **GIVEN** 1280 with the list column and an open right pane at 240px
- **WHEN** the viewport goes to 1023 and back to 1280
- **THEN** the splitter count and the pane widths return, the pane is full
  height, and no column's right edge passes the viewport

### Requirement: Sizes come from tokens

Every pane's default, minimum and maximum width MUST come from the named
`paneWidth` roles and `paneMaxRatio` ceilings in
`web/src/ui/kit/tokens.ts`, bounded by the shell's main-column floor and the
room the other columns leave; no page or layout call site writes a pane width
as a number. A splitter's Home/End and reset MUST commit a width the group can
actually draw (its room), so the reported value and the drawn width agree.

#### Scenario: No one-off width

- **WHEN** `scripts/kit-size-lint.mjs --web web` scans the screens and app root
- **THEN** it is clean, and the panes' widths read `paneWidth` /
  `paneMaxRatio` only

#### Scenario: No overflow at any breakpoint

- **WHEN** the packaged app is measured at 1280, 1025, 1024, 768 and 390
- **THEN** the document scroll width does not exceed the viewport, every
  column's box stays inside it, and the shell's visible columns plus their 1px
  splitters do not exceed the shell
