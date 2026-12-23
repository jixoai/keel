# Design: keel-session-timeline-loading

## Backend timestamping

- `internal/agent/runner.go`, `agentcore.MessageEndEvent` branch: copy the
  assistant message, stamp `Timestamp: time.Now().UnixMilli()` when the
  provider left it zero, marshal the copy, and attach `inputSeqs` as before.
  The loop's in-memory message stays untouched (the provider transcript never
  needs a commit clock).
- `agentcore.ToolExecutionEndEvent` branch: build `ToolResultMessage` with
  `DurationMs: e.DurationMs` and let `appendToolResult` stamp `Timestamp` when
  zero. `appendToolResult` is the single commit choke point for both live and
  recovery tool results, so recovery results (already carrying `DurationMs`)
  are stamped too.
- `internal/httpapi/input_commit.go` (`marshalClientInputPayload`) and
  `internal/harnessext/turns.go` (`TurnStarter.StartTurn`, using injectable
  `s.Now`) stamp `timestamp` on user input. A replay carries a newer millis
  value; kernel dedupe must not turn that into `ErrKeyConflict`.
- `internal/kernel/validate.go`: `samePayload` canonicalizes JSON after
  deleting the top-level `timestamp` key. `timestamp` is commit metadata, not
  content: the same request/generation/toolCall retried later must dedupe to
  the committed fact (first timestamp wins). Any other field difference still
  conflicts.

## Client plausibility gate

- `packages/chat-surface/src/events.ts` exports
  `EARLIEST_PLAUSIBLE_MS = Date.UTC(2000, 0, 1)` and `plausibleTimestamp`:
  a numeric value at or after that instant is epoch ms; `0`, negative and
  second-precision values are treated as absent (`undefined`).
- Applied to `parseUserMessage` (timestamp/createdAt), `parseAssistantMessage`,
  `parseToolResult`, `parseCompaction`, `parseRunFinished`, and AG-UI's
  `withTimestamp`. `touchSegment` checks the same gate defensively.
- Consequence: a payload stamped `0` never sets `startedAt/endedAt`,
  `ToolCallView.startedAt/finishedAt`; the renderer falls back to
  `runSummary.durationMs` or the local clock as the frozen `WorkSegment`
  contract requires.

## Running indicator

- `ActionLine` gains a `pinned` predicate that forces `opacity: 1` (and
  pointer events) while the turn is active, so the loading motion is visible
  without hover on pointer hosts; touch/terminal hosts already always show it.
- `TurnRow` computes `runningActive = status === "running" && !waiting()`.
  Render `ActionLine` when `runningActive() || copyText() || retryable()`;
  inside it render `<Spinner testID="turn-running-indicator">` while
  `runningActive()`, plus 复制/重试 as before.
- Remove the old `waitingForWords()` spinner block; the bottom row is the one
  persistent loading place through streaming text, thinking and tool calls.
- Settled (`completed|interrupted|failed`) and `waiting` turns render no
  running indicator.
