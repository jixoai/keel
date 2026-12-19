# solid-glass-adoption delta (keel-ui-sg-as-is)

## ADDED Requirements

### Requirement: Keel kit primitives consume Solid Glass as-is

`Button`, `IconButton` and `Badge` MUST render the pinned Solid Glass
components (`sg-v1.5.3`) without re-drawing Keel's visual layer, and Keel MUST
keep only prop/behaviour adaptation at the kit boundary.

#### Scenario: the deleted visual layer stays deleted

- **WHEN** `web/src/ui/kit/components/button.tsx` and `badge.tsx` are inspected
- **THEN** they contain no Keel surface/ink/hover/active geometry table, no
  `SQUARE_PX`, no fixed Button heights or label typography, and no fixed Badge
  20px/12px/4px/1px pill
- **AND** the Button's `variant`/`size`/`icon`/`iconTrailing`, disabled fade,
  focus ring and `selected` treatment resolve from sg; the Badge's `tone`,
  surface and state resolve from sg, and its `disabled` prop is interaction-only
  (no paint: sg's Badge has no disabled state)
- **AND** no `nsh/base` fallback branch exists for disabled, destructive or
  call-site focus styling

#### Scenario: only the adaptation surface remains

- **WHEN** the two facades are read
- **THEN** they still accept every pre-S1 public prop and export, including
  `ButtonGroup`
- **AND** they translate `variant` and `size` names to sg's (`default`→`md`,
  `field`→`md`, `icon`→sg IconButton), map `icon`/`iconTrailing` through
  `glassIconName`; all 56 names map directly (no Keel glyph fallback and no
  `leading`/`trailing` fallback slots), use sg's native `tooltip` string for the product's
  one-line hints (the controlled Tooltip harness keeps a wrapper),
  keep the `hoverStyle`/`activeStyle` wrapper Views (sg has no such props), the
  `invalidRing` and the 44px touch floor, and forward `loading`/`onPress`/
  `disabled`/`selected`/a11y/`testID`
- **AND** the Badge keeps its interactive outer View, `truncate` (API-only: no
  product call site today) and the layout/visual style split
- **AND** no Badge opacity/disabled paint is added: `disabled` only rejects
  presses and reports the a11y state

#### Scenario: the accepted visual baseline changes are recorded

- **WHEN** the S1 evidence report is read
- **THEN** it names sg's native measures (Button 28/34/40, IconButton 26/32/38,
  Badge md type/padding) and the pass-through `selected` glass state as the new
  baseline
- **AND** it records the dropped call-site `focusStyle` inset rings (eight
  Button/IconButton call sites (of 46 `focusStyle=` occurrences in web/src;
  the other 38 are controls that still honor it): messages ×4,
  attachment-row ×2, command-invocation ×2), the after-only model-picker warning state shot and
  the `borderColor` change as known S1 changes, without a facade shim

### Requirement: Contrast is asserted on sg's own palette

Keel MUST NOT alter the Solid Glass palette or ink to pass a contrast gate. The
S1 evidence MUST assert every Button variant and Badge tone at >=4.5:1 in light
and dark; a below-threshold pair is reported upstream, not excused.

#### Scenario: contrast evidence is honest

- **WHEN** the evidence script measures every Button variant and Badge tone in
  light and dark
- **THEN** it writes the measured ratio for each pair
- **AND** the run fails on any ratio below 4.5:1 (there is no allowlist)
- **AND** a failing pair is reported upstream and not fixed by a Keel colour

#### Scenario: no Keel palette override returns

- **WHEN** the branch diff is read
- **THEN** no file under `web/src/ui/kit` writes a Keel colour to make an sg
  control pass contrast
- **AND** `web/theme.solid-glass.json` carries only the stock sg tokens (the
  dependency bump owns any token addition)

### Requirement: S2–S4 keep the same as-is direction

The follow-on slices MUST continue the as-is consumption and MUST each land as
its own change, review and evidence batch.

#### Scenario: the follow-on scope is recorded

- **WHEN** this change is archived
- **THEN** the proposal records S2 (NativeShell/AppShell adoption and
  `window.transparent`), S3 (remaining primitives migrated as-is in batches)
  and S4 (old kit styles/tokens/files deleted once unused)
- **AND** none of S2–S4 is claimed as implemented here
