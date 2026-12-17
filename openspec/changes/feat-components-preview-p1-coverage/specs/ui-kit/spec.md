# ui-kit Specification

## ADDED Requirements

### Requirement: NumberInput MUST be a reusable Keel kit export

The kit MUST export `NumberInput` from `web/src/ui/kit`, derived from
shadcn-nsh v0.20.0's number-input API and built on `nsh/base` `NumberInput`
with Keel tokens. It MUST support controlled/uncontrolled values,
`min`/`max`/`step`, the upstream `pair` and `split` step layouts, the kit size
ladder, `invalid`, `disabled`, `readOnly`, prefix/suffix slots, a focus-within
ring and a dimmed disabled face.

#### Scenario: NumberInput types and steps like the native spin button
- **WHEN** a user types a number or presses Up / Down (or the native step buttons)
- **THEN** the value and `onValueChange` follow the typed/stepped number, steps stop at `min`/`max`, a submitted out-of-range value is held to them, a disabled field rejects keys, and an invalid field stays editable with the destructive edge

### Requirement: PasswordInput MUST be a reusable Keel kit export

The kit MUST export `PasswordInput` and `PasswordInputToggle` from
`web/src/ui/kit`, derived from shadcn-nsh v0.20.0's password-input API and
composed from the kit's `InputGroup` parts with the native masked input. It
MUST support controlled/uncontrolled visibility (`visible` /
`defaultVisible` / `onVisibleChange`), value/defaultValue/onChange,
`invalid`, `disabled`, `autoComplete` (default `current-password`) and a
trailing eye whose label reflects what the press does.

#### Scenario: PasswordInput masks, reveals and honors disabled state
- **WHEN** a user types into the field or presses the eye, and the app controls focus/visibility
- **THEN** the text is masked while `visible` is off and revealed while on, the eye's accessibility label flips between "显示密码" and "隐藏密码", controlled visibility waits for the app's value, and a disabled password rejects the eye's press while an invalid password stays usable

### Requirement: Status MUST be a reusable Keel kit export

The kit MUST export `Status` from `web/src/ui/kit`, derived from shadcn-nsh
v0.20.0's status API and built on the kit's tokens. It MUST render a round dot
and a one-line label with a `status` role, tint both only for a tone that
carries meaning, support the upstream tone set
(`neutral`/`primary`/`success`/`warning`/`destructive`/`info`), and allow
per-part style overrides.

#### Scenario: Status renders each tone and an empty label honestly
- **WHEN** a `Status` is rendered with a tone or with an empty label
- **THEN** the row exposes the `status` role and its label, the dot and word take the tone's ink (neutral stays muted), and the empty label renders a dot with no word under the neutral accessible name "状态"

### Requirement: P1 coverage inventory MUST record the new counts

`web/kit/preview/shadcn-nsh-coverage.md` MUST mark `number-input`,
`password-input` and `status` as covered with Keel kit export file:line
evidence, MUST record covered 46 / page-fitted 13 / missing 28 / total 87 and
P1 reduced from 16 to 13, and MUST keep the Apple catalog wording honest about
the modules it renders (9 missing + 5 kit-covered + 7 page-fitted of 21).

#### Scenario: P1 coverage table reflects the extraction
- **WHEN** the coverage inventory is reviewed after this change
- **THEN** the three slugs are covered with file:line evidence, the summary counts and P1 list match covered 46 / page-fitted 13 / missing 28 / total 87 (P1 13), and the Apple catalog note no longer counts the three slugs as `missing`
