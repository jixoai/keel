# component-sizing Specification

## Purpose

Defines where a size comes from: the kit's typed tokens and helpers, never a
screen's own literal. It also fixes the shared corner geometry: every non-pill
rounded surface eases its corners into its edges.

## ADDED Requirements

### Requirement: A page writes no size number

A screen or the app root MUST NOT write a numeric size literal. The gate
`scripts/kit-size-lint.mjs` MUST fail every numeric value on a size, spacing,
type or radius property, whether a style-object property, a JSX numeric prop,
or a number inside the value expression. The scan masks comments and strings
with offsets preserved, so a multiline expression is one value. `0`, `1` and
strings are structural and pass; a multiplication step is a named role
(`step.depth`), never a numeric factor.

#### Scenario: the covered property set

- **WHEN** a screen writes a number on `width`, `height`, `minWidth`, `maxWidth`,
  `minHeight`, `maxHeight`, `flexBasis`, `basis`, the `space`
  gap/padding/margin family, `fontSize`, `lineHeight` or `borderRadius`
- **THEN** the gate reports each as `one-off-dimension`

#### Scenario: the debt-copy screen fails

- **WHEN** a new screen writes `width: 820, maxWidth: 1040, height: 760,
  minHeight: 150, width: 280, height: 64, maxWidth: 880, minWidth: 96`
- **THEN** `node scripts/kit-size-lint.mjs --web web` exits 1
- **AND** each of the eight is reported as `one-off-dimension`

#### Scenario: a JSX numeric prop fails

- **WHEN** a screen writes `<Dialog maxHeight={720} />`
- **THEN** the gate exits 1 with `one-off-dimension maxHeight: 720`

#### Scenario: a number inside an expression fails

- **WHEN** a value uses a ternary branch (`isMobile() ? 520 : 600`), a `??`
  fallback (`props.maxWidth ?? 1040`), a call argument (`Math.max(1040, 200)`),
  a subtraction (`windowSize().width - 32`), a product (`240 * 2`, `2 * 260`),
  an encoded literal (`+820`, `1e3`, `0x340`), or a value split across lines
- **THEN** each is reported as `one-off-dimension`

#### Scenario: the Skeleton exception is the only numeric shelf

- **WHEN** a screen writes `<Skeleton width={48} height={12} />`
- **THEN** the gate passes (a placeholder's content stand-in, documented)
- **AND** any other component with a numeric size prop fails

#### Scenario: an exemption carries a reason

- **WHEN** a line carries `kit-size: allow-one-off-dimension <text>`
- **THEN** that rule does not fail on that line
- **AND** an exemption without a reason is its own violation

### Requirement: Property-name spellings fold before the rules

Property-name spellings are folded before the rules run: identifier characters
written as `\uXXXX`/`\u{…}` are decoded first, then computed, bare bracket and
quoted keys fold to the plain property. A property name that still carries an
escape in key position MUST fail `escaped-name`: an escape hides the real
property from review. Key position is decided on the masked text at the raw
offsets, with comments and strings blanked and nothing decoded or folded, so
the same spelling in prose passes.

#### Scenario: an escaped property name

- **WHEN** a style object spells `height` as `\u0068eight:` or a computed
  `["height"]:` key
- **THEN** the gate folds the spelling to the plain property before checking
  its value
- **AND** a name still carrying an escape in key position fails `escaped-name`
- **AND** the same spelling inside a comment, string or template literal passes

### Requirement: Values are token reads

The values a page uses MUST be reads: `space.*`, `typeScale.*`, `radius.*`,
`iconSize.*`, `rowHeight.*`, `bandHeight.*`, `column.*`, `box.*`, `overlay.*`,
`overlayHeight.*`, `controlHeight(...)`, `touchTarget`, or a named shell
constant. There is no value allowlist: a value's membership in the token file
does not legalise a literal, because the same number can be a copied debt.

#### Scenario: a token read passes

- **WHEN** the same layout reads `maxHeight={overlay.form}`,
  `gap={space.md}`, `width={column.wide}`
- **THEN** the gate exits 0

### Requirement: A breakpoint is a named constant

A screen MUST NOT compare a window width inline in JSX; it MUST read a named
constant (`isMobile()`, `MODELS_COMPACT_MAX_WINDOW_PX`,
`PROVIDER_ACTIONS_STACK_MAX_WINDOW_PX`).

#### Scenario: inline comparison
- **WHEN** a screen writes `when={windowSize().width < 560}`
- **THEN** the gate fails `raw-window-width`
- **AND** after it reads a named constant the gate passes

### Requirement: The touch floor is a floor with one entry

The 44px floor MUST ONLY enter through `touchStyle(compact)` (a `minHeight`),
`touchTargetStyle(compact)` (`minWidth`/`minHeight`) or
`touchHeightProp(compact)` (an explicit height prop). `touchTarget` is the one
token; `BOOK_TOUCH_PX` derives from it.

#### Scenario: the floor does not cap content
- **WHEN** a compact control's content needs more than 44px
- **THEN** `touchStyle(true)` leaves it taller (no `height` is set)

### Requirement: Rounded surfaces carry the continuous curve

Every non-pill surface with a non-zero `borderRadius` — kit component, layout
block or screen — MUST carry `borderCurve: "continuous"` in the **same style
object**. The gate MUST be per style object (not per file), MUST ignore
comments, and MUST exempt pills (`radius.pill`, 9999) and zero radii.

#### Scenario: a comment cannot satisfy it
- **WHEN** a style object has `borderRadius: 8` and the only `borderCurve`
  mention is in a comment
- **THEN** the gate fails `rounded-without-curve`

#### Scenario: pills stay circular
- **WHEN** a surface has `borderRadius: radius.pill`
- **THEN** the gate passes without `borderCurve`
