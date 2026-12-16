# Shell MultiLayers Preview

## Purpose

Define the preview-only Shell/MultiLayers composition reviewed inside ComponentsPreview. It does not replace production Shells; production shell behavior remains governed by existing `app-shell` and `ui-kit` specifications.

## ADDED Requirements

### Requirement: The Shell preview MUST expose the fixed semantic layer contract

The preview MUST model fixed layer kinds `system`, `primary`, `context`, `action`, and `overlay`. Shell behavior implementation and non-marker evidence are permitted. Only semantic DOM marker transport/collector acceptance is BLOCKED because installed NSH types `class`/`classList` but does not serialize semantic classes; marker coverage is UNCOVERED until independently packaged upstream proof. No Keel-side substitute is permitted.

#### Scenario: A reviewer inspects the Shell structure
- **WHEN** the Shell preview is rendered
- **THEN** the preview model declares one intended `ui-contract-layer-*` kind and `ui-contract-layer-state-*` value per visible layer
- **AND** intended marker values derive from shared TypeScript constants; actual packaged-DOM marker assertion is a separate BLOCKED/UNCOVERED gate until upstream transport proof
- **AND** layer ordering does not depend on a raw numeric z-index in preview code

### Requirement: The Shell preview MUST transform between desktop and mobile compositions

The preview MUST provide desktop parallel surfaces and a mobile focused-layer composition that preserves access to the primary subject and primary action.

#### Scenario: The viewport changes to a supported mobile width
- **WHEN** a reviewer changes the preview to a supported mobile viewport
- **THEN** the declared layers become visible, hidden, collapsed, or transformed according to the preview contract
- **AND** the primary subject and primary action remain reachable without horizontal overflow
- **AND** safe-area padding is represented by a token; marker collection, if used, remains BLOCKED/UNCOVERED

### Requirement: Context transitions MUST preserve context and return focus

The preview MUST use in-app `open-context`, `back`, and `close` actions. Opening a context layer MUST focus an element inside it; closing or going back MUST restore focus to the exact invoking action and preserve the mounted primary context.

#### Scenario: A reviewer opens and closes a context layer
- **WHEN** the reviewer activates the open-context control and then the in-app back or close control
- **THEN** the context layer is the focused layer while open
- **AND** the primary layer remains mounted with its relevant scroll position preserved within 1px
- **AND** focus returns to the exact invoking action after the transition

### Requirement: Each active scrollable layer MUST declare scroll ownership

The preview MUST declare/model exactly one active scroll owner for the active scrollable layer and prevent the outer document from silently owning the primary scroll. Applying DOM semantic classes, transport and collector acceptance remain BLOCKED/UNCOVERED until packaged NSH transport proof.

#### Scenario: A reviewer scrolls long primary content
- **WHEN** the primary scenario exceeds its available region
- **THEN** the primary scroll region changes `scrollTop`; semantic scroll-owner marker collection remains separately BLOCKED/UNCOVERED
- **AND** `document.scrollingElement.scrollTop` remains zero and the document has no vertical overflow
- **AND** fixed or sticky system/action chrome remains in its declared region

### Requirement: Blocking overlays MUST enforce explicit interaction boundaries

An active blocking overlay MUST capture intended keyboard/pointer interaction, expose an accessible `close` or completion action, and leave the underlying context intact. Semantic overlay-marker collection remains BLOCKED/UNCOVERED.

#### Scenario: A reviewer opens a blocking overlay
- **WHEN** the blocking overlay is active
- **THEN** background actions cannot be activated through the overlay and keyboard focus remains within the overlay until it closes
- **AND** the overlay exposes a keyboard-accessible close or completion action
- **AND** closing it restores the previous focused layer and context

### Requirement: Primary work MUST retain identity across required states

The primary work surface MUST remain identifiable across loading, empty, error, permission-denied, and success scenarios. Each state MUST provide an appropriate explanation or recovery action where applicable; semantic primary/state marker collection remains BLOCKED/UNCOVERED.

#### Scenario: A reviewer switches primary-work state
- **WHEN** the reviewer selects loading, empty, error, permission-denied, or success
- **THEN** the selected state is visible in the preview and supplies an appropriate next action or explanation
- **AND** its intended semantic marker is recorded in model evidence; DOM collection remains BLOCKED/UNCOVERED until upstream transport proof
- **AND** this marker gate does not block behavior implementation or non-marker behavior review
