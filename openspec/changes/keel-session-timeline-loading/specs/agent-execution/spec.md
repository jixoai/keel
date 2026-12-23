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

- **WHEN** a client or product turn commits `user.message`
- **THEN** the payload carries the commit millisecond `timestamp`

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
