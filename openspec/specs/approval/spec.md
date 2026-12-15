# approval Specification

## Purpose
Approval decision interaction: protocol-faithful cards (kind, options, free text, deadline, answer text) and a countdown driven by the durable server deadline.

## Requirements

### Requirement: Protocol-faithful decision cards

The conversation projection MUST preserve decision `kind`, `allowFreeText`,
`sensitive`, `options`, `deadline`, and answer text. A decision with
`allowFreeText=true` MUST render an accessible free-text control;
`allowFreeText=false` MUST NOT render one. Masking MUST be driven only by the
server's explicit `sensitive` marker; the client MUST NOT infer sensitivity
from `kind`, option ids, field names, or prompt text.

#### Scenario: prompt answer

- **GIVEN** an open decision with `kind=prompt`, no options, and `allowFreeText=true`
- **WHEN** the user enters text and submits
- **THEN** the client sends `POST /v1/sessions/{session}/decisions/{id}` with `{text}` and renders submitting, success, conflict, and timeout states.

#### Scenario: option answer remains compatible

- **GIVEN** an open confirm or choice decision with options
- **WHEN** the user selects an option
- **THEN** the client sends `{optionId}` exactly as before and preserves keyboard accessibility.

#### Scenario: no kind-based masking

- **GIVEN** an open decision whose `kind` or prompt mentions "password" or
  "secret" but whose `sensitive` is absent or false
- **WHEN** the card renders
- **THEN** the free-text control is plain, and no mask or reveal control appears

### Requirement: Server-authoritative deadline display
The countdown MUST use the durable server deadline and MUST NOT pretend to pause locally. Server-backed pause / resume / stop controls are outside this change.

#### Scenario: deadline display
- **GIVEN** an open decision with a server deadline
- **WHEN** its card is visible
- **THEN** the displayed remaining time is derived from that deadline.

#### Scenario: no fake pause control
- **GIVEN** this change's UI
- **THEN** it MUST NOT show a pause or stop control that only freezes the display without the server recording the pause.

### Requirement: A server-provided sensitivity marker

`harnessext.OpenDecisionRequest`, `Decision`, and `DecisionRow` MUST carry a
boolean `sensitive` (wire field `sensitive`) whose default is false. The
durable task document MUST persist it so a restart, list, get and every stream
frame report the same marker. The HTTP opener MUST accept `sensitive`; the
generic decision JSON and the decision SSE frames (top-level and embedded
decision) MUST carry it. Re-opening the same `requestId` with a different
`sensitive` value MUST be refused as a conflict, like a changed kind or prompt.

#### Scenario: default false

- **WHEN** a decision is opened without `sensitive`
- **THEN** every read and stream carries `sensitive: false` (or omits it, which
  clients MUST treat as false) and the card renders a plain input

#### Scenario: durable round-trip

- **GIVEN** a decision opened with `sensitive: true`
- **WHEN** the process restarts and the row is read again
- **THEN** the row still reports `sensitive: true`

#### Scenario: HTTP and SSE projection

- **GIVEN** a sensitive decision
- **WHEN** it is read through the HTTP list/get/open routes or observed on
  `GET /v1/sessions/{id}/decisions/stream`
- **THEN** the marker is present in the decision document, the stream
  snapshot, and every `decision.*` frame

### Requirement: Declared sources of sensitivity

`approve` MUST accept an optional `sensitive: true` and write it onto the
decision it opens, without changing the mode's `allowFreeText` semantics. MCP
elicitation MUST derive the marker only from the free-text property's schema:
`format: "password"` or `writeOnly: true`. It MUST NOT derive it from the
decision kind, the server's message, a property name, or any other heuristic.
Schema forms that do not declare one of those keywords MUST stay plain.

#### Scenario: approve declares sensitivity

- **WHEN** a model calls `approve` with `{"action":"prompt","prompt":"API key?","sensitive":true}`
- **THEN** the opened decision reports `sensitive: true` and `allowFreeText: true`

#### Scenario: elicitation password field

- **GIVEN** an elicitation schema whose projected free-text property declares
  `format: "password"` or `writeOnly: true`
- **WHEN** the host opens the elicitation decision
- **THEN** the decision reports `sensitive: true`

#### Scenario: elicitation does not guess

- **GIVEN** an elicitation schema with a plain string property named
  `password`, or an enum-only schema
- **WHEN** the host opens the decision
- **THEN** it reports `sensitive: false`

### Requirement: Masked input with an accessible reveal

When `sensitive === true`, the client MUST render the free-text answer field as
a masked input and MUST provide an accessible show/hide toggle with a stable
test id and explicit labels. When `sensitive` is absent or false, or the field
is not declared, the client MUST render the existing plain input and MUST NOT
pretend the value is masked.

#### Scenario: sensitive card (TUI evidence)

- **GIVEN** an open sensitive decision with `allowFreeText=true`
- **WHEN** the card renders in the TUI client
- **THEN** the input starts masked (the drawn cells show bullets, not the
  value), the toggle is reachable and labelled "显示输入", and pressing it
  reveals the value ("隐藏输入" to mask it again)

**Coverage status (issue #307).** TUI screenshot evidence: PASS — the cell-dump
screenshots assert bullets and no value while masked, the value while revealed,
and no value in the answered state. The browser password field is **UNCOVERED**:
`nsh test --target web` is blocked by the nsh-testing 0.9.0 defect documented in
`web/README.md` ("web target 测试被上游 0.9.0 缺陷阻塞"). The shared
`ApprovalCard`/kit `Input` path is the same, but the browser field's masking is
unverified until that upstream defect is fixed. This is an explicit gap, not a
pass.

#### Scenario: missing marker

- **GIVEN** a decision row from a server that omits `sensitive`
- **WHEN** the card renders
- **THEN** the input is plain and no reveal control appears

### Requirement: Sensitive values stay out of rendered text

A sensitive answer value MUST NOT be rendered as text anywhere: not in the
card, the answered chip, a notice, a log, or localStorage/sessionStorage. The
input's own native value MAY hold it only while the masked field is mounted; the
answered state MUST omit the answer body.

#### Scenario: answered sensitive card

- **GIVEN** a sensitive decision answered with a value
- **WHEN** the answered card and every later read render
- **THEN** the value is absent from the rendered texts and from any notice,
  log line, or persisted client storage
