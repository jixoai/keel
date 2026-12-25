# icon-source Specification

## Purpose

Defines what an icon is: a drawn glyph from the one icon catalog, never a
character. It keeps symbols available as prose while failing them in an icon
role, in every source form a page can write.

## ADDED Requirements

### Requirement: One icon catalog

Every product icon MUST come from `web/src/ui/icons.tsx` (the `Icon`
component) or a brand asset. A screen MUST NOT inline an SVG path or draw an
icon from a character.

#### Scenario: a trailing external-link glyph
- **WHEN** a button needs the "opens elsewhere" mark
- **THEN** it passes `iconTrailing="external"`
- **AND** its `label` is words only

### Requirement: A lone or edge symbol is an icon

The gate `scripts/kit-icon-lint.mjs` MUST fail a screen when a symbol is used
as an icon: a lone JSX text or expression child, a symbol written as an HTML
entity, a non-space edge character of a `label`/`text`/`title`/`children` prop
(including template literals), a pressable `<Text>` that is one symbol, or a raw
SVG path literal. A symbol with non-space characters on both sides is prose and
MUST pass; a separator (`/`) MUST NOT excuse an edge symbol.

#### Scenario: source forms of a symbol icon
- **WHEN** a screen writes `<Text>\n×\n</Text>`, `{'×'}`, `&#x2715;`, `&times;`,
  ``label={`${host} ↗`}``, `children="✕"`, `<Text role="button">×</Text>`, or
  `"M12 5v14"`
- **THEN** the gate fails each form
- **AND** `正在读取…`, `引擎 → 挂载 → 绑定`, `j / ↓ 下一行` and `2 × Linen shirt` pass
- **AND** `打开 / ↗` fails because the separator does not excuse the edge symbol

#### Scenario: a close glyph mistaken for an icon
- **WHEN** a screen renders `<Text>×</Text>` as a dismiss control
- **THEN** the gate fails `symbol-child`
- **AND** the fix is an `IconButton icon="x"` with a label

#### Scenario: the template-literal slot
- **WHEN** a button writes ``label={`${endpointHost()} ↗`}``
- **THEN** the gate fails `symbol-icon-slot`

#### Scenario: prose keeps its arrow
- **WHEN** a description reads `引擎 → 挂载 → 绑定`
- **THEN** the gate passes

#### Scenario: an exemption is scoped to its line
- **WHEN** a line carries `kit-icon: allow-symbol-child <text>`
- **THEN** that rule does not fail on that line or the line above
- **AND** an exemption without a reason is its own violation
- **AND** a waiver at the top of the file does NOT waive a distant line

### Requirement: Icon canvases are decorative

The `Icon` component's `Canvas` MUST set `accessibilityElementsHidden`; the
accessible name belongs to the press target or the surrounding text. The gate
MUST fail a `Canvas` in `web/src/ui/icons.tsx` that omits it.

#### Scenario: a named control
- **WHEN** an `IconButton` shows `icon="x"`
- **THEN** its `label` is the accessible name
- **AND** the Canvas is hidden from AT

### Requirement: The gate is proven, not assumed

The lint MUST ship a `--self-test` whose fixture fails every rule and whose
prose fixture passes; the CI step and `scripts/kit-gate.sh` run the self-test
before the real scan.

#### Scenario: the negative control runs first
- **WHEN** the CI step or `scripts/kit-gate.sh` runs
- **THEN** `kit-icon-lint.mjs --self-test` runs before `--web web`
- **AND** a fixture that fails no rule fails the gate
