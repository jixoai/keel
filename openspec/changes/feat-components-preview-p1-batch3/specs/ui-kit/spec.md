# ui-kit Specification

## ADDED Requirements

### Requirement: Listbox MUST be a reusable Keel kit family

The kit MUST export `Listbox`, `ListboxItem`, `ListboxItemIndicator`,
`ListboxGroup`, `ListboxGroupLabel` and `ListboxSeparator` from
`web/src/ui/kit`, derived from shadcn-nsh v0.20.0 and built on Keel tokens.

#### Scenario: Single and multiple selection share one real model
- **WHEN** a single-select list is pressed, walked with the keys, or given a
  controlled `value`/`onValueChange`, and a `multiple` list toggles rows,
  extends a Shift range from its anchor, and toggles all enabled rows
- **THEN** the press and the keys write one value (or an array in list order),
  an uncontrolled list keeps its own value from `defaultValue` while a
  controlled list reports every change and follows the app, `deselectable`
  clears the chosen single row on a second press, and `onValueChange` receives
  the next value with its reason and input source

#### Scenario: The list is one tab stop with real keyboard and ARIA semantics
- **WHEN** the list has the keyboard focus and the user presses arrows,
  Home/End, Page Up/Down, Space/Return, Shift+keys or Ctrl/Cmd+A, or types a
  printable character
- **THEN** the highlight walks only enabled rows (wrapping unless `loop` is
  false), `activation="automatic"` chooses the row the keys or typeahead land
  on while `"manual"` waits for Space/Return, Shift extends a range, Ctrl/Cmd+A
  toggles every enabled row, typeahead jumps by `textValue`/`value`, the root
  exposes `role="listbox"`, each row `role="option"` with
  `accessibilityState.selected`, and focus leaving the list unbinds its keys

#### Scenario: Disabled, readOnly, orientation and dynamic rows keep their contracts
- **WHEN** the list is disabled, read-only, horizontal, or its rows are added
  and removed at runtime
- **THEN** a disabled list rejects presses and keys, a read-only list still
  takes focus and moves the highlight but never changes the value, a
  horizontal list walks with Left/Right and lays out as a row, and the row
  registry follows additions/removals so the key walk never lands on a removed
  or disabled row

#### Scenario: Sections and the chosen mark compose from Item parts
- **WHEN** rows are grouped with `ListboxGroup`/`ListboxGroupLabel`, divided by
  `ListboxSeparator`, and carry `ItemContent`/`ItemTitle` plus a
  `ListboxItemIndicator`
- **THEN** each section has `role="group"` and its label as its accessible
  name, the separator is a decorative hairline, a chosen row paints the
  selected fill and shows the indicator's check, and every row keeps the 44px
  touch floor from `Item`

### Requirement: Listbox preview MUST render real variants and states

The preview manifest MUST register `Listbox` with the real
`single`/`multiple`/`automatic`/`horizontal` variants and
`default`/`disabled`/`empty` states, and the packaged preview MUST prove them
with script-generated evidence.

#### Scenario: Preview covers every supported axis
- **WHEN** the standalone preview is opened for each `Listbox` variant/state
  at 1280×800 and 390×844 in dark and light
- **THEN** each combination renders the real component with no console/page/
  HTTP error and no horizontal overflow, the listbox/option roles and the 44px
  row floor are measured, pointer/keyboard/typeahead interactions report their
  selected state, dark and light screenshots differ, and the capture script
  computes UNCOVERED=0 from its expected matrix and actual checks/shots

### Requirement: P1 coverage inventory MUST record the new counts

`web/kit/preview/shadcn-nsh-coverage.md` MUST mark `listbox` as covered with
Keel kit export file:line evidence, MUST record covered 49 / page-fitted 13 /
missing 25 / total 87 and P1 reduced from 11 to 10, and MUST keep the Apple
catalog wording honest about the modules it renders (6 missing + 8
kit-covered + 7 page-fitted of 21).

#### Scenario: P1 coverage table reflects the extraction
- **WHEN** the coverage inventory is reviewed after this change
- **THEN** `listbox` is covered with file:line evidence, the summary counts
  and P1 list match covered 49 / page-fitted 13 / missing 25 / total 87
  (P1 10), and the Apple catalog note counts `listbox` as kit-covered
