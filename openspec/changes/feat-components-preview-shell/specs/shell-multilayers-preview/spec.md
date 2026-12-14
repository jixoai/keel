# Shell MultiLayers Preview

## Purpose

Define the preview-only Shell/MultiLayers composition reviewed inside ComponentsPreview. It does not replace production Shells; production shell behavior remains governed by existing `app-shell` and `ui-kit` specifications.

## ADDED Requirements

### Requirement: The Shell preview MUST expose the fixed semantic layer contract

The preview MUST compose reusable Keel primitives into the fixed layer kinds `system`, `primary`, `context`, `action`, and `overlay`. Each relevant element MUST expose typed semantic class markers, separate from test selectors and z-index values.

#### Scenario: A reviewer inspects the Shell structure
- **WHEN** the Shell preview is rendered
- **THEN** each visible layer exposes exactly one `ui-contract-layer-*` kind and one `ui-contract-layer-state-*` class
- **AND** the preview exposes `ui-contract-shell`, `ui-contract-state-*`, `ui-contract-subject`, `ui-contract-focus`, `ui-contract-scroll-owner-*`, `ui-contract-action-*`, and `ui-contract-blocking-*` classes from shared TypeScript constants
- **AND** the layer ordering does not depend on a raw numeric z-index in preview code

### Requirement: The Shell preview MUST transform between desktop and mobile compositions

The preview MUST provide desktop parallel surfaces and a mobile focused-layer composition that preserves access to the primary subject and primary action.

#### Scenario: The viewport changes to a supported mobile width
- **WHEN** a reviewer changes the preview to a supported mobile viewport
- **THEN** the declared layers become visible, hidden, collapsed, or transformed according to the preview contract
- **AND** the primary subject and primary action remain reachable without horizontal overflow
- **AND** safe-area padding is represented by a token or semantic marker

### Requirement: Context transitions MUST preserve context and return focus

The preview MUST use in-app `open-context`, `back`, and `close` actions. Opening a context layer MUST focus an element inside it; closing or going back MUST restore focus to the exact invoking action and preserve the mounted primary context.

#### Scenario: A reviewer opens and closes a context layer
- **WHEN** the reviewer activates an element with class `ui-contract-action-open-context` and then an in-app `ui-contract-action-back` or `ui-contract-action-close`
- **THEN** the context layer is the focused layer while open
- **AND** the primary layer remains mounted with its relevant scroll position preserved within 1px
- **AND** focus returns to the exact invoking action after the transition

### Requirement: Each active scrollable layer MUST declare scroll ownership

The preview MUST mark exactly one active scroll owner for the active scrollable layer and MUST prevent the outer document from silently owning the primary scroll.

#### Scenario: A reviewer scrolls long primary content
- **WHEN** the primary scenario exceeds its available region
- **THEN** the primary layer marked with `ui-contract-scroll-owner-self` changes `scrollTop`
- **AND** `document.scrollingElement.scrollTop` remains zero and the document has no vertical overflow
- **AND** fixed or sticky system/action chrome remains in its declared region

### Requirement: Blocking overlays MUST enforce explicit interaction boundaries

An active overlay marked with classes `ui-contract-layer-overlay` and `ui-contract-blocking-true` MUST capture intended keyboard/pointer interaction, expose an accessible `close` or completion action, and leave the underlying context intact.

#### Scenario: A reviewer opens a blocking overlay
- **WHEN** the blocking overlay is active
- **THEN** background actions cannot be activated through the overlay and keyboard focus remains within the overlay until it closes
- **AND** the overlay exposes a keyboard-accessible close or completion action
- **AND** closing it restores the previous focused layer and context

### Requirement: Primary work MUST retain identity across required states

The primary layer MUST retain classes `ui-contract-layer-primary` and `ui-contract-subject` across loading, empty, error, permission-denied, and success scenarios. Each scenario MUST provide an appropriate explanation or recovery action where applicable and MUST NOT represent a missing capability as an unexplained empty gap.

#### Scenario: A reviewer switches primary-work state
- **WHEN** the reviewer selects loading, empty, error, permission-denied, or success
- **THEN** the primary marker remains present and `ui-contract-state-<state>` reports the selected state
- **AND** the state provides a visible next action or explanation where recovery is possible
