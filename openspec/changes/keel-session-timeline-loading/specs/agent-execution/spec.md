# agent-execution Specification

## ADDED Requirements

### Requirement: Event payloads carry commit timestamps

Committed `user.message`, `assistant.message` and `tool.result` payloads MUST
carry a real epoch-millisecond `timestamp` stamped at commit time. A live
`tool.result` MUST also carry the execution `durationMs` the summary reports,
so clients derive tool start as `timestamp - durationMs`.

#### Scenario: assistant and tool events are stamped

- **WHEN** a run commits an assistant answer and a tool result
- **THEN** each payload's `timestamp` is a millisecond epoch near the commit
  time, not `0`
- **AND** the tool result's `durationMs` is present and equals the timing in
  `run.finished`

#### Scenario: user input is stamped

- **WHEN** a client or product turn commits `user.message` through
  `POST /input`, `POST /events`, or `TurnStarter.StartTurn`
- **THEN** the payload carries the server commit millisecond `timestamp`
- **AND** a client-supplied timestamp on `POST /events` is replaced, not
  trusted

### Requirement: Unstamped live answers still supply context usage

Context-token estimation MUST treat an assistant message with an absent
(`0`) timestamp as unknown/latest rather than as epoch-zero history, and an
absent timestamp MUST NOT advance the applicable-prefix watermark. A live
in-memory answer after timestamped committed history or a compaction
checkpoint MUST still provide the newest usage to `EstimateContextTokens`.

#### Scenario: live answer after timestamped history

- **GIVEN** a committed assistant message with `Timestamp: 100` and usage 120
- **AND** a fresh live assistant message with `Timestamp: 0` and usage 600
- **WHEN** `EstimateContextTokens` runs
- **THEN** it reports the fresh usage 600, not the stale 120

#### Scenario: live answer after a compaction marker

- **GIVEN** a timestamped committed answer before a `CompactionMessage`
  carrying the commit clock
- **AND** a fresh live assistant message with `Timestamp: 0` and usage 600
  after the marker
- **WHEN** `EstimateContextTokens` runs
- **THEN** it reports the live usage 600; without the live answer the
  pre-marker usage remains ignored

### Requirement: Timestamp is not idempotency content

Idempotent replay MUST compare payload content while ignoring the top-level
`timestamp` metadata: a retried or duplicate commit stamped later MUST dedupe
to the already-committed fact instead of raising a key conflict. Any other
field difference MUST still conflict.

#### Scenario: replay with a newer timestamp

- **GIVEN** a committed event with `"timestamp": 1000`
- **WHEN** the same idempotency key is committed again with identical content
  and `"timestamp": 2000`
- **THEN** the kernel answers the original receipt as deduped and appends
  nothing

#### Scenario: different content still conflicts

- **GIVEN** a committed event
- **WHEN** the same idempotency key is committed with different content (even
  with a different timestamp)
- **THEN** the kernel refuses with a key conflict
