# ui-craft delta: keel-ui-doctrine-gate

## ADDED Requirements

### Requirement: UI design doctrine static gate

The client MUST ship a static doctrine gate (`scripts/ui-doctrine-lint.mjs`)
scanning `web/src/**`, `web/kit/**` (`.tsx`/`.ts`/`.css`), `web/locales/*.json`
and `web/App.tsx`. Tests, harnesses, fixtures, evidence/preview hosts and the
vendored `web/src/open-intelligent/ui/**` MUST be excluded; the Keel-owned
`web/src/open-intelligent/catalog/**` route MUST be scanned.

#### Scenario: self-test proves every rule and the ratchet negative case
- **WHEN** `node scripts/ui-doctrine-lint.mjs --self-test` runs
- **THEN** every rule fires on its bad fixture, the clean fixture reports 0 findings, a scroll-fade mask is reported exempt, a reasonless inline exemption fails, and a new ratchet finding is fresh while an existing one passes

#### Scenario: a new product violation fails the gate
- **WHEN** a scanned file adds `textTransform: "uppercase"` (or any other rule's pattern) not present in the baseline
- **THEN** `node scripts/ui-doctrine-lint.mjs --web web` prints the file:line finding and exits 1

#### Scenario: no external toolchain needed
- **WHEN** the gate runs without NSH or npm dependencies
- **THEN** it uses only Node builtins and exits 0 on a baseline-only tree

### Requirement: Keel-adapted doctrine rules

The gate MUST check the Keel-adapted rules: no-sparkles-icon, no-flashing-dot,
no-colored-left-border, no-zero-padded-number, no-eyebrow-uppercase,
no-middot-separator, no-mono-in-menu-item, no-generic-submit-button,
no-selected-weight-change, no-decorative-gradient, no-nested-modal, and
`exemption-without-reason`.

#### Scenario: each rule maps to Keel syntax
- **WHEN** inline `style` objects, string icon names, `font.mono`, JSX text or locale JSON carry a doctrine violation
- **THEN** the scanner reports it with file, line, rule and a message

#### Scenario: a pulsing rect is not a flashing dot
- **WHEN** an animated style object is a rounded rect or the streaming caret (width != height)
- **THEN** `no-flashing-dot` does not report it

### Requirement: Baseline ratchet only shrinks

The gate MUST compare findings against `scripts/ui-doctrine-baseline.json`
keyed by file+rule+detail fingerprint without line numbers. Existing entries
MUST pass; a new entry MUST fail exit 1; `--update-baseline` MUST print a +/-
diff and tighten the baseline.

#### Scenario: moved code is not a new violation
- **WHEN** an unchanged hit moves to another line
- **THEN** its fingerprint still matches the baseline entry and the gate exits 0

#### Scenario: fixed hits shrink the baseline
- **WHEN** existing hits disappear and `--update-baseline` runs
- **THEN** the baseline removes those entries and prints the resolved lines

### Requirement: Design-doctrine exemptions

The gate MUST exempt the scroll-fade mask (`pointerEvents: "none"` plus a
fully transparent gradient stop), the Solid Glass shell-material gradient in
`web/src/ui/kit/layout/materials.ts`, provider brand names containing `·`,
neutral border hairlines, and vendored `web/src/open-intelligent/ui/**`.

#### Scenario: scroll fade passes
- **WHEN** `web/src/screens/model-picker.tsx` paints its top scroll fade
- **THEN** the scanner reports an exemption (not a fresh finding) and the gate exits 0

#### Scenario: vendored upstream is not edited
- **WHEN** `web/src/open-intelligent/ui/icons.tsx` carries an upstream sparkles glyph
- **THEN** the gate does not fail it, and `design.md` records it as an upstream residual

### Requirement: CI runs the doctrine gate in `gates`

The `gates` job MUST run `node scripts/ui-doctrine-lint.mjs --self-test` and
`node scripts/ui-doctrine-lint.mjs --web web` as a Node-only step, so a new
doctrine violation blocks the PR before the product is built.

#### Scenario: PR with a fresh hit fails `gates`
- **WHEN** a pull request adds a non-baselined violation to a scanned file
- **THEN** the `ui-doctrine lint` step exits 1 and the `gates` job fails
