# session-event-range Specification

## Purpose
The turn-aligned, reverse/forward streaming read of a session's event log over
SSE (`GET /v1/sessions/{id}/events/range`): a chat client loads a bounded
window of recent history and pages older/newer segments on demand without
transferring or materializing the whole log.

## Requirements

### Requirement: Turn-aligned range endpoint

The server MUST expose `GET /v1/sessions/{id}/events/range` with `before=<seq>`
(older), `after=<seq>` (newer) or neither (tail), plus `turns=<n>` (default
100, 1..500). `before`+`after` together MUST answer 400. A turn boundary MUST
be a non-guide `user.message`; a segment spans boundary to next. Sessions
without boundaries page as one segment; compaction events stay in their
segment and an open turn is the last segment.

#### Scenario: newest tail page
- **WHEN** a 10,000-turn session is read with no cursor and `turns=100`
- **THEN** the response carries the newest 100 `user.message` boundaries and
  every event in their segments, in ascending seq order, with
  `hasOlder=true` and `hasNewer=false`

#### Scenario: guide input is not a turn boundary
- **WHEN** a session has a `user.message` with `delivery:"guide"` inside a
  running turn
- **THEN** that guide input is excluded from `LoadTurnBoundaries`,
  `CountTurnBoundaries` and page ordinal metadata (it merges into the running
  turn and opens no segment)

#### Scenario: page older history
- **WHEN** the client requests `before=<first seq of previous page>` and
  `turns=100`
- **THEN** the response carries the 100 segments immediately older than the
  cursor and `nextBeforeSeq` = its first event seq, `nextAfterSeq` = its last
  event seq

#### Scenario: page newer history
- **WHEN** the client requests `after=<last seq of previous page>` and
  `turns=100`
- **THEN** the response carries the 100 segments immediately newer than the
  cursor

#### Scenario: running turn and compaction
- **WHEN** the newest segment has no `run.finished` and contains a
  `compaction` event
- **THEN** both the open turn's events and the compaction event are returned
  in seq order in the newest page

#### Scenario: short or empty session
- **WHEN** the session has fewer turns than `turns`, or no events
- **THEN** one page is returned with `hasOlder=false` (and `hasNewer=false`),
  or an empty page with a terminal metadata frame

#### Scenario: empty cursor page past an edge
- **WHEN** `after=` is at/ past the session tail or `before=` is below the
  first event
- **THEN** the page is empty and the terminal metadata reports
  `hasOlder=false, hasNewer=false` with zero cursors/ordinals

#### Scenario: page ordinal metadata
- **WHEN** a non-empty page is returned
- **THEN** the terminal metadata carries `firstOrdinal`/`lastOrdinal`, the
  1-based ordinals of the page's first/last turns derived from the session's
  `user.message` boundaries

### Requirement: Streaming SSE wire and cursors

The endpoint MUST answer `text/event-stream` with one SSE frame per event
(`id: <seq>`, `event: <kind>`, `data: <payload JSON>`) followed by a terminal
`event: range` metadata frame carrying `nextBeforeSeq`, `nextAfterSeq`,
`hasOlder` and `hasNewer`. The terminal frame MUST NOT carry an `id:` line.
An empty page MUST still emit it. A foreign or missing session MUST answer 404
before headers; an unwired reader MUST answer 503.

#### Scenario: frames and terminal metadata
- **WHEN** a client reads a range response over HTTP
- **THEN** every event frame has an `id:` equal to its seq, and the final
  `event: range` frame reports the page cursors and existence booleans

#### Scenario: cross-tenant read
- **WHEN** a caller reads another tenant's session range
- **THEN** the server answers 404 and the body contains no events

#### Scenario: same-tenant sibling session isolation
- **WHEN** the same tenant owns another session with events, and the tenant
  file carries a foreign-tenant-labelled row
- **THEN** every range/cursor/boundary read (including `LoadEventsReverse`,
  asserted by exact seq set/order) returns only the requested session's own
  rows (neither the sibling's nor the foreign row leaks)

### Requirement: Bounded server-side scan

The store read path MUST use keyset scans with a bounded page size (default
200 rows, max 500) and boundary lookups over `user.message` seqs; it MUST NOT
load the entire session log into memory, MUST NOT create a memory peak that
scales with total session length, and MUST release each scan page before
reading the next. The HTTP handler MUST flush each emitted frame so a slow
reader applies backpressure instead of buffering the whole page.

#### Scenario: 100k-event fixture
- **WHEN** the range reader pages through a 100,000-event session
- **THEN** heap growth stays bounded (no allocation proportional to the full
  log) and each page is emitted incrementally

#### Scenario: per-frame flush
- **WHEN** the handler emits event frames
- **THEN** each event frame is flushed before the next write and before the
  terminal metadata frame (a recorded Write/Flush interleaving proves it; a
  deleted per-frame flush fails the test)

### Requirement: Route permission mirrors session read

`GET /v1/sessions/{id}/events/range` MUST be registered in the access matrix
as a `session.read` resource route on `path:id`, exactly like
`GET /v1/sessions/{id}/events`. The existing `/events` and `/events/stream`
routes MUST keep their contracts unchanged.

#### Scenario: route matrix coverage
- **WHEN** the startup permission-coverage check and route matrix test run
- **THEN** the new route is declared once and matched to its `session.read`
  rule
