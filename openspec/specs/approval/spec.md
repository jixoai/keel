# approval Specification

## Purpose
Approval decision interaction: protocol-faithful cards (kind, options, free text, deadline, answer text) and a countdown driven by the durable server deadline.

## Requirements

### Requirement: Protocol-faithful decision cards
The conversation projection MUST preserve decision `kind`, `allowFreeText`, `options`, `deadline`, and answer text. A decision with `allowFreeText=true` MUST render an accessible free-text control; `allowFreeText=false` MUST NOT render one. Sensitive masking is deferred until the server decision contract provides an explicit sensitivity marker; the client MUST NOT infer sensitivity from `kind`.

#### Scenario: prompt answer
- **GIVEN** an open decision with `kind=prompt`, no options, and `allowFreeText=true`
- **WHEN** the user enters text and submits
- **THEN** the client sends `POST /v1/sessions/{session}/decisions/{id}` with `{text}` and renders submitting, success, conflict, and timeout states.

#### Scenario: option answer remains compatible
- **GIVEN** an open confirm or choice decision with options
- **WHEN** the user selects an option
- **THEN** the client sends `{optionId}` exactly as before and preserves keyboard accessibility.

### Requirement: Server-authoritative deadline display
The countdown MUST use the durable server deadline and MUST NOT pretend to pause locally. Server-backed pause / resume / stop controls are outside this change.

#### Scenario: deadline display
- **GIVEN** an open decision with a server deadline
- **WHEN** its card is visible
- **THEN** the displayed remaining time is derived from that deadline.

#### Scenario: no fake pause control
- **GIVEN** this change's UI
- **THEN** it MUST NOT show a pause or stop control that only freezes the display without the server recording the pause.
