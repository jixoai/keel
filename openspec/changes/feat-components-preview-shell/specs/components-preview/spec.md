# Components Preview

## Purpose

Define the standalone ComponentsPreview review app that extends the existing kit gallery without changing production route behavior. The app is the review surface for real kit entries and explicitly isolated preview entries.

## ADDED Requirements

### Requirement: The preview app MUST use one manifest and generated registries

The standalone preview app MUST resolve entries through the shared manifest and generated registries. It MUST NOT maintain a second hand-written inventory.

#### Scenario: A registered kit entry is rendered
- **WHEN** a reviewer opens ComponentsPreview
- **THEN** the selected entry is resolved through the manifest and generated registry
- **AND** the preview identifies its category, source kind, source name, supported states, and current scenario

#### Scenario: A registry entry is missing or stale
- **WHEN** the manifest and generated registry disagree
- **THEN** the preview gate exits non-zero with the missing or stale entry identified
- **AND** the generated registry is regenerated rather than hand-edited

### Requirement: Every public kit component MUST be accounted for

Every public renderable component MUST appear as a preview entry or declared composite child. Non-renderable exports MUST have a non-empty reason in the manifest's `excludedExports` map, and the gallery gate MUST fail on unclassified exports.

#### Scenario: A public export is added
- **WHEN** a new public renderable export appears in the kit registry
- **THEN** it is covered by an entry or composite declaration before the preview gate passes
- **AND** an exclusion requires a non-empty rationale

### Requirement: Preview registry sources MUST remain isolated

The product `/kit` host MUST resolve kit entries only. Preview-only entries MUST be reachable only through the standalone ComponentsPreview host, and preview renderers MUST NOT be imported by manifest composition functions.

#### Scenario: Product `/kit` resolves its registry
- **WHEN** the product `/kit` route is rendered or its bundle is inspected
- **THEN** it resolves only the kit registry and contains no preview-only renderer module

### Requirement: Preview entry schemas MUST preserve existing fields

Each entry MUST preserve `name`, `aliases`, `group`, `base`, `compose`, `wide`, `states`, `note`, and the existing `press` state. Entries without meaningful variants MUST declare `no-variants`.

#### Scenario: Existing press entry remains available
- **WHEN** the gallery renders the Card press example
- **THEN** the `press` state and its existing coverage key remain discoverable by the manifest and gate

### Requirement: The preview app MUST expose variant and state controls

The preview MUST expose selectors for the current entry, variant, and state. Unsupported combinations MUST be explicit and MUST NOT be presented as successful component renders.

#### Scenario: A reviewer selects a supported state
- **WHEN** the reviewer selects a declared supported variant and state
- **THEN** the real component renders using that scenario's props
- **AND** the active entry, variant, and state remain machine-readable and visible in the review surface

#### Scenario: A reviewer selects an unsupported state
- **WHEN** the reviewer selects a known state that the entry declares unsupported
- **THEN** the preview renders a visible `ui-preview-support-unsupported` semantic marker and explanation
- **AND** it MUST NOT render a default or empty component while claiming the requested state is rendered

### Requirement: The preview app MUST demonstrate measured container-sensitive behavior

The preview app MUST include a preview-only responsive composite with named 320px and 720px container scenarios rendered inside one fixed viewport. The demonstration MUST prove a concrete layout change while `window.innerWidth` remains unchanged.

#### Scenario: The fixed viewport receives two container widths
- **WHEN** the reviewer switches the responsive composite from 320px to 720px
- **THEN** the measured layout changes from one column to two columns
- **AND** evidence records the viewport width separately from the container width and child rectangles

### Requirement: Theme selection MUST be preview-local

The preview app MUST support dark and light review scenarios without mutating production appearance state or storage keys.

#### Scenario: A reviewer switches preview theme
- **WHEN** the reviewer selects dark or light in ComponentsPreview
- **THEN** the preview surface and selected entry use the corresponding Keel theme tokens
- **AND** evidence records the resolved scheme and computed surface/foreground values
- **AND** `keel:appearance` remains unchanged

### Requirement: The preview app MUST preserve the existing `/kit` contract

The change MUST keep the existing developer `/kit` route and its 390/768/1280 default/disabled/error gallery contract, while the standalone ComponentsPreview may add its own 375/390/768/1024/1440 evidence matrix. ComponentsPreview MUST NOT be added to product navigation.

#### Scenario: Existing standalone gallery gate runs
- **WHEN** `scripts/kit-gate.sh` runs the standalone `web/kit` build at `/?mode=kit`
- **THEN** the existing gallery contract remains covered at 390, 768, and 1280
- **AND** the additional ComponentsPreview scenarios are reported separately

#### Scenario: Product `/kit` dev route remains isolated
- **WHEN** a packaged product build launched with `?fixture=1` directly opens `/kit`
- **THEN** the existing dev-only route guard and kit-only registry behavior remain intact at 390, 768, and 1280
- **AND** a production launch without fixture resolves `/kit` to workspace
- **AND** the product bundle contains no module from `web/kit/preview/**`

### Requirement: Preview evidence MUST be bound to the current build

The preview capture MUST produce `openspec/changes/feat-components-preview-shell/evidence/preview/report.json`, screenshots, and a script-generated HTML report. The structured report MUST include `schemaVersion`, build identity, route, viewport, theme, container, entry/variant/state/scenario, semantic markers, geometry, screenshots, and computed uncovered scenarios.

#### Scenario: A preview evidence run completes
- **WHEN** the capture script renders the required ComponentsPreview scenarios
- **THEN** all required files are present and the report records their measured facts
- **AND** missing or failed scenarios make `uncovered` non-empty and exit non-zero
- **AND** an unavailable route or state is marked `UNCOVERED` rather than inferred from source code
