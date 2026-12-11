# pane-resize Specification

## Purpose

Defines the three-column resizable shell of the app (issue #147): the left
navigation, the secondary navigation and the right extension rail are one
container with one set of behaviors — drag, keyboard, reset, persistence and
four named breakpoints — and the conversation panel between them is untouched.

## ADDED Requirements

### Requirement: One container for the three columns

The app's three adjustable columns MUST be instances of one kit container,
`ResizablePane` (`web/src/ui/kit/layout/resizable-pane.tsx`):
`leftNav` (the chapter rail), `secondaryNav` (the session list) and
`extensionRail` (the status pane), around a `main` slot that is never resized
by a pane handle. `WorkspaceShell` MUST compose its wide branch from that
container and MUST accept the left navigation as an optional slot.

#### Scenario: Three columns, one behavior

- **WHEN** the workspace is wider than 1023px and the right rail is open
- **THEN** the chapter rail, the session list and the status pane each draw one
  splitter from `ResizablePane`, and dragging any of them changes only that
  column's width

#### Scenario: Conversation panel untouched

- **WHEN** any column is dragged, stepped or reset
- **THEN** the conversation column keeps its own component tree (no re-mount,
  no changed scroll/lazy props) and the chat-scroll and top-veil guards stay
  green

### Requirement: Drag, keyboard and reset

A splitter MUST be draggable with a pointer (the width moves in the core, not
through a JS round trip), MUST be keyboard adjustable when focused, and MUST
reset its column to the default width on a double click (a double tap on a
touch host). Keyboard steps: Left/Right = 16px, Shift+Left/Right = 64px,
Alt/Option+Left/Right = 4px, Home/End = the column's minimum/maximum.

The splitter MUST expose `role="adjustable"` with an accessible name naming the
column and `accessibilityValue` `{ min, max, now }`; on the web that is a range
role with `aria-valuemin`, `aria-valuemax` and `aria-valuenow` reflecting the
column's current width. Drag feedback MUST animate only `opacity`/`transform`
and MUST read its duration/curve from `useMotion()` and the `motion` tokens.

#### Scenario: Keyboard resize

- **GIVEN** the session list's splitter has the keyboard focus
- **WHEN** the user presses Right, Shift+Right, Alt+Right, End and Home
- **THEN** the width changes by 16, 64 and 4 points, then to the maximum and to
  the minimum, each clamped to the column's range

#### Scenario: Double-click reset

- **GIVEN** the chapter rail has been dragged away from its default
- **WHEN** the user double-clicks its splitter
- **THEN** the rail returns to its default width and the stored width is the
  default again

#### Scenario: Splitter is a value widget

- **WHEN** a screen reader reaches a splitter
- **THEN** it reads the column's name, its min/max and its current width, and
  the web element carries `aria-valuenow` equal to the drawn width

### Requirement: Widths persist, without a capability gate

Each column's width MUST persist in the device store (`Storage`; localStorage
on the web) under one key per column and MUST be restored on mount; the
secondary navigation MUST adopt the legacy
`zcode:workspace-shell:sidebar-width-px` key when its own key is absent. The
persistence MUST be capability-neutral: no `can()` gate and no server read, so
an unauthenticated or restricted caller keeps the same widths. A commit
(drag end, keyboard step, reset) writes; a restore never invents a width
outside the column's range.

#### Scenario: Reload keeps the width

- **GIVEN** the chapter rail was dragged to 260px
- **WHEN** the app is reloaded
- **THEN** the rail mounts at 260px before the first drag

#### Scenario: Capability-neutral

- **WHEN** the caller has no plugin, board or share capabilities
- **THEN** the three columns still restore their stored widths

### Requirement: Four breakpoints and their collapse rules

The container MUST name the four breakpoints (1280, 1024, 768, 390) in
constants and MUST apply these collapse rules from the viewport width:

| viewport | left navigation | secondary navigation | right extension rail |
|---|---|---|---|
| ≥1280 | column, resizable | column, resizable | column, resizable (when open) |
| 1024–1279 | column, resizable | column, resizable | column, resizable (when open) |
| 768–1023 | column, resizable | column, resizable | not a column |
| <768 | the phone's bottom bar (still present) | collapses (single-column screen / drawer) | not a column |

The left navigation MUST NOT collapse to nothing at any breakpoint. A hidden
rail MUST NOT take layout width and MUST leave no splitter behind.

#### Scenario: 1024 hides the right rail

- **WHEN** the viewport is 1024 and narrower
- **THEN** the extension rail is not a column (no splitter, no width) even
  though the user left it open at a wider viewport

#### Scenario: 768 keeps the secondary navigation

- **WHEN** the viewport is exactly 768
- **THEN** the secondary navigation is a column; at 767 it collapses and the
  workspace is the existing single column

#### Scenario: 390 keeps the left navigation

- **WHEN** the viewport is 390
- **THEN** the left navigation is still reachable (the books shell's bottom
  bar), the secondary navigation is collapsed and the right rail is absent

### Requirement: Sizes come from tokens

Every pane's default, minimum and maximum width MUST come from the named
`paneWidth` roles and `paneMaxRatio` ceilings in
`web/src/ui/kit/tokens.ts`, bounded by the shell's main-column floor; no page
or layout call site writes a pane width as a number. The pane's content MUST
fit: no column renders its content past its clip at any of the four
breakpoints (no horizontal document overflow).

#### Scenario: No one-off width

- **WHEN** `scripts/kit-size-lint.mjs --web web` scans the screens and app root
- **THEN** it is clean, and `ResizablePane`'s widths read `paneWidth` /
  `paneMaxRatio` only

#### Scenario: No overflow at any breakpoint

- **WHEN** the packaged app is measured at 1280, 1024, 768 and 390
- **THEN** the document scroll width does not exceed the viewport at any of
  them
