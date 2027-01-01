# Spec delta: ui-composition — #738 residual (keel-preview-738-residual)

## ADDED Requirements

### Requirement: Weight Variant-only pick renders that machine state

A Weight MUST render the machine state the reviewer last chose. A Variant-only
pick (variant changed, State tab unchanged) MUST render that variant's machine
state with its mapped tab as the effective face state; a State pick, a URL
deep link and an entry switch MUST keep tab priority; first paint keeps tab
priority.

#### Scenario: Variant-only pick on the generic Weight face
- **WHEN** a reviewer opens `settings.about` and selects Variant `loading → loading` while the State tab stays `default`
- **THEN** the bay renders machine state `loading` (mapped tab `loading`), not the stale `online → default`
- **AND** a subsequent State pick (`error`) renders the machine state that maps to `error` (tab priority still wins)

#### Scenario: Variant-only pick through the real adapter
- **WHEN** `example.status-card` selects Variant `submitting → loading` or `failed → error` with the State tab still `default`
- **THEN** the production StatusCard renders `submitting` / `failed`
- **AND** `?variant=submitting&state=loading` still renders `submitting`

### Requirement: Canvas camera keys work from load

The `?mode=canvas` surface MUST own the keyboard from load. `+`/`-`/`0`/`f`
and arrows MUST change the camera transform with no preliminary click; initial
focus MUST stay on `canvas-camera-surface` after page cards mount; a focused
text input or control keeps its own keys.

#### Scenario: initial keyboard on the full canvas host
- **WHEN** `?mode=canvas` loads on the full preview host (both registries)
- **THEN** `document.activeElement` is `canvas-camera-surface` and `+`/arrows change the transform without a click
- **AND** page cards (board/records) mounted asynchronously do not steal focus
- **AND** after focusing a card with `查看` and pressing `0`, the camera returns to the browse overview at 75%

#### Scenario: focused input keeps its keys
- **WHEN** the canvas search input has focus and the reviewer types `=`
- **THEN** the input receives `=` and the camera scale does not change

### Requirement: Narrow anchor never covers the preview stage

At narrow widths (<520px, the sg picker compact breakpoint) the selected-entry
anchor MUST ride inside the panel scroll after the panel
(`preview-review-anchor`), not a fixed strip over the first screen. Its box
MUST NOT overlap the bay or panel body, the panel scroll MUST meet the dock,
and it keeps the dock clearance. At ≥520px the fixed `preview-review-scroll`
strip keeps its 168px max height and dock clearance.

#### Scenario: 390×844 first screen
- **WHEN** ComponentsPreview is measured at 390×844 on `BoardPage`
- **THEN** `preview-panel-scroll` meets the dock and the anchor's box starts after the bay/panel (zero overlap)
- **AND** the anchor is reachable by scrolling the panel host to the end above the dock ramp
