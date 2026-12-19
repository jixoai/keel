# realtime-session-events

## ADDED Requirements

### Requirement: Tenant-wide multiplexed session stream

Keel MUST expose one SSE endpoint that carries committed events for many
sessions of the same tenant on a single connection:
`GET /v1/events/stream?sessions=<id1>,<id2>,…&after=<cursor>`.

`sessions` MUST be a comma-separated or repeated list of session UUIDs,
de-duplicated and bounded (at most 64). Each frame MUST be
`event: flow` with `id: <base64url(JSON {"sessionId":"…","seq":N})>` and data
`{"sessionId","seq","kind","ts","payload"}`. `id` is opaque to the client and
`seq` is the per-session ledger sequence. The endpoint MUST be tenant-scoped and
MUST authorize `session.read` on every named session before writing headers; a
foreign or missing session MUST answer 404 and a malformed session id MUST
answer 400, never an endless 200.

`after` MUST be an opaque base64url JSON object `{"<sessionId>": <seq>, …}`.
A session present in the map resumes after its `seq`; a session absent from the
map, or an omitted `after`, starts live-only at that session's current tip.
`Last-Event-ID` MUST NOT be used for this endpoint because it cannot carry N
cursors.

The existing per-session stream MUST remain unchanged: same route, `id: <seq>`
frames, `Last-Event-ID` behavior and partials.

#### Scenario: fifty sessions on one connection
- **WHEN** a client connects with 50 sessions and a cursor map, then the
  sessions commit new events
- **THEN** every event arrives on the one connection as a `flow` frame naming
  its session and seq
- **AND** no per-session connection is required

#### Scenario: reconnect replays each cursor
- **WHEN** the client reconnects with `after` naming seq 20 for session A and
  seq 7 for session B
- **THEN** only A events with seq > 20 and B events with seq > 7 are replayed
- **AND** a session absent from the map starts at its current tip (live-only)

#### Scenario: foreign session is a 404
- **WHEN** the named session belongs to another tenant (or does not exist)
- **THEN** the endpoint answers 404 before writing any SSE header

### Requirement: Slow consumers receive a replayable lag frame

The multiplexed stream MUST bound its connection queue. When a session's queue
is full, the handler MUST NOT silently drop committed events: it MUST emit an
id-less `event: lag` frame with
`{"sessionId":"…","fromSeq":N,"toSeq":M}` for the exact dropped range and keep
the session cursor at `M`. The client MUST be able to replay that range through
`GET /v1/sessions/{id}/events?after=`. Transient partial frames
(`?partials=1`) remain droppable by contract and MUST NOT produce a lag frame.

#### Scenario: slow consumer lag
- **WHEN** a client stops reading while a session commits events beyond the
  bounded queue
- **THEN** the stream emits one `lag` frame naming the dropped seq range
- **AND** no committed event is lost: the client replays the range through the
  per-session endpoint

#### Scenario: no duplicate or gap when the queue is not saturated
- **WHEN** the client keeps up with the stream
- **THEN** each session's flow frames arrive in strictly increasing seq order
  exactly once
