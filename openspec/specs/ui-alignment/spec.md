# ui-alignment Specification

## Purpose
Defines the one height ladder and the one composition geometry for field
controls, so a form row can combine a segmented control, a text input, a select
and a composite group without drifting heights, nested borders or off-axis
text.

## Requirements

### Requirement: One height source

Every field control MUST derive its height from `controlHeight(size)` (or from
the call site's `height` when the touch floor applies). A component MUST NOT
write a numeric control height for state, padding or border compensation.

#### Scenario: field ladder
- **WHEN** a control is created with `size="field"`
- **THEN** its height is 34px on a pointer layout
- **AND** `sm`/`default`/`lg` remain 24/28/32 for dense chrome

#### Scenario: touch floor
- **WHEN** a phone layout needs the 44px touch floor
- **THEN** the height comes from `fieldHeightProp()`, `fieldHeight()` or
  `touchStyle()` at the call site
- **AND** the page does not write `height: 44`

### Requirement: One shell per composite field

A composite field (prefix/suffix plus input, or an input group) MUST draw
exactly one fill, one border and one focus ring. Inner controls MUST not draw a
second full shell, and the composite's child vocabulary MUST be the group's
addons/input/button parts. Every inline slot MUST share the shell's vertical
center axis and content band, not merely appear inside the shell's box.

#### Scenario: combobox prefix

- **WHEN** a Combobox has a prefix Select and a native trigger
- **THEN** the prefix Select is ghost (no fill, border or ring)
- **AND** the input is transparent inside the Combobox shell
- **AND** the chevron sits inside the same shell on the same vertical center
- **AND** the prefix's press row reaches the input's center: centerY delta 0,
  height delta at most 1px (the shell's two 1px edges), at 1280 and 390, in the
  34px field shell and the 44px touch shell

#### Scenario: a slot that is not stretched is not aligned

- **WHEN** a composite's inner trigger is positioned by the platform rather than
  laid out in its parent's flex flow (`nsh/base` places the Select trigger
  absolutely)
- **THEN** the component gives it an explicit full-height box (`height: "100%"`)
  and a ladder-derived `minHeight`; `alignSelf` alone MUST NOT be treated as a
  fix
- **AND** no page-level margin or padding compensates for the slot

#### Scenario: input group

- **WHEN** a screen composes an `InputGroup`
- **THEN** its direct children are `InputGroupAddon`, `InputGroupInput`,
  `InputGroupTextarea` or `InputGroupButton`
- **AND** no full `Input`, `Select` or `Combobox` is nested inside it

### Requirement: Segmented derives item height from its tray

The `Segmented` tray MUST be exactly one control height; its options MUST fill
the tray (`alignSelf: "stretch"`) rather than carry their own numeric height.
The tray MUST be content-sized by default; a full-width tray MUST make every
option grow to an equal share. Inside a `Field` a tray MUST be `size="field"`.

#### Scenario: two modes in a form field
- **WHEN** the credential mode switch renders with `size="field" fullWidth`
- **THEN** the tray is 34px tall (44 on touch)
- **AND** both options split the tray width
- **AND** no empty tail remains after the labels

#### Scenario: a dense tray in a form field
- **WHEN** a `Segmented` inside a `Field` keeps `size="sm"`/`default`/`lg`
- **THEN** the lint fails with `field-segmented-size`: the tray would sit on a
  different ladder step than the field control beside it

### Requirement: Field owns vertical rhythm

`Field`/`FieldGroup` own label, control and hint/error spacing. A control inside
a `Field` MUST NOT use numeric `marginTop`, `paddingTop` or `top` to fake
vertical alignment; alignment uses the control's fixed height plus
`alignItems: "center"` and token gaps. Every shell control in one `Field` MUST
declare the same height contract: all take the touch helper, or none does.

#### Scenario: credential row
- **WHEN** the credential Segmented and the reference Combobox are stacked in
  one Field
- **THEN** both controls resolve to the same `field` height
- **AND** their vertical gap is the Field's token gap (8px), not a manual offset
- **AND** the prefix text, input text and chevron share one vertical center

#### Scenario: mixed touch contract
- **WHEN** one shell in a Field passes `fieldHeightProp()`/`fieldHeight()`/
  `touchStyle()` and another shell in the same Field does not
- **THEN** the lint fails on the shell that skips the helper: the row would be
  44px beside 34px on a phone

### Requirement: The alignment lint gates deviations

`scripts/ui-alignment.mjs` MUST scan the screens with a self-test, and MUST
fail on: numeric control heights, a Segmented or Combobox without an explicit
size, a non-`field` size inside a Field, manual vertical offsets inside a Field,
nested full shells, an InputGroup child outside its vocabulary, a Combobox
prefix Select that is not ghost or carries its own height, a Segmented in a
Field without `size="field"`, and a Field whose shells mix the touch helper.

#### Scenario: regressed control
- **WHEN** a field control is changed back to `size="sm"` or a numeric height
- **THEN** the lint exits non-zero and names the file and line
- **AND** the same line passes when the size is `field` or the height comes from
  the touch helper

#### Scenario: prefix composition regresses
- **WHEN** a Combobox prefix Select loses `variant="ghost"`, gains a numeric
  height, or a Field mixes a touch-height shell with a ladder-only one
- **THEN** the named rule fires at the offending attribute's line
- **AND** the self-test's positive fixture (a ghost prefix, a field Segmented
  beside a touch Combobox) exits 0

