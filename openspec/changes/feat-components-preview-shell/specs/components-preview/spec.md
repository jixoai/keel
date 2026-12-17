# Components Preview

## Purpose

Define the standalone ComponentsPreview review app that extends the existing kit gallery without changing production route behavior. The app is the review surface for real kit entries and explicitly isolated preview entries.

## ADDED Requirements

### Requirement: Canvas mode MUST show the complete canonical live inventory together

Canvas mode MUST represent each canonical manifest id once as live, read-only, or explicitly BLOCKED/UNCOVERED. Safe entries use real generated renderers; single-item and canvas share entry rendering, while kit mode remains independent. No duplicate inventory, bitmap, recursive entry, or NSH edit is allowed. Production `web/src/**` edits follow the 12-file carve-out below. See design for card counts, provider and safety details.

#### Scenario: A reviewer opens the all-components overview
- **WHEN** the reviewer opens `?mode=canvas`
- **THEN** every canonical id appears exactly once in a grouped card; safe entries are live and unsafe-to-mount entries are explicitly BLOCKED/UNCOVERED or read-only, never omitted or faked
- **AND** status reports `canonicalCount`, `liveCount`, `blockedCount`, and `readOnlyCount`; blocked includes both BLOCKED and UNCOVERED cards (reported separately), and `liveCount + blockedCount + readOnlyCount = canonicalCount` (current source: 53 kit + 3 preview entries = 56), excluding helpers/types
- **AND** acceptance requires exact canonical/rendered id-set equality, no duplicate ids, and each card classification backed by actual rendered evidence or an explicit safety/limitation record
- **AND** Fit shows an overview, explicitly not coverage of all variants/states

#### Scenario: A reviewer interacts with a compound or storage-affecting demo
- **WHEN** the reviewer uses a live card's controls
- **THEN** actual component state responds under its proper provider, including InputGroup
- **AND** storage-affecting layout demos use public controlled/non-persisting APIs or show an explicit read-only limitation; an unsafe mount is BLOCKED/UNCOVERED, never faked
- **AND** production appearance/settings/pane keys remain unchanged, without restoring or clearing storage to conceal writes

### Requirement: Production edits MUST stay within the 12-file carve-out

Production `web/src/**` edits MUST stay within the 12-file carve-out: 11 shared kit/theme files (`web/src/ui/kit/**`, `web/theme.json`) for 4px token alignment, controlled-open pass-through, and preview-only opt-out props, plus the 390 board state-chip touch-floor minimum in `web/src/screens/board/queue.tsx`. The five overlay-spacing files (dialog, popover, context-menu, dropdown-menu, tooltip) are split out to a separate change with real open-state evidence and are not part of this change.

#### Scenario: A reviewer audits the production carve-out
- **WHEN** the reviewer audits the production diff of this change
- **THEN** only the 12 recorded files are changed and the five overlay-spacing files are absent
- **AND** each changed file has before/after production regression evidence or an explicit opt-in exemption

### Requirement: Canvas navigation MUST use a bounded, measurable camera without stealing controls


The preview MUST transform live Views using NSH transform/responder patterns, with local camera scale/pan, a finite generous world derived from actual group/card bounds, pointer-anchored Ctrl/Meta-wheel zoom, centroid-anchored pinch, two-axis wheel and mouse/touch pan, existing-kit +/-/Fit/Reset, and keyboard navigation. Interaction ownership MUST protect editable inputs, child controls, selectable text, nested scroll owners, and overlays. Camera transforms MUST NOT remount demos.

#### Scenario: A reviewer navigates and finds a readable component
- **WHEN** the reviewer pans, zooms, searches/jumps to a card, uses Fit, or uses Reset
- **THEN** measured View transforms and hit targets follow the camera, zoom stays within declared bounds, Fit contains all actual cards, jump centers the chosen demo at 100%, and Reset centers the first card at 100%
- **AND** all other cards remain mounted, search with no match offers clear-search recovery, and toolbar/status remain untransformed and reachable on mobile
- **AND** camera-owned keyboard arrows/+/-/Fit/Reset and card navigation work with visible focus; release/cancel/terminate ends gestures cleanly

