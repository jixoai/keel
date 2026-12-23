# conversation-timeline Specification

## ADDED Requirements

### Requirement: Implausible timestamps never claim the timeline

Conversation parsing and projection MUST treat a timestamp before
`EARLIEST_PLAUSIBLE_MS` (2000-01-01, epoch ms) — including `0` and
second-precision values — as absent. Such values MUST NOT set
`WorkSegment.startedAt/endedAt` or `ToolCallView.startedAt/finishedAt`; the
renderer falls back to `runSummary.durationMs` or a local clock.

#### Scenario: zero payload timestamp

- **WHEN** a committed assistant message or tool result has
  `"timestamp": 0`
- **THEN** the projected segment has no `startedAt`/`endedAt` from that event
- **AND** a settled single-run turn still displays its `durationMs` as
  worked time

#### Scenario: real millisecond timestamp

- **WHEN** an assistant message carries an epoch-ms timestamp
- **THEN** the segment records it as `startedAt`/`endedAt`
- **AND** a tool result with `durationMs` derives its `startedAt` as
  `timestamp - durationMs`

### Requirement: Running turn keeps a bottom loading indicator

While a turn's status is `running` and the conversation is not waiting on an
approval, the bottom action row MUST be rendered and pinned visible with a
loading spinner (`turn-running-indicator`), through partial text, thinking and
tool calls, until the turn settles. Settled and waiting turns MUST NOT show it.

#### Scenario: running states show the spinner

- **WHEN** the last turn is `running` before any word, while streaming a
  partial, or while a tool call is in flight
- **THEN** `turn-running-indicator` is shown in the bottom action row

#### Scenario: settled and waiting states hide it

- **WHEN** the turn is `completed`, `interrupted`, or `failed`
- **OR** the conversation is `waiting` on a decision
- **THEN** `turn-running-indicator` is not shown
