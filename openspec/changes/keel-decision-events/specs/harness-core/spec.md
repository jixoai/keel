# harness-core delta (keel-decision-events)

## ADDED Requirements

### Requirement: Decision lifecycle is a server-pushed stream

The product API MUST expose `GET /v1/sessions/{id}/decisions/stream` as an SSE
stream. A fresh connection MUST first receive one `decisions.snapshot` frame
with the same rows as `GET /v1/sessions/{id}/decisions`, without the journal.
The snapshot MUST NOT carry an `id:` line or a `seq` cursor. Stream frames MUST
carry render fields only, never the journal. A missed frame MUST be recoverable
from a snapshot or replay, never from a client poll alone.

#### Scenario: approval opened while a run is parked

- **WHEN** a tool opens a decision while a client is connected to the session's
  decision stream
- **THEN** the client receives `decision.opened` with the decision id, status,
  prompt, options and deadline without reading the journal
- **AND** answering it delivers `decision.answered` with the answer
- **AND** neither frame carries `events[]`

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

A client MUST reconnect with `Last-Event-ID: <epoch>:<seq>`. The epoch MUST be
bound to the session and the stream instance. For the same epoch the server
MUST replay transitions after the cursor and continue live, never re-sending one
at or before it. An unknown, foreign or evicted cursor MUST receive a fresh
snapshot instead.

#### Scenario: reconnect resumes without loss or duplicate

- **WHEN** a client reconnects with a cursor from the current session epoch
- **THEN** it receives exactly the transitions after that cursor
- **AND** no transition already delivered is sent again

#### Scenario: foreign session cursor

- **WHEN** a cursor issued for session A is sent to session B's stream
- **THEN** session B answers a fresh snapshot instead of replaying

#### Scenario: reclaimed stream instance

- **WHEN** the last subscriber leaves, the stream is reclaimed, and a later
  client presents a cursor from that old instance
- **THEN** the new instance has a different epoch and answers a fresh snapshot

#### Scenario: process restart falls back to a snapshot

- **WHEN** a client reconnects with a cursor from a previous process epoch
- **THEN** the server sends a fresh snapshot reflecting the current durable
  state

### Requirement: Decision stream resources are bounded

A session with no live reader MUST NOT retain a ring or stream, and one
session's subscriber count MUST be bounded. A subscriber whose buffer overflows
MUST be resumed from a fresh snapshot.

#### Scenario: slow subscriber

- **WHEN** a subscriber cannot keep up and its buffer overflows
- **THEN** the connection is resumed with a fresh snapshot
- **AND** the snapshot reflects the current durable state

#### Scenario: idle session releases its ring

- **WHEN** the last subscriber of a session disconnects
- **THEN** the session's ring and stream are released
- **AND** a later connection starts from a snapshot

### Requirement: The decision countdown is server-authoritative

An open decision's countdown MUST be pausable, resumable and extendable through
`POST /v1/sessions/{id}/decisions/{decisionId}/deadline`. The state MUST be
persisted, survive a restart, and a paused decision MUST NOT time out. Terminal
decisions MUST refuse the change and clear the paused marker. Pause and resume
MUST be idempotent; extend MUST honor an optional `requestId`. The stream MUST
emit the matching `decision.*` frame.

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

### Requirement: The countdown journal is bounded

One decision MUST cap its pause/resume/extend journal at 64 entries. Beyond the
cap a new adjustment MUST be refused while the decision stays answerable, so a
decision read and its stream frames stay bounded. A resume that re-arms a paused
decision MAY write the one over-cap entry so the cap can never trap it frozen.

#### Scenario: 4000 extends cannot grow the row

- **WHEN** a client extends the same decision 4000 times
- **THEN** only 64 adjustment entries are persisted
- **AND** further extends are refused, and the decision is still answerable

### Requirement: Countdown control is permission-gated

The decision stream MUST require session read permission. The deadline change
MUST require session write permission and the same freeze/archive write guard
as answering. For a `plugin.*` lifecycle decision the deadline change MUST
reuse the plugin-answer gate: a machine key is refused and a human needs the
action's `plugin.lifecycle.*` key.

#### Scenario: read-only clients can watch but not control

- **WHEN** a caller holds only session read permission
- **THEN** it can subscribe to the stream
- **AND** its pause/resume/extend request is denied

#### Scenario: machine key cannot hold a plugin approval open

- **WHEN** a bot or service key calls pause/extend on a `plugin.*` decision
- **THEN** the request is refused (403)
- **AND** the fail-closed timeout continues to run
