## ADDED Requirements

### Requirement: Quiet Workshop visual system
The Keel client SHALL use a single semantic theme and the existing officially sourced shadcn NSH kit for the redesigned workspace and shared chrome. The visual system MUST provide readable light and dark palettes, consistent type/spacing/radius scales, lucide monochrome icons, and reduced-motion behavior. It MUST NOT add a parallel component library or OpenDesign assets.

#### Scenario: One palette across the application
- **WHEN** a reader opens board, settings, plugins, auth or the TUI host
- **THEN** the same Quiet Workshop semantic tokens apply to its surfaces and five states
- **AND** Phase 1 does not claim that later slices' layouts have already been redesigned.

### Requirement: Product-semantic Keel brand
The client SHALL use a geometric mark that expresses Keel's load-bearing and composable-runtime semantics, not an ornamental letter K. The change MUST document three concepts and one selected source, and derive web header, favicon, app and tray assets from that source. Small marks MUST stay clear at 16/24/32px; app masters MUST support 512px and above. Native template tray marks MUST be monochrome alpha, and interface icons MUST remain lucide.

#### Scenario: Brand is consistent across hosts
- **WHEN** a reader sees the web header, favicon or packaged native app/tray
- **THEN** each uses the same selected Keel silhouette at the appropriate scale
- **AND** dark/light header variants and monochrome tray assets remain legible.

#### Scenario: Appearance changes without losing work
- **WHEN** a reader switches between dark and light appearance
- **THEN** the workspace, navigation, input and overlays use the corresponding semantic palette
- **AND** the current conversation and draft remain intact.

### Requirement: Responsive and discoverable navigation
The shell SHALL prioritize the conversation's reading space. Desktop navigation MUST retain clear text labels in a compact rail, and mobile navigation MUST provide labelled daily destinations and a route back from a conversation to its session list. Available destinations MUST follow the existing capability/permission gates, not account-type branches. At 1280×900 and 390×844, the workspace MUST have no horizontal overflow and touch targets MUST be at least 44px on touch layouts.

#### Scenario: Desktop reader opens and returns from a chapter
- **WHEN** a reader opens an available chapter or settings and returns to the workspace
- **THEN** the shell shows the correct active destination
- **AND** the previously opened conversation remains available.

#### Scenario: Mobile reader opens a conversation
- **WHEN** a reader at 390px selects a session
- **THEN** the conversation occupies the single main column
- **AND** a visible back control returns to the session list without deleting the conversation or draft.

### Requirement: Workspace five-state guidance
The session list and conversation SHALL communicate loading, empty, error, permission/read-only and successful-content states with a clear title, honest explanation and appropriate next action. Welcome suggestions MUST fill the composer and MUST NOT submit a message. The normal list MUST NOT require or foreground manual refresh to receive changes.

#### Scenario: Empty workspace offers a safe first action
- **WHEN** there is no conversation content
- **THEN** a welcoming, bounded reading column explains the next step
- **AND** choosing a suggestion prefills the input without sending.

#### Scenario: Loading or failure does not masquerade as success
- **WHEN** the list or conversation has not loaded, is unavailable or rejects a read
- **THEN** the corresponding loading/error/permission state is shown
- **AND** recoverable failures offer retry while preserving user input.

### Requirement: Preserve live conversation semantics
The first slice MUST retain SSE-driven conversation updates, delivery/guide queue behavior, approval actions, stop barriers, per-session scroll intent and the embeddable chat contract. It MUST NOT replace these with local visual-only state, polling or refresh buttons.

#### Scenario: Stream updates while the reader is working
- **WHEN** a message, tool result or decision arrives through the existing event source
- **THEN** the conversation updates without page reload
- **AND** a detached reader is not pulled back to the bottom.

### Requirement: Reproducible Phase 1 evidence
The change SHALL include actual before/after screenshots, 1280/390 responsive evidence, dark/light and five-state coverage, gate output, and a script-generated HTML report mapping every modified production UI file to its evidence. Missing real-service, native-device or deployment evidence MUST be explicit in NEEDS.md, never represented as tested.

#### Scenario: Maintainer reviews the first slice
- **WHEN** the maintainer runs the evidence report generator
- **THEN** it produces an HTML report with local screenshot references and changed-file coverage
- **AND** uncovered UI files fail the report gate.
