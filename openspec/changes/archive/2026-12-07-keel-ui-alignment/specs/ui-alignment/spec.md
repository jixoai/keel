# ui-alignment Specification

## Purpose

Defines the one height ladder and the one composition geometry for field
controls, so a form row can combine a segmented control, a text input, a select
and a composite group without drifting heights, nested borders or off-axis
text.

## ADDED Requirements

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
addons/input/button parts.

#### Scenario: combobox prefix
- **WHEN** a Combobox has a prefix Select and a native trigger
- **THEN** the prefix Select is ghost (no fill, border or ring)
- **AND** the input is transparent inside the Combobox shell
- **AND** the chevron sits inside the same shell on the same vertical center

#### Scenario: input group
- **WHEN** a screen composes an `InputGroup`
- **THEN** its direct children are `InputGroupAddon`, `InputGroupInput`,
  `InputGroupTextarea` or `InputGroupButton`
- **AND** no full `Input`, `Select` or `Combobox` is nested inside it

### Requirement: Segmented derives item height from its tray

The `Segmented` tray MUST be exactly one control height; its options MUST fill
the tray (`alignSelf: "stretch"`) rather than carry their own numeric height.
The tray MUST be content-sized by default; a full-width tray MUST make every
option grow to an equal share.

#### Scenario: two modes in a form field
- **WHEN** the credential mode switch renders with `size="field" fullWidth`
- **THEN** the tray is 34px tall (44 on touch)
- **AND** both options split the tray width
- **AND** no empty tail remains after the labels

### Requirement: Field owns vertical rhythm

`Field`/`FieldGroup` own label, control and hint/error spacing. A control inside
a `Field` MUST NOT use numeric `marginTop`, `paddingTop` or `top` to fake
vertical alignment; alignment uses the control's fixed height plus
`alignItems: "center"` and token gaps.

#### Scenario: credential row
- **WHEN** the credential Segmented and the reference Combobox are stacked in
  one Field
- **THEN** both controls resolve to the same `field` height
- **AND** their vertical gap is the Field's token gap (8px), not a manual offset
- **AND** the prefix text, input text and chevron share one vertical center

### Requirement: The alignment lint gates deviations

`scripts/ui-alignment.mjs` MUST scan the screens with a self-test, and MUST
fail on: numeric control heights, a Segmented or Combobox without an explicit
size, a non-`field` size inside a Field, manual vertical offsets inside a Field,
nested full shells, and an InputGroup child outside its vocabulary.

#### Scenario: regressed control
- **WHEN** a field control is changed back to `size="sm"` or a numeric height
- **THEN** the lint exits non-zero and names the file and line
- **AND** the same line passes when the size is `field` or the height comes from
  the touch helper

#### Scenario: documented exception
- **WHEN** a legitimate historical use cannot be migrated in the change
- **THEN** it carries `ui-alignment: allow-<rule> <reason>`
- **AND** an exemption without a reason is still a violation
