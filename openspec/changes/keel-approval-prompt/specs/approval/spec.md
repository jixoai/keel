# Approval decision interaction

## MODIFIED Requirements

### Requirement: Protocol-faithful decision cards
The conversation projection MUST preserve decision `kind`, `allowFreeText`, `options`, `deadline`, and answer text. A decision with `allowFreeText=true` MUST render an accessible free-text control; `allowFreeText=false` MUST NOT render one. Sensitive masking is deferred until the server decision contract provides an explicit sensitivity marker; the client MUST NOT infer sensitivity from `kind`.

#### Scenario: prompt answer
- **GIVEN** an open decision with `kind=prompt`, no options, and `allowFreeText=true`
- **WHEN** the user enters text and submits
- **THEN** the client sends `POST /v1/sessions/{session}/decisions/{id}/answer` at `POST /v1/sessions/{session}/decisions/{id}` with `{text}` and renders submitting, success, conflict, and timeout states.

#### Scenario: option answer remains compatible
- **GIVEN** an open confirm or choice decision with options
- **WHEN** the user selects an option
- **THEN** the client sends `{optionId}` exactly as before and preserves keyboard accessibility.

### Requirement: Server-authoritative deadline display
The countdown MUST use the durable server deadline and MUST NOT pretend to pause locally. Deadline pause/resume/stop controls are deferred to server API change #300.

#### Scenario: deadline display
- **GIVEN** an open decision with a server deadline
- **WHEN** its card is visible
- **THEN** the displayed remaining time is derived from that deadline.

#### Scenario: pause and stop are deferred
- **GIVEN** this change's UI
- **THEN** it MUST NOT show non-functional pause or stop controls before the server API is available.
