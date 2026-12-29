# ui-kit delta (keel-sg-v2.11.0-bump)

## ADDED Requirements

### Requirement: Collapsible faces are explicit per host

The kit's `Collapsible` MUST expose the pinned Solid Glass `variant` contract
(`"framed" | "bare"`, default `"framed"`). A disclosure hosted inside a caller
`Card` MUST use `variant="bare"` so the Card provides the one outer face and
the disclosure paints no root panel, padding or ring; a disclosure in a dialog
or standalone region without an outer Card keeps the default `framed` face.

#### Scenario: Card-hosted disclosure is bare

- **WHEN** a settings `Collapsible` sits inside a `Card` (`settings-advanced`,
  `settings-models-diagnostics`, `settings-plugin-diagnostics`,
  `settings-update-advanced`)
- **THEN** it renders `variant="bare"`: the root has no backgroundColor,
  boxShadow or cornerRadii, and the trigger row has the control radius 11
- **AND** the host `Card` keeps its 14 pt corners and its outer shadow layers

#### Scenario: standalone or dialog disclosure stays framed

- **WHEN** a `Collapsible` has no outer `Card` (e.g. `model-advanced` in
  `ModelMetadataDialog`'s FieldGroup)
- **THEN** it renders the default `framed` face: root 14 pt continuous corners
  with the panel shadow layers, and the trigger row at concentric
  `concentric(R.card, 6)` = 8

#### Scenario: variants share props, a11y and state

- **WHEN** a disclosure is rendered in either variant
- **THEN** its `open`/`onOpenChange`, title/description/icon, `accessibilityLabel`
  and `testID` contract, the content region and motion are identical, and the
  trigger reports `role="button"` with `expanded` state
