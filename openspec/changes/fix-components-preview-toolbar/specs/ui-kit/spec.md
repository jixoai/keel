# ui-kit Specification

## ADDED Requirements

### Requirement: Toolbar folding MUST never drop a tool without an overflow row

A `ToolbarItem` MUST fold only when it provides a `menu` row for
`ToolbarOverflow`; a tool without one MUST stay on the bar at every width, and
an explicit `foldable` value MUST NOT override that. A `fold="unit"` group
whose members are not all foldable MUST stay whole.

#### Scenario: A tool without a menu survives a narrow bar
- **WHEN** a horizontal toolbar with `ToolbarOverflow` narrows until its
  measured tools no longer fit, and one of its `ToolbarItem`s has no `menu`
- **THEN** the bar folds the lower-priority tools that do have a `menu`, the
  no-menu tool stays visible and pressable on the bar, and the overflow menu
  contains a row for every folded tool plus any permanent rows (and no row for
  the kept tool)

#### Scenario: An explicit foldable value cannot swallow a tool
- **WHEN** a `ToolbarItem` passes `foldable={true}` without a `menu`, or
  `foldable={false}` with one
- **THEN** the tool without a menu row still stays on the bar, and the tool
  whose caller forbade folding stays on the bar while its menu row is not
  drawn in the overflow

#### Scenario: A unit group with a non-foldable member stays whole
- **WHEN** a `fold="unit"` group contains a tool without a `menu` while the
  bar narrows
- **THEN** the group is not folded partially or as a unit; all of its tools
  remain visible

#### Scenario: Folded tools remain complete in the overflow
- **WHEN** tools with a `menu` fold and the user opens the overflow menu
- **THEN** the menu lists the folded tools in bar order with their group
  labels and permanent rows, choosing a folded row runs its callback and
  closes the menu, and the bar keeps its remaining tools pressable

### Requirement: Toolbar MUST contain kept tools when folding cannot fit

When no fold candidate remains and the kept tools plus `ToolbarOverflow`'s
trigger exceed the bar, the bar MUST lay them out inside its own width (its
row and groups wrap) instead of growing horizontally; every kept tool MUST
stay visible and pressable without being clipped, and the trigger's right
edge MUST be at or before the bar's right edge.

#### Scenario: A bar with nothing left to fold keeps the trigger inside
- **WHEN** a horizontal toolbar with `ToolbarOverflow` is 180px wide and every
  tool it holds lacks a `menu` row (a unit group of three 60px tools, for
  example), so no tool may fold and their combined width plus the trigger
  exceeds the bar
- **THEN** the bar lays the kept tools out inside its own box by wrapping its
  rows (and a unit group wraps inside the group), every kept tool stays
  visible and pressable without being clipped, and the overflow trigger's
  right edge is at or before the bar's right edge

### Requirement: Toolbar MUST hold the 44px touch floor on phone layouts

On a phone layout (a window under 768 points, non-terminal), the toolbar MUST
give the overflow trigger, each `ToolbarItem` box and the `Button` / `Toggle`
a tool wraps a press target of at least 44×44, and the bar MUST NOT overflow
its container horizontally. On a pointer layout the existing 28px dense
chrome MUST stay.

#### Scenario: 390 trigger and tools clear the floor
- **WHEN** a toolbar renders at 390×844
- **THEN** the overflow trigger measures at least 44×44, each visible
  `ToolbarItem` box measures at least 44×44, the `Button` / `Toggle` inside a
  tool measures at least 44×44 itself (its own press target, not only the
  box), and the bar's right edge stays inside the viewport

#### Scenario: Pointer layouts keep their dense geometry
- **WHEN** the same toolbar renders at 1280×800
- **THEN** the overflow trigger keeps its 28px box and tools do not take the
  phone touch styles
