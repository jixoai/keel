# ui-alignment Specification Delta — keel-credential-prefix-align

## MODIFIED Requirements

### Requirement: One shell per composite field

A composite field (prefix/suffix plus input, or an input group) MUST draw
exactly one fill, one border and one focus ring. Inner controls MUST not draw a
second full shell, and the composite's child vocabulary MUST be the group's
addons/input/button parts. Every inline slot MUST share the shell's vertical
center axis and its content band, not merely appear inside the shell's box.

#### Scenario: combobox prefix

- **WHEN** a Combobox has a prefix Select and a native trigger
- **THEN** the prefix Select is ghost (no fill, border or ring)
- **AND** the input is transparent inside the Combobox shell
- **AND** the chevron sits inside the same shell on the same vertical center
- **AND** the prefix's own press row reaches the input's center: its centerY
  delta is 0 and its height delta is at most 1px (the shell's two 1px edges),
  at 1280 and at 390, in the 34px field shell and the 44px touch shell

#### Scenario: a slot that is not stretched is not aligned

- **WHEN** a composite's inner trigger is positioned by the platform rather
  than laid out in the parent's flex flow (nsh/base places the Select trigger
  absolutely)
- **THEN** the component gives it an explicit full-height box (`height:
  "100%"`) and a ladder-derived `minHeight`; `alignSelf` alone MUST NOT be
  treated as a fix
- **AND** no page-level margin or padding compensates for the slot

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