#### Scenario: A reviewer edits a control instead of navigating
- **WHEN** an input, textarea, editable selection, child control, nested scroller, or open overlay owns an interaction
- **THEN** typing, selection, arrows, space, wheel, touch and pointer behavior remain owned by that target and do not move the camera
- **AND** transformed visible controls activate their actual intended target at different scales and nonzero pan, and overlay dismissal restores its invoking control

### Requirement: Canvas evidence MUST be fresh and prove rendered camera behavior

Canvas evidence MUST use a fresh package/run directory; historical root reports/assets remain immutable and root hashes match before/after. The run records `keyboardMatrix` rows (`key`, expected/actual action, status, focus owner; including Home/End), camera/card bounds, ids, gestures, hit-testing, focus, mobile/theme/storage and screenshots. See design for rollup and evidence detail.

#### Scenario: A new canvas evidence run is reviewed
- **WHEN** a new packaged canvas run captures overview and readable targets at 375x667, 390x844, 768x1024, and 1440x900 in dark/light
- **THEN** settled frame-boundary screen rectangles match camera/world transforms within 1 CSS px; unclamped pointer/pinch anchors and normalized pan deltas match within 1 CSS px, or the affected host coordinate path is explicitly UNCOVERED
- **AND** actual transformed-control hits, camera keyboard pan/zoom/Fit/Reset and next/previous-card navigation, focus safety, both pan axes, wheel/pinch, Fit/search/Reset, clamps, cancellation and unchanged single-item/kit modes have evidence or explicit UNCOVERED status
- **AND** the external NSH semantic-class collector gate stays BLOCKED/UNCOVERED, never PASS based on testID/data-* or DOM mutation; independent Shell behavior may proceed with non-marker evidence

#### Scenario: A camera, keyboard, or viewport path is not measurable
- **WHEN** NSH host behavior prevents reliable coordinate conversion or observation of wheel `deltaMode`, pinch centroid/distance, pointer release outside the viewport, resize recentering, readable-scale focus reveal, no-results recovery, mobile toolbar reachability, or card-local renderer failure
- **THEN** the exact path is listed individually as UNCOVERED with the host limitation and is not treated as a pass or silently removed from the matrix
- **AND** supported coordinate paths state screen/client/viewport/world conversions, CSS-pixel units, deltaMode normalization and actual observed release/cancel behavior

#### Scenario: Phase-one documentation is complete
- **WHEN** proposal, design, both capability specs, and tasks are synchronized as five documents and strict validation passes in both change repositories
- **THEN** work stops for independent document review before product implementation, build, browser or capture work
- **AND** all five authorized documents, including `specs/shell-multilayers-preview/spec.md`, are byte-identical between repositories; freeze/commit tasks remain pending explicit user authorization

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
- **THEN** the preview renders a visible explanation, does not render the component, and records the semantic marker assertion as UNCOVERED until the NSH class-transport dependency is available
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

Historical root evidence MUST remain immutable. New canvas runs write under `evidence/preview/canvas/<run-id>/`; an optional write-once `canvas-rollup.json` references runs by path and SHA-256. Reports carry build, route/mode, viewport/theme, entry counts, camera geometry, screenshots, semantic markers and layered uncovered results. See design for the full evidence contract.

#### Scenario: A preview evidence run completes
- **WHEN** the capture script renders the required ComponentsPreview scenarios
- **THEN** required files are present and the historical report remains unchanged
- **AND** failed measured assertions fail the affected capability gate; unmeasurable or blocked scenarios remain explicitly UNCOVERED
- **AND** route/state/camera behavior is never inferred from source code, and semantic-class transport remains a separate upstream-blocked gate
