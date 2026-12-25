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

### Requirement: Decision skip is a recorded answer

A decision answer MUST accept `skip: true` and record it as
`DecisionAnswer.skipped=true` with an empty `optionId`/`text`. `skip` MUST NOT
be combined with `optionId` or `text`. Replaying the same skip MUST be an
idempotent no-op with no new journal entry, hook or stream frame.

#### Scenario: skip a clarifying question

- **WHEN** a client answers an open non-approval decision with
  `{"questionId":"q1","skip":true}`
- **THEN** the answer is recorded as skipped
- **AND** the decision settles only under the batch settlement rule

#### Scenario: skip conflicts with an explicit answer

- **WHEN** a request sets both `skip=true` and a non-empty `optionId` or `text`
- **THEN** the server returns 400 and records nothing

#### Scenario: duplicate skip is a no-op

- **WHEN** the same skipped answer is replayed
- **THEN** the response reports `duplicate: true` and no event count grows

#### Scenario: a skipped MCP elicitation is a cancel

- **GIVEN** an open `mcp.elicitation` decision
- **WHEN** the human answers it with `skip: true`
- **THEN** the answer is recorded as skipped
- **AND** the elicitation round returns `{"action":"cancel"}`, never an implicit
  accept

### Requirement: Approval-class decisions refuse skip

Approval-class decisions (kind `approval`, `approval.*`, `sandbox.guardian`) and
server-owned action gates (`plugin.*`, `command.*`, `mcp-app.*`) MUST
refuse skip with a 4xx client error (`ErrDecisionSkipNotAllowed`) and tell the
caller to use the deny option. A question with `skipAllowed=false` MUST refuse
skip the same way.

#### Scenario: approval cannot be skipped

- **WHEN** a client sends `{"skip":true}` to a decision whose kind is `approval`,
  `approval.confirm` or `sandbox.guardian`
- **THEN** the server returns 400
- **AND** the decision remains open with no journal entry

#### Scenario: a closed question refuses skip

- **WHEN** a multi-question decision has a question with `skipAllowed=false`
- **THEN** `{"questionId":"q","skip":true}` returns 400
- **AND** the question remains open for an option or free-text answer

### Requirement: Multi-question decisions settle only when every question answers

A decision opener MUST accept an optional `questions[]` list whose entries carry
`questionId`, `prompt`, `options`, `allowFreeText` and `skipAllowed`. A decision
MUST expose `questions`, per-question `answers` keyed by `questionId`, a
`remaining` count and a derived `skipAllowed` fact.

#### Scenario: question validation

- **WHEN** `questions[]` has an empty or duplicate `questionId`, or an option id
  repeats within a question
- **THEN** opening the decision returns 400 and creates no row

#### Scenario: partial progress does not unblock the agent

- **WHEN** a 3-question decision has one question answered
- **THEN** its status is still `open` and `remaining` is 2
- **AND** a `Wait` on the decision is still blocked
- **AND** no terminal `decision.answered` hook/frame is emitted

#### Scenario: last answer settles the full set

- **WHEN** the final unanswered question is answered (including skip)
- **THEN** the decision becomes `answered`, `remaining` is 0
- **AND** `answers` holds every question's answer
- **AND** the waiter resumes with the complete decision

#### Scenario: all questions skipped

- **WHEN** every question of a multi-question decision is skipped
- **THEN** the decision becomes `answered` with each answer `skipped: true`
- **AND** the waiter resumes

### Requirement: Single-question decisions keep the existing wire protocol

A single-question decision (no `questions[]`, or a single-element `questions[]`)
MUST keep top-level `prompt`/`options`/`allowFreeText`, accept an answer without
`questionId`, and settle immediately to `answered` with `answer`.

#### Scenario: single question stays backward compatible

- **WHEN** a decision is opened without `questions[]`
- **THEN** answering with only `optionId` or `text` behaves exactly as before

#### Scenario: one-element questions normalizes to single

- **WHEN** a decision is opened with one entry in `questions[]`
- **THEN** top-level prompt/options/allowFreeText are derived from it
- **AND** `remaining` is 1 while open and 0 once answered

