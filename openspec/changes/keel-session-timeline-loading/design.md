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
- `internal/httpapi/input_commit.go` (`stampUserMessagePayload`, shared by
  `marshalClientInputPayload` and the `/events` door) and
  `internal/harnessext/turns.go` (`TurnStarter.StartTurn`, using injectable
  `s.Now`) stamp `timestamp` on user input. `appendEvent` replaces any
  client-supplied timestamp on `user.message` before vetting and commit. A
  replay carries a newer millis value; kernel dedupe must not turn that into
  `ErrKeyConflict`.
- `internal/compaction/tokens.go`: an assistant with `Timestamp == 0` is
  treated as unknown/latest (`a.Timestamp == 0 || a.Timestamp >=
  latestPrefixTimestamp`) and never advances `latestPrefixTimestamp`, so a
  live loop answer still supplies context usage after timestamped committed
  history or a compaction marker.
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
- Segment seeding (`projection.ts` `newSegment`/`segmentSeed`): a segment's
  `startedAt` is the commit clock of the input that opened it, bounded by the
  previous boundary:
  - an idle `user_prompt` turn seeds strictly to its trigger input's own
    commit time (or stays undated for a legacy/mixed log without a plausible
    stamp — it never inherits a previous turn's end, which would show idle
    time as elapsed work); real ledger order input `T0`, assistant commit
    `T0+Δ`, tool result `T0+Δ+ε` with `durationMs=ε` gives `startedAt=T0`,
    tool start `T0+Δ`, and a real thinking window `Δ`;
  - a queued/continuation (`queue_drain`, etc.) turn seeds to
    `max(input.createdAt, previous settled turn's last segment.endedAt)` (no
    seed from raw arrival when the previous turn has no plausible end);
  - a guide-opened segment seeds to
    `max(guide.createdAt, previous segment.endedAt)` — the boundary where the
    prior segment's work ended — so a guide that arrived mid-tool does not
    create an overlapping segment window.
- Consequence: a payload stamped `0` never sets `startedAt/endedAt`,
  `ToolCallView.startedAt/finishedAt`; the renderer falls back to
  `runSummary.durationMs` or the local clock as the frozen `WorkSegment`
  contract requires. While a running turn has no ledger start, `TurnRow` keeps
  a local started-at reference for that session/turn (never written back) and
  renders `工作中 N 秒` rather than the bare `工作中`.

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
