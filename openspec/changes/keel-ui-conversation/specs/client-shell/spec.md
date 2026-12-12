# Spec Delta

## ADDED Requirements

### Requirement: Editorial Workshop visual language
The graphical workspace MUST use a deliberate display/title/prose/body/meta hierarchy, unboxed assistant prose, right-aligned neutral-tinted user input, a vertical activity spine, full-width decision actions, a floating composer and borderless session navigation. Existing Phase 2 data, keyboard focus scopes, scroll ownership, decision writes, queue/guide/stop, SSE and embed contracts MUST remain unchanged. Tokens and the existing NSH kit are the sole visual foundation.

#### Scenario: Reader opens the redesigned workspace
- **WHEN** the workspace is rendered at 1280×900 or 390×844 in either appearance
- **THEN** assistant prose is 17px with 29px leading, body text is at least 15px, the welcome display is 40px, and the reading column is at most 720px
- **AND** user input, editorial answer, activity spine, 56px-minimum decision actions and floating composer have distinct shapes without nested bordered cards

#### Scenario: Reader navigates sessions or encounters a non-success state
- **WHEN** a session is selected, searched, loading, empty, unavailable or read-only
- **THEN** 56px index rows, a 3px jade selection bar and restrained tone separation remain coherent with the workspace, controls meet the 44px touch floor, and state wording offers only real available actions
- **AND** the 52px system bar preserves routes, native controls and plugin slots without a bottom border

### Requirement: Working conversation reading hierarchy
The workspace MUST distinguish user inputs, assistant answers, optional reasoning, tool activity, human decisions and settled run facts while preserving ledger order and the complete readable answer on every host. Folded activity MUST summarize its actual lifecycle; opening it MUST reveal the corresponding details without changing conversation data.

#### Scenario: A turn contains reasoning, tools and a final answer
- **WHEN** a reader opens a turn with reasoning, multiple tool calls and a final answer
- **THEN** the user input and answer are the primary reading surfaces, activity is grouped and summarized between them, and the expanded details remain selectable and readable
- **AND** the same turn order and content are available in the TUI transcript

#### Scenario: A turn has no optional activity
- **WHEN** a turn contains only a user input and assistant answer
- **THEN** no empty reasoning or tool placeholder is drawn and the answer remains the clear next reading surface

### Requirement: Tool and decision cards communicate truthful state and action
Tool and decision surfaces MUST use server-projected lifecycle facts, keep consequential details available, and present only actions the current state and host can perform. A pending human decision MUST be presented as the current activity rather than as ongoing model work.

#### Scenario: Tool call is running or has settled
- **WHEN** a tool call starts, completes or fails
- **THEN** its summary changes to the corresponding truthful state, and opening the card shows its arguments and result or failure without treating missing output as success

#### Scenario: Decision is open, answered, expired or read-only
- **WHEN** a decision is open, answered, expired, cancelled or shown in a read-only embed
- **THEN** the question and choices stay readable, only an open and answerable decision accepts input, and the displayed outcome follows the server projection
- **AND** keyboard and touch users can reach every available choice without relying on icon-only instructions

### Requirement: Model and status facts remain attributable
The model picker MUST identify the effective model for the next input, distinguish a session selection from the read-only tenant default, and MUST NOT alter the tenant default. The status pane MUST show only facts attributable to the active session and MUST NOT infer agent lifecycle or usage from presentation state.

#### Scenario: Reader changes the active session model
- **WHEN** a reader selects a compatible model or reasoning level
- **THEN** the session selection changes for subsequent inputs, the tenant default remains unchanged, and any cross-surface change requires a new session before application

#### Scenario: Session facts are missing or unavailable
- **WHEN** model, connection, usage, plugin or deliverable facts are loading, absent, denied or unavailable
- **THEN** the pane presents the appropriate honest state and recovery action, and does not render fabricated values or contradictory run status

### Requirement: Long-history and keyboard navigation preserve reader intent
The transcript MUST keep long-session content reachable, expose a keyboard-reachable return-to-latest action when detached, and preserve per-session reading intent during live updates and session changes. Keyboard navigation and text selection MUST NOT cause automatic following to override the reader.

#### Scenario: Detached reader receives live events
- **WHEN** a reader is scrolled away from the latest turn or has a text selection while SSE events arrive
- **THEN** the viewport remains under reader control, new content is indicated without stealing focus, and following resumes only after the reader explicitly returns to latest or scrolls back to the follow region

#### Scenario: Reader moves through a long transcript by keyboard
- **WHEN** a keyboard user navigates the transcript and reaches an available transcript action
- **THEN** focus is visible, the action has a readable label, and returning to the latest turn does not discard the saved position of another session

### Requirement: The TUI renders the same conversation semantics
The TUI MUST render the shared conversation content in a readable terminal hierarchy, with visible text for essential actions and state; it MUST NOT depend on color, hover, graphical-only controls or a parallel transcript implementation to explain or operate conversation work.

#### Scenario: Tool-heavy and approval turns render in TUI
- **WHEN** a terminal reader opens a turn containing tools, a pending decision and a final answer
- **THEN** tool state, question, choices, answer guidance and final text are readable in ledger order, and supported keyboard actions operate the same underlying events

#### Scenario: Terminal host lacks a graphical affordance
- **WHEN** an action or detail is unavailable on the terminal host
- **THEN** the TUI omits the dead control or states the limitation and retains the text fallback
