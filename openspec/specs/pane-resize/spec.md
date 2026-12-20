# pane-resize Specification

## Purpose
Defines the resizable columns of the workspace shell (issue #147): the left
navigation, the secondary navigation and the right extension rail each expose
one set of behaviors — drag, keyboard, reset, persistence, accessible value —
and the conversation panel between them is untouched.

S2-B (#528) deleted the reusable `ResizablePane` settings container and its
fixtures/tests: the settings groups now live in pinned Solid Glass
`NativeShell`'s `secondaryNav`, with section tabs in the content. The pane
width policy in `web/src/ui/kit/layout/resizable-pane.tsx` remains for the
workspace `WorkspaceShell`/`Sidebar` (and `App.tsx`'s breakpoint read) until
S2-C removes that shell; no settings page mounts a resizable container.

The workspace shell keeps its own native split for the session list and the
status pane: NSH 0.9.0 lays a generic group directly above the conversation
viewport an order of magnitude slower (the long-conversation TUI guard), so the
shell's columns carry the same splitter semantics through the kit's grip and
bindings instead of a second container.

Intended contract (narrower than "all three columns adjustable at every
width"): the chapter rail is adjustable in the wide band (≥1280). In 1025–1279
it is the reference's fixed 60px compact rail, with no grip: the conversation
needs the width, and resizing a 60px icon rail would only cost it.

## Requirements

### Requirement: One splitter behavior across the three columns

Every adjustable column MUST expose the same behavior, whether a shell panel
or a content splitter: pointer drag; a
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

- **GIVEN** the chapter rail has been dragged away from its default
- **WHEN** the user double-clicks its grip's center
- **THEN** the rail returns to its default width and the stored width is the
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

The shell's rail width MUST be restored before its mount auto-collapse policy
judges the layout.

#### Scenario: Reload keeps the width

- **GIVEN** the chapter rail was dragged to 260px
- **WHEN** the app is reloaded
- **THEN** the rail mounts at 260px before the first drag
- **AND** the width comes from `Storage` (localStorage on the web)
- **AND** a drag end, keyboard step or reset wrote it; a breakpoint trip did not

#### Scenario: Capability-neutral

- **WHEN** the caller has no plugin, board or share capabilities
- **THEN** the three columns still restore their stored widths

#### Scenario: breakpoint trip keeps the rail open

- **GIVEN** the reader's rail is at 240px and the conversation has enough room
- **WHEN** a breakpoint trip remounts the rail and the auto-collapse policy runs
- **THEN** the policy judges the restored 240px width, not the 45% default
- **AND** the rail and sidebar stay open

### Requirement: Four breakpoints, the rail's fit gate, and the container rules

The kit MUST name the four breakpoints (1280, 1024, 768, 390) in constants. The
container's own rule is: the rail is a column above 1024, the secondary above
768, the left navigation never. The app's rail gate is the named 1024 breakpoint
(strictly above it): at 1025 the chapter rail is the compact 60px form, so the
four floors fit and the rail's own room keeps the conversation at its 320px.

#### Scenario: 1025–1279 keeps the compact left rail (intended contract)

- **GIVEN** the viewport is 1100
- **WHEN** the books chrome lays out
- **THEN** the chapter rail is the compact 60px navigation with no grip; the
  container's left column is mounted in the wide band only. The session list
  and the rail remain the columns they were

#### Scenario: 1024 hides the right rail

- **WHEN** the viewport is 1024 or narrower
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

### Requirement: Hidden rails take no width and trips leave no phantom splitters

The left navigation MUST NOT collapse to nothing at any breakpoint. A hidden
rail MUST NOT take layout width and MUST leave no splitter behind. Crossing a
band MUST NOT leave phantom splitters: the splitter count and the pane
geometry before a same-page viewport trip equal those after the return.

#### Scenario: A trip returns the same layout

- **GIVEN** 1280 with all three boundaries and the rail at 240px
- **WHEN** the viewport goes to 1023 and back to 1280
- **THEN** the splitter count and the pane widths return, the rail is full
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
