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

- **WHEN** the ledger order is input at `T0`, assistant commit at `T0+Δ`, and
  a tool result at `T0+Δ+ε` with `durationMs=ε`
- **THEN** the segment is seeded with `startedAt = T0` from the trigger input
  commit timestamp
- **AND** the tool call records `startedAt = T0+Δ` and `finishedAt = T0+Δ+ε`
- **AND** the thinking window is `first tool start − T0 = Δ`, not undefined

#### Scenario: unstamped idle prompt after a timestamped turn stays undated

- **WHEN** an idle `user_prompt` has no plausible timestamp (legacy/mixed
  log) and an earlier turn settled with a timestamp
- **THEN** the new segment has no `startedAt` (never the previous turn's end)
- **AND** a stamped idle prompt later than the previous end seeds from its own
  commit timestamp

#### Scenario: queued turn starts at the previous turn's settle boundary

- **WHEN** a queued input was committed while an earlier turn was running,
  that turn settled at `T1`, and the queued turn's answer commits at `T2`
- **THEN** the queued turn's first segment seeds `startedAt = max(input
  commit, T1)`, so its settled span is `T2 − T1`, not `T2 − input commit`

#### Scenario: guide segment starts at the previous segment's end boundary

- **WHEN** a guide input arrives mid-tool at `T0+3s` and the prior segment
  ends at `T0+6s`
- **THEN** the guide segment seeds `startedAt = max(guide commit,
  prior.endedAt)` and does not overlap the prior segment

#### Scenario: running turn without ledger timestamps

- **WHEN** a running turn's segment has no plausible `startedAt`
- **THEN** `TurnRow` uses a local started-at reference for that session/turn
  (never written back to the view) and renders `工作中 N 秒`, not the bare
  `工作中`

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
