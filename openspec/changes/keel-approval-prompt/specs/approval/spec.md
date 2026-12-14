# Approval decision interaction

## MODIFIED Requirements

### Requirement: Protocol-faithful decision cards
The conversation projection MUST preserve decision `kind`, `allowFreeText`, `options`, `deadline`, and answer text. A decision with `allowFreeText=true` MUST render an accessible free-text control; `allowFreeText=false` MUST NOT render one. Sensitive masking is deferred until the server decision contract provides an explicit sensitivity marker; the client MUST NOT infer sensitivity from `kind`.

#### Scenario: prompt answer
- **GIVEN** an open decision with `kind=prompt`, no options, and `allowFreeText=true`
- **WHEN** the user enters text and submits
- **THEN** the client sends `POST /v1/sessions/{session}/decisions/{id}/answer` with `{text}` and renders submitting, success, conflict, and timeout states.

#### Scenario: option answer remains compatible
- **GIVEN** an open confirm or choice decision with options
- **WHEN** the user selects an option
- **THEN** the client sends `{optionId}` exactly as before and preserves keyboard accessibility.

### Requirement: Server-authoritative deadline controls
The countdown MUST use the server deadline. Pausing or stopping the countdown MUST invoke an idempotent server operation that changes the durable deadline/lease state; a client-only frozen clock is not acceptable. Expired, answered, cancelled, and stopped decisions MUST disable input and report their terminal state.

#### Scenario: focus pauses deadline
- **GIVEN** an open decision with a server deadline
- **WHEN** the user focuses or edits the answer
- **THEN** the server lease is paused or renewed through an idempotent request and the displayed remaining time reflects the server response.

#### Scenario: stop countdown
- **GIVEN** an open decision
- **WHEN** the user activates Stop countdown
- **THEN** a durable stop/cancel result is returned, the decision cannot be answered, and the card communicates the result.
