# board-layout Specification

## Purpose
TBD - created by archiving change keel-board-layout. Update Purpose after archive.

## Requirements

### Requirement: Board work area is the primary surface

The `/board` page MUST give the task queue or open task the primary visual and spatial role at 1280×900 and 390×844 in both dark and light themes. Fixed page chrome MUST consume no more than approximately one third of either viewport, and secondary surfaces MUST NOT compress the work area into a small nested scroll region.

#### Scenario: Queue is primary at desktop and mobile sizes

- **WHEN** a user opens `/board` at 1280×900 or 390×844
- **THEN** the queue or task content occupies the remaining main surface, remains readable, and does not overlap fixed page chrome

### Requirement: Secondary panels are keyboard-accessible and locally remembered

Each secondary panel MUST have a clearly named, keyboard-reachable collapse/expand control. Panels MUST start collapsed or be presented in a non-blocking tray, and the user's disclosure preference MUST be persisted locally across reloads without changing server data or permissions.

#### Scenario: User collapses and reopens a secondary panel

- **WHEN** a user activates a panel's disclosure control by pointer or keyboard
- **THEN** the panel content is stowed or restored, the control exposes its expanded state, and the preference is remembered locally

### Requirement: Board content has a three-level typographic hierarchy

Board pages MUST distinguish title, primary body, and metadata using the existing design-language and kit typography tokens. Chinese body text MUST remain at least 15px, metadata MUST be visually secondary, and content MUST not be squeezed into unreadable wrapping.

#### Scenario: Queue typography remains legible

- **WHEN** the queue is rendered at either accepted viewport size and theme
- **THEN** title, body, and metadata have distinct hierarchy and the primary task content remains readable
