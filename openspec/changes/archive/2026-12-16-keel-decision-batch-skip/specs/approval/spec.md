# approval delta (keel-decision-batch-skip)

## ADDED Requirements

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
