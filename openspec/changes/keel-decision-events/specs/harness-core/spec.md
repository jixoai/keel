# harness-core delta (keel-decision-events)

## ADDED Requirements

### Requirement: Decision lifecycle is a server-pushed stream

The product API MUST expose `GET /v1/sessions/{id}/decisions/stream` as an SSE
stream. A fresh connection MUST first receive one `decisions.snapshot` frame
with the same rows as `GET /v1/sessions/{id}/decisions`; the snapshot MUST NOT
carry an `id:` line. A missed frame MUST be recoverable from a snapshot or
replay, never from a client poll alone.

#### Scenario: approval opened while a run is parked

- **WHEN** a tool opens a decision while a client is connected to the session's
  decision stream
- **THEN** the client receives `decision.opened` with the decision id, status,
  prompt, options and deadline without reading the journal
- **AND** answering it delivers `decision.answered` with the answer

#### Scenario: timeout and cancel are server-emitted

- **WHEN** an open decision reaches its deadline, or the session is cancelled
- **THEN** the server emits `decision.timed_out` or `decision.cancelled` from
  the path that persisted the transition
- **AND** a second client that never reads the journal observes the terminal
  state

### Requirement: Every decision transition is a named frame

Live transitions MUST be pushed as `decision.opened`, `decision.answered`,
`decision.timed_out`, `decision.cancelled`, `decision.paused`,
`decision.resumed` or `decision.extended`.

#### Scenario: countdown change is visible

- **WHEN** a reader pauses, resumes or extends a decision's countdown
- **THEN** the connected clients receive the matching `decision.*` frame
- **AND** the frame's decision carries the new deadline and paused state

### Requirement: Decision frames keep the kernel SSE format

Decision frames MUST use the kernel SSE frame format (`id:`, `event:`,
`data:`). The decision stream MUST NOT add kernel event kinds or change the
kernel stream's cursor semantics.

#### Scenario: kernel stream is unaffected

- **WHEN** a client subscribes to both the kernel and decision streams
- **THEN** each stream keeps its own event names and `Last-Event-ID` cursor
- **AND** no decision transition appears as a kernel event

### Requirement: Decision stream reconnects by cursor

A client MUST be able to reconnect with `Last-Event-ID: <epoch>:<seq>`. For the
same process epoch the server MUST replay transitions after the cursor and then
continue live, without re-sending a transition at or before the cursor. An
unknown epoch or an evicted cursor MUST receive a fresh snapshot, which is
replacement state rather than a duplicate event. A subscriber whose buffer
overflows MUST be resumed with a fresh snapshot.

#### Scenario: reconnect resumes without loss or duplicate

- **WHEN** a client reconnects with a cursor from the current epoch
- **THEN** it receives exactly the transitions after that cursor
- **AND** no transition already delivered is sent again

#### Scenario: process restart falls back to a snapshot

- **WHEN** a client reconnects with a cursor from a previous process epoch
- **THEN** the server sends a fresh snapshot reflecting the current durable
  state

#### Scenario: slow subscriber

- **WHEN** a subscriber cannot keep up and its buffer overflows
- **THEN** the connection is resumed with a fresh snapshot
- **AND** the snapshot reflects the current durable state

### Requirement: The decision countdown is server-authoritative

An open decision's countdown MUST be pausable, resumable and extendable through
`POST /v1/sessions/{id}/decisions/{decisionId}/deadline`. The state MUST be
persisted in the decision row and its journal, MUST survive a process restart,
and a paused decision MUST NOT time out. Terminal decisions MUST refuse the
change. Pause and resume MUST be idempotent; extend MUST honor an optional
`requestId` idempotency key. The stream MUST emit `decision.paused`,
`decision.resumed` or `decision.extended`.

#### Scenario: pause holds an expired countdown

- **GIVEN** an open decision whose deadline is about to pass
- **WHEN** a reader pauses it, then the original deadline passes
- **THEN** the decision stays `open` and `paused`, no `decision.timed_out` is
  emitted, and re-reading it (including after a broker restart) still reports
  the frozen remaining time

#### Scenario: resume re-arms

- **WHEN** a paused decision is resumed
- **THEN** its deadline is moved to now plus the frozen remaining time
- **AND** the timeout fires normally from the new deadline

#### Scenario: extend is idempotent and bounded

- **WHEN** the same extend request with the same `requestId` is retried
- **THEN** the deadline moves once and the retry reports a duplicate
- **AND** an extend that would exceed 24 hours is capped or refused, never
  silently unbounded

#### Scenario: terminal decisions refuse control

- **WHEN** pause, resume or extend is called on an answered, timed-out or
  cancelled decision
- **THEN** the request is refused and the terminal state is unchanged

### Requirement: Countdown control is permission-gated

The decision stream MUST require session read permission. The deadline change
MUST require session write permission and the same freeze/archive write guard
as answering.

#### Scenario: read-only clients can watch but not control

- **WHEN** a caller holds only session read permission
- **THEN** it can subscribe to the stream
- **AND** its pause/resume/extend request is denied
