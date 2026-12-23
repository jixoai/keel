# Proposal: keel-session-timeline-loading

## Why

Issue #601 (Owner 2026-12-23): the conversation timeline shows nonsensical
elapsed values and the running turn loses its loading indicator once the model
starts answering.

- Go never stamps assistant/tool events with a time: the runner marshals the
  provider's `agentcore.AssistantMessage` (`internal/agent/runner.go`) and
  builds `ToolResultMessage` from the execution-end event without a
  `Timestamp`, so durable payloads carry `"timestamp": 0` (`internal/agentcore/message.go`
  has no `omitempty`). The live tool path also drops `durationMs`.
- The client treats `0` as a real instant: `packages/chat-surface/src/events.ts`
  returns it from the parsers, `projection.ts` `touchSegment` writes
  `startedAt/endedAt = 0`, and `web/src/screens/messages.tsx` renders
  `formatElapsed(Date.now() - 0)` as a天文数字 and
  `thinkingDurationMs` as `undefined` (「思考 · 持续了几秒」).
- `waitingForWords()` renders a spinner only before any assistant text,
  thinking or tool call exists; once streaming starts the bottom action row
  (`ActionLine`, where 复制回答 lives) has no loading indicator until the turn
  settles.
- User-message payloads from the HTTP edge and `TurnStarter` carry no
  timestamp either, so input times fall back to `seq`.

## What changes

- Backend: stamp real millisecond commit time (`time.Now().UnixMilli()`) on
  `assistant.message` (runner `MessageEndEvent`), `tool.result`
  (runner `ToolExecutionEndEvent` + `appendToolResult` choke point, also
  carrying `durationMs`), and product/client `user.message` commits
  (`httpapi.marshalClientInputPayload`, `harnessext.TurnStarter.StartTurn`).
- Kernel: idempotent replay compares payload content while ignoring the
  top-level `timestamp` metadata, so a retried or duplicate commit stamped
  later still dedupes instead of raising `ErrKeyConflict`.
- chat-surface: a shared plausibility gate rejects `0`/second-precision
  stamps (`< EARLIEST_PLAUSIBLE_MS`); parsers return `undefined` and
  `touchSegment` refuses to write them, so missing stamps fall back to
  `runSummary.durationMs` / local clock. A segment is seeded from its trigger
  input's commit timestamp so the thinking window starts when the input was
  committed, not when the model answered.
- Compaction: a live in-memory assistant message still carries `Timestamp: 0`
  (providers never stamp it); `lastAssistantUsage` treats 0 as unknown/latest
  so it continues to supply context usage after timestamped committed history
  or a compaction marker.
- Web: while the last turn is `running` and not `waiting`, the bottom
  `ActionLine` is always rendered, pinned visible and carries a spinner
  (`turn-running-indicator`); the pre-text spinner block is removed. The line
  disappears from the running state once the turn settles; `waiting()` keeps
  it hidden.
- Copy format stays `工作中 %{elapsed}` / `已工作 %{elapsed}`; elapsed values
  now derive from real timestamps (`12 秒` / `1 分 20 秒`).

## Non-goals

- No schema change, no new event kind, no migration of historical logs.
- No change to run-state vocabulary or approval semantics.
- No TUI-specific timing rules (the terminal renders the same `TurnRow`).
