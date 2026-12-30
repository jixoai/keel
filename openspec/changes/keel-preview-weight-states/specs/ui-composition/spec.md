# Spec delta: ui-composition — preview panel (keel-preview-weight-states, #717)

## ADDED Requirements

### Requirement: ComponentsPreview mounts the sg PreviewPanel over a registry catalog

ComponentsPreview MUST mount the NSH-Solid-Glass public `PreviewPanel` over a
catalog built at runtime from `weightRegistry()`. Each `WeightMeta` MUST be one
entry: variants are its machine states, states are the mapped `PreviewStateId`
tabs. Kit/page entries keep their manifest behavior on the same seven tabs.
Coverage MUST be computed from real data; uncovered rows name owner + reason.

#### Scenario: state panel per Weight
- **WHEN** a reviewer selects a Weight in ComponentsPreview
- **THEN** every declared machine state is selectable and renders real mapped content
- **AND** the simulated data binding comes from real fixture/store seams
- **AND** a tab the machine never maps shows an explanation naming that tab, not a substitute face

#### Scenario: domain adapters resolve, with a generic fallback
- **WHEN** a domain ships `web/src/weights/<domain>/preview.tsx` exporting `weightRenderers`
- **THEN** `web/kit/gen-weight-renderers.mjs` generates its static import and its renderer replaces the generic face
- **AND** `gen-weight-renderers.mjs --check` fails when that file is stale
- **AND** without an adapter the Weight renders `GenericWeightFace` with its real metadata and an honest runtime note

#### Scenario: coverage is honest
- **WHEN** coverage is generated
- **THEN** the UNCOVERED list is computed from the real coverage table, manifest, registry and route union
- **AND** a non-renderable entry names its owner and reason instead of being faked