#### Scenario: documented exception
- **WHEN** a legitimate historical use cannot be migrated in the change
- **THEN** it carries `ui-alignment: allow-<rule> <reason>`
- **AND** an exemption without a reason is still a violation

### Requirement: One column template per table

A `Table` MUST accept one `columns` list and give that same list to its header
row and every body row. A row MUST NOT fall back to per-row flex sizing when
the table declares a template. In template mode a cell MUST NOT carry its own
`flex` or `width`.

#### Scenario: the five identity tables

- **WHEN** the 员工 / 团队 / 账号 / 权限组 / 记录 tables render at 1024, 1280 or
  1440 (accounts and groups render their tables below 1440 by design)
- **THEN** every header cell and its data cell have the same x and width
  (difference at most 1px)
- **AND** the measured maximum before the fix was 221px (员工 1280)

#### Scenario: a legacy table

- **WHEN** a table passes no `columns`
- **THEN** its rows keep the flex fallback (a cell without `width` shares the
  row's room)
- **AND** existing two-column tables behave unchanged

### Requirement: The template contract fails closed

`columns` and a cell `width` MUST be mutually exclusive; passing both MUST
throw with a message naming the cell. A declared track count that disagrees
with the row's direct cell count MUST also throw. The static gate
`scripts/table-columns.mjs` MUST fail when a row goes back to flex, a screen
drops `columns`, a template cell keeps `width`, a track count mismatches, or
the employee status track is under 126px.

#### Scenario: a cell width beside columns

- **WHEN** a `Th`/`Td` inside a `columns` table passes `width={150}`
- **THEN** the render throws instead of silently ignoring the width

#### Scenario: a short template

- **WHEN** a row declares 6 tracks but renders 5 cells
- **THEN** the render throws naming the track and cell counts

#### Scenario: a flex regression

- **WHEN** `TableHeaderRow` or `TableBodyRow` stops using the shared template
- **THEN** `node scripts/table-columns.mjs --web web` exits non-zero and names
  the row, and its `--self-test` proves the rule fires

### Requirement: The employee status track fits two badges

The 员工 table's status track MUST be wide enough for the widest state
(「可用」 + 「已共享 N」) at 1024/1280/1440: at least 126px including padding,
declared as 136px. Every row's badges MUST stay inside the status cell and
MUST NOT paint into the 最近活动 column.

#### Scenario: the shared row

- **WHEN** a Bot row shows both 可用 and 已共享 1
- **THEN** the rightmost badge's right edge is at or before the status cell's
  right edge
- **AND** the status cell does not overlap the 最近活动 cell

#### Scenario: the phone face

- **WHEN** the 员工 chapter renders at 390
- **THEN** it uses the existing cards (no table)
- **AND** the page has no horizontal overflow
