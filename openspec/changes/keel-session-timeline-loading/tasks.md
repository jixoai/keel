# Tasks: keel-session-timeline-loading

## 1. Backend timestamps and replay

- [x] 1.1 Runner stamps `assistant.message` commit time when the provider left
      `Timestamp` zero; the loop's in-memory message stays untouched.
- [x] 1.2 Runner `ToolExecutionEndEvent` carries `durationMs`; `appendToolResult`
      stamps `tool.result` `timestamp` when zero (live + recovery paths).
- [x] 1.3 `httpapi` input payload, the `/events` door and
      `TurnStarter.StartTurn` stamp `user.message` `timestamp` (injectable
      clock for tests); a client-supplied timestamp on `/events` is replaced.
- [x] 1.4 Kernel `samePayload` ignores top-level `timestamp` metadata for
      idempotent replay; other content differences still conflict.
- [x] 1.5 Go tests: assistant/tool payload timestamps near commit time, tool
      `durationMs` consistent, user.message timestamp (including `/events`),
      replay dedupe with a newer timestamp, conflicting content still refused.
- [x] 1.6 Compaction `lastAssistantUsage` treats `Timestamp: 0` as
      unknown/latest and never advances the prefix watermark; regression tests
      for a live 0-timestamp answer after committed history and after a
      compaction marker.

## 2. chat-surface plausibility gate

- [x] 2.1 `events.ts` exports `EARLIEST_PLAUSIBLE_MS` + `plausibleTimestamp`;
      user/assistant/tool/compaction/runFinished parsers reject implausible
      stamps; AG-UI timestamp filter follows.
- [x] 2.2 `touchSegment` refuses implausible timestamps.
- [x] 2.3 Projection tests: timestamp 0 sets no segment/tool times and falls
      back to `runSummary.durationMs`; valid ms timestamps still set them.
- [x] 2.4 A segment's `startedAt` is seeded from its trigger input's commit
      timestamp with boundary caps: idle `user_prompt` -> input commit;
      queued/continuation -> `max(input, previous settled turn end)` (no seed
      from raw arrival without a plausible previous end); guide segment ->
      `max(guide commit, previous segment end)`. An idle `user_prompt` seeds
      strictly from its own plausible stamp (a legacy/mixed unstamped prompt
      stays undated rather than inheriting the prior turn's end). Projection
      tests cover the real ledger order (thinking window `firstToolStart −
      T0 = Δ`), the queue_drain boundary repro, the mid-tool guide boundary,
      and the unstamped idle prompt after a timestamped turn.

## 3. Running loading indicator

- [x] 3.1 `ActionLine` accepts a `pinned` predicate that keeps the row visible
      while the turn runs; `TurnRow` renders it during `running` and
      non-`waiting` even with empty copy text.
- [x] 3.2 `Spinner` with `testID="turn-running-indicator"` sits in the bottom
      action row; old pre-text spinner block removed.
- [x] 3.3 Harness/UI tests cover before-text, streaming partial, tool-call
      running, waiting, and settled (`completed`/`interrupted`/`failed`).
- [x] 3.4 Harness `running` fixture is driven through the production
      projection with the real ledger shape; `TurnRow` keeps a local started-at
      fallback for a running turn without a ledger stamp (tested, renders
      `工作中 N 秒` not bare `工作中`).

## 4. Format verification

- [x] 4.1 Unit test `formatElapsed` at 0s, 59s, 60s, 61s and minutes/seconds.
- [x] 4.2 Unit/harness test `thinkingDurationMs` + settled reasoning label
      with real millisecond timestamps (`思考 · 持续了 6 秒`).

## 5. Evidence and PR

- [x] 5.1 Run Go tests for touched packages, chat-surface tests, web
      message-markdown + timing tests; record outputs.
- [x] 5.2 `openspec validate keel-session-timeline-loading --strict` passes.
- [x] 5.3 Commit with alias marker, open PR against main with `Closes #601`.
