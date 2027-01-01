# Spec delta: ui-composition — #738 residual (keel-preview-738-residual)

## ADDED Requirements

### Requirement: Weight Variant pick renders that machine state

A Weight MUST render the machine state the reviewer last chose. With the
sg-v2.14.1 `syncStateToVariant` prop enabled, a Variant pick whose mapped
`props.previewState` is declared syncs the State tab to it; an unmapped or
undeclared Variant keeps the pair-diff fallback (variant wins). A State pick,
URL deep link and entry switch keep tab priority; first paint keeps tab
priority.

#### Scenario: Variant pick on the generic Weight face
- **WHEN** a reviewer opens `settings.about` and selects Variant `loading → loading`
- **THEN** the State tab syncs to `loading` (`loading → loading · loading`) and the bay renders machine state `loading`, not the stale `online → default`
- **AND** a subsequent State pick (`error`) renders the machine state that maps to `error` (tab priority still wins)

#### Scenario: Variant pick through the real adapter
- **WHEN** `example.status-card` selects Variant `submitting → loading` or `failed → error`
- **THEN** the State tab syncs to `loading` / `error` and the production StatusCard renders `submitting` / `failed`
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

### Requirement: An open modal layer holds the canvas camera shortcuts

While any modal, sheet or popup layer is open over the canvas — a forced
`overlay=Dialog:open`, a card's contained Dialog/AlertDialog/Sheet or anchored
popup bay, a page wrapper's canvas dialog, or a web-host top-layer
dialog/listbox/menu — the canvas camera shortcuts MUST NOT fire, including the
`Escape`→fit path. Closing the last layer MUST re-arm them; a focused text
input keeps its keys.

#### Scenario: forced Dialog overlay holds and re-arms the camera keys
- **WHEN** `?mode=canvas&overlay=Dialog:open` is open and the reviewer presses `=`, `Escape`, or `ArrowDown`
- **THEN** the camera stays at 100%, does not fit or pan, and the focused Dialog card is not dropped
- **AND** closing the overlay through the toolbar state control re-arms `=` (100% → 120%), `0` (→ 75%), and `Escape`→fit

#### Scenario: popup listbox blocks camera keys
- **WHEN** a Select popup listbox opened by a canvas card is visible and the reviewer presses `=`
- **THEN** the camera scale does not change until the popup closes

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