### Requirement: Per-question answers are locked and idempotent

Once a question of a multi-question decision is answered it MUST be locked:
replaying the same answer MUST return `duplicate: true` without appending a
journal entry or emitting a hook/stream frame; a different answer MUST return a
409 conflict. Other unanswered questions MUST remain answerable. The intermediate
lock MUST be visible as a `question_answered` journal entry and a
`decision.question_answered` stream frame.

#### Scenario: locked question cannot be changed

- **WHEN** question `q1` was answered `yes` and a client sends `no` for `q1`
- **THEN** the server returns 409
- **AND** `q2` can still be answered

#### Scenario: duplicate per-question answer is a no-op

- **WHEN** the same `(questionId, answer)` is replayed
- **THEN** the response reports `duplicate: true`
- **AND** the journal, stream and hook counts do not grow

#### Scenario: unknown or missing question id

- **WHEN** a multi-question answer omits `questionId` or names an unknown one
- **THEN** the server returns 400 and the decision is unchanged

### Requirement: Answers are single-writer per session

The decision primitive MUST be served by exactly one process per session at a
time. Its waiters, timeout timers and per-question locks are in-process state;
the durable row exists for crash-restart recovery of the same process, not for
concurrent answering across replicas. A multi-replica deployment MUST route a
session to one replica (the PostgreSQL single-primary + lease model), and
concurrent answers to one decision from two replicas are out of scope.

#### Scenario: one replica per session

- **GIVEN** a multi-replica deployment
- **WHEN** a session is served
- **THEN** exactly one replica serves its decisions at a time
- **AND** a restart of that replica can continue a partially-answered decision
  from the durable row
- **AND** concurrent answering of one decision from two replicas is not a
  supported mode

### Requirement: Partial answers are durable and session-scoped

A partially-answered decision MUST be persisted so `kill -9` or a restart finds
the same locked answers and can continue answering the remaining questions;
SQLite and PostgreSQL MUST have identical semantics. Decision state MUST stay
scoped to its tenant, session and decision id so another session or tenant
cannot answer a question.

#### Scenario: process kill and restart can continue

- **GIVEN** a multi-question decision with one question locked in durable storage
- **WHEN** the process is killed with `kill -9` and restarted
- **THEN** the unanswered decision and its locked answer are still present
- **AND** answering the remaining question settles the decision

#### Scenario: another session or tenant cannot answer

- **WHEN** a client addresses the decision id from another session or tenant
- **THEN** the server answers 404 and the original decision is unchanged

### Requirement: Decision batch and skip capabilities are advertised fail-closed

`GET /v1/capabilities` MUST expose `decision.batchClarify` and `decision.skip`
derived from the same wiring as the handlers. The server MUST fail closed when a
feature is not declared: a `questions[]` open MUST be refused while
`decision.batchClarify` is absent and a `skip` answer while `decision.skip` is
absent.

#### Scenario: wired deployment advertises both features

- **WHEN** the decision broker is wired and a client reads `/v1/capabilities`
- **THEN** `decision.batchClarify` and `decision.skip` are both true

#### Scenario: unwired deployment refuses batch and skip

- **WHEN** a deployment does not declare the decision batch/skip features
- **THEN** opening `questions[]` or sending `skip: true` is refused
- **AND** the client hides the batch/skip affordances rather than guessing

### Requirement: Clients render multi-question decisions and skipped answers

The chat projection and Web/TUI card MUST preserve `questions`, `answers`,
`remaining`, `skipAllowed` and `answer.skipped` from the decision wire. A
single-question card MUST keep its existing rendering. A multi-question card
MUST render each question independently, show locked questions, answer or skip
an unlocked question by `questionId`, and show the remaining count. Batch and
skip controls MUST be capability-gated.

#### Scenario: batch card shows locked questions

- **WHEN** a three-question decision arrives with one answer already locked
- **THEN** the locked question shows its answer and is not editable
- **AND** the other two questions remain answerable

#### Scenario: skip renders honestly

- **WHEN** a question is answered with `skipped: true`
- **THEN** the card shows a skipped state, not an empty option
