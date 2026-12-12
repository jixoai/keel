# pane-resize Specification

> **Superseded for the chapter rail (2026-12-12, #228).** Quiet Workshop Phase 1
> replaces the ≥1280 resizable chapter rail with a fixed 80px labelled rail
> (`design/UI-DIRECTION.md` §5: “stable, not another resizable content pane”).
> The session list and extension rail keep the splitter contract below; the
> left-navigation clauses and the left-rail checks in
> `scripts/pane-resize-evidence.mjs` describe the pre-#228 shell and remain as
> historical evidence for this completed change.

## Purpose

Defines the three-column resizable shell of the app (issue #147): the left
navigation, the secondary navigation and the right extension rail each expose
one set of behaviors — drag, keyboard, reset, persistence, accessible value —
and the conversation panel between them is untouched.

The reusable container (`ResizablePane`) is the navigation-layer container: the
books chapter rail is one of its columns in the wide band (≥1280, the same width
at which the reference draws the labelled rail), and #145's settings secondary
navigation becomes another. The workspace shell keeps its own native split for
the session list and the status pane: NSH 0.9.0 lays a generic group directly
above the conversation viewport an order of magnitude slower (the
long-conversation TUI guard), so the shell's columns carry the same splitter
semantics through the kit's grip and bindings instead of a second container.

Intended contract (narrower than "all three columns adjustable at every
width"): the chapter rail is adjustable in the wide band (≥1280). In 1025–1279
it is the reference's fixed 60px compact rail, with no grip: the conversation
needs the width, and resizing a 60px icon rail would only cost it. The
container itself supports a resizable left column at 1025 (kit gallery/tests);
the app chooses not to mount it there.

## ADDED Requirements

### Requirement: One splitter behavior across the three columns

Every adjustable column MUST expose the same behavior, whether it is a
`ResizablePane` column or one of the shell's own panels:

- pointer drag (NSH's native group moves the panel in the core, frame by frame);
- a focusable grip with `role="adjustable"`, an accessible name naming the
  column and `accessibilityValue` `{ min, max, now }` (the web emits
  `aria-valuemin` / `aria-valuemax` / `aria-valuenow` equal to the drawn width
  after every commit);
- keyboard steps while the grip has the focus — Left/Right = 16px,
  Shift+Left/Right = 64px, Alt/Option+Left/Right = 4px, Home/End = the column's
  minimum/maximum — with the rail's arrows inverted (the boundary moves, not the
  pane's number);
- a double click/tap on the grip's own center resets the column to its default
  width;
- width persistence under one `keel:pane:*` key per column.

The splitter's drag feedback MUST animate only `opacity`/`transform` through
`useMotion()`; the width itself is the core's to move.

#### Scenario: Keyboard resize

- **GIVEN** the session list's grip has the keyboard focus
- **WHEN** the user presses Right, Shift+Right, Alt+Right, End and Home
- **THEN** the width changes by 16, 64 and 4 points, then to the maximum and to
  the minimum, each clamped to the column's range, and `aria-valuenow` follows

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

### Requirement: Widths persist, without a capability gate

Each column's width MUST persist in the device store (`Storage`; localStorage
on the web) under its `keel:pane:*` key and MUST be restored before the first
drag. Alpha is zero-compat: no earlier key (`zcode:workspace-shell:*`) is read
and no migration shim remains. The persistence MUST be capability-neutral: no
`can()` gate and no server read. A commit (drag end, keyboard step, reset)
writes; a group resize (a breakpoint trip squeezing panels) never writes. A
restore never invents a width outside the column's range.

The shell's rail width MUST be restored before its mount auto-collapse policy
judges the layout; otherwise a remount after a breakpoint trip judged the 45%
default and closed the rail and sidebar even though the reader's 240px rail
left the conversation enough room.

#### Scenario: Reload keeps the width

- **GIVEN** the chapter rail was dragged to 260px
- **WHEN** the app is reloaded
- **THEN** the rail mounts at 260px before the first drag

#### Scenario: Capability-neutral

- **WHEN** the caller has no plugin, board or share capabilities
- **THEN** the three columns still restore their stored widths

### Requirement: Four breakpoints, the rail's fit gate, and collapse rules

The kit MUST name the four breakpoints (1280, 1024, 768, 390) in constants. The
container's own rule is: the rail is a column above 1024, the secondary above
768, the left navigation never. The app's rail gate is the named 1024 breakpoint
(strictly above it): at 1025 the chapter rail is the compact 60px form, so the
four floors fit and the rail's own room keeps the conversation at its 320px. In
the app:

| viewport | left navigation | secondary navigation | right extension rail |
|---|---|---|---|
| ≥1280 | column, resizable | column, resizable | column, resizable (when open) |
| 1025–1279 | compact rail (not resizable) | column, resizable | column, resizable (when open) |
| 768–1024 | compact rail (not resizable) | column, resizable | not a column |
| <768 | the phone's bottom bar (still present) | collapses (single-column screen / drawer) | not a column |

The left navigation MUST NOT collapse to nothing at any breakpoint. A hidden
rail MUST NOT take layout width and MUST leave no splitter behind. Crossing a
band MUST NOT leave phantom splitters: the splitter count and the pane
geometry before a same-page viewport trip equal those after the return.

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

## Known NSH 0.9.0 limitations (documented, not hidden)

- Each boundary draws NSH's native range control and the kit's grip; screen
  readers therefore see two range widgets per boundary. The native one is the
  pointer drag target; the grip is the keyboard/reset/value control.
- Target size is a precision-control exception (WCAG 2.5.5): NSH's native band
  is 9pt (thicker on touch screens), and the kit's grip is an 8px face with
  8px of `hitSlop` on each side — a 24px pointer target beside it. The cluster
  is not 44px; the accessible path is the focusable grip with the keyboard.
- The chapter rail's height is asserted against the books shell
  (`books-rail.h == books-shell.h`) and the session list/rail against the
  workspace shell; a 262px-style regression fails the evidence gate.
- The shell's auto-collapse policy (reference values: rail closes under a
  480px conversation, sidebar under 360px) still runs on a resize idle and at
  mount. With the rail at its 45% share at 1280 the conversation is 323px, so
  the policy would close the rail on the next idle; the evidence's trip narrows
  the rail to its 240px floor first. This is disclosed; changing the reference
  thresholds is a product decision outside #147.
- Home/End inside NSH's web text inputs is swallowed by the runtime in both the
  baseline and this change (verified with the same native-input probe on both
  builds). The splitter bindings use `when: "notEditing"` and unmount with
  their pane; this change does not fix the host's input behavior.
- The generic container's component-level viewport trip can leave NSH's stale
  splitter bands (the gallery probe shows 6 → 4 after 1440→1023); only the
  integrated app path's trip is guaranteed and asserted (the container unmounts
  at the 1280 gate, so its groups are fresh, and the evidence checks the
  splitter count 3→1→3). A component-level trip test is not claimed.
- The sidebar's collapse/expand animates its width over 200ms; the rail's
  open/close is immediate (its visibility is the shell flag's). The rail's
  keyboard/pointer width changes are immediate in both.
