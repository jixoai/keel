# Evidence: keel-session-timeline-loading

Issue #601 — session timestamps and the running-turn loading indicator.

## Root causes (source at `origin/main` 4b2d5efcb)

- Backend: providers never set `agentcore.AssistantMessage.Timestamp`;
  `internal/agent/runner.go` marshalled the message and built
  `ToolResultMessage` without a timestamp (and without `durationMs`), so
  durable payloads carried `"timestamp": 0`.
- Client: `packages/chat-surface/src/events.ts` returned `num(p.timestamp)`
  (0); `projection.ts` `touchSegment` wrote `startedAt/endedAt = 0`.
  `web/src/screens/messages.tsx` rendered `formatElapsed(Date.now() - 0)` as a
 天文数字 and `thinkingDurationMs` fell back to `undefined`
  (「思考 · 持续了几秒」).
- Indicator: `waitingForWords()` rendered a spinner only before any text,
  thinking or tool call; the bottom `ActionLine` had no spinner.

## Red → green (fresh baseline worktree `/private/tmp/keel-601-base` at
`origin/main`)

Go (SQLite / mem kernel; same tests on head):

- `go test ./internal/agent -run TestRunnerStampsAssistantAndToolTimestamps`:
  baseline FAIL `assistant.message[1] payload carries timestamp 0`;
  head PASS.
- `go test ./internal/harnessext -run TestStartTurnStampsUserMessageTimestamp`:
  baseline FAIL `user.message timestamp = 0, want 1798021800123`; head PASS.
- `go test ./internal/kernel -run TestIdempotentReplayIgnoresCommitTimestamp`:
  baseline FAIL `key-conflict: idempotency key req:req-ts already names a
  committed user.message with different content`; head PASS.
- `go test ./internal/httpapi -run TestClientInputPayloadStampsTimestamp`:
  head PASS (the payload had no timestamp at baseline).

Client projection (`cd packages/chat-surface && bun test`):

- `event timestamp plausibility (issue #601)` three cases: baseline FAIL
  (startedAt/endedAt were 0; valid ms tool result did not use durationMs);
  head 96/96 PASS.

Web harness (`cd web && nsh test src/screens/message-markdown.test.tsx`,
also `--target tui`):

- `running: 底部行在开字前 / 流式中 / 工具调用中都显示 loading 指示器`:
  baseline FAIL `streaming:false` (old `waitingForWords` only covered the
  before-text phase, and head pins the 开字前 phase too because the old code
  rendered the spinner before text); head PASS (15/15) on both targets.
- `running: 工作中显示真实经过时间，思考折叠标题是真实秒数`,
  `settled: 已完成回合显示已工作时间与真实思考秒数`,
  `running: 等待审批 / 已完成 / 已停止 / 失败时不显示 loading 指示器`:
  head PASS.

Timeline formatting (`web/src/screens/message-timing.test.ts`): 4/4 PASS
(0s/59s/60s/61s/minutes-seconds; thinking window; runSummary fallback).

## Commands run on head

- `go test ./internal/kernel/... ./internal/agent/... ./internal/harnessext/... ./internal/httpapi/...` (no DSN; SQLite/mem paths) — PASS.
- With temporary PostgreSQL 18 (`127.0.0.1:13751`, removed afterwards):
  `KEEL_TEST_DSN=... go test -p 1 -count=1 ./internal/agent/... ./internal/provider/... ./internal/kernel/... ./internal/harnessext/... ./internal/httpapi/...` — PASS.
  (A parallel `-p` run of httpapi hit an unrelated pre-existing `TestSessionSingleResourceAllowsOwner` 40P01 deadlock; serial `-p 1` passes.)
- `cd packages/chat-surface && bun test` — 96 pass, 0 fail.
- `cd web && nsh check` — No type errors.
- `cd web && nsh test src/screens/message-markdown.test.tsx` — 15 pass.
- `cd web && nsh test --target tui src/screens/message-markdown.test.tsx` — 15 pass.
- `cd web && nsh test src/screens/message-timing.test.ts` — 4 pass.
- `cd web && nsh test src/screens/conversation-i18n.tui.test.tsx` — 6 pass.
- `cd web && nsh test App.tui.test.tsx --filter "waiting session row"` / `--filter "打磨"` — pass.
- `node scripts/web-tests-shards.mjs --check` — after adding
  `src/screens/message-timing.test.ts` to shard b, union matches (exit 0).

Known baseline (unchanged, reproduced on `/private/tmp/keel-601-base`):
`web/src/screens/conversation.tui.test.tsx` has 6/19 failing tests on
`origin/main`: 工具工作默认收束 (row height 93 vs 64), 开放审批使用 20px,
审批箭头游标, 运行中的队列与停止, 模型选择状态栏, 长历史页码提示.
The same 6 fail on head with this change — no new failures.

## Reviewer NO-MERGE follow-up (head `d09393292` findings)

- P1-1: `projection.ts` `newSegment`/`segmentSeed` seeds a segment's
  `startedAt` from a plausible trigger input `createdAt` with boundary caps:
  idle `user_prompt` -> input commit; queued/continuation -> previous settled
  turn end (no raw-arrival seed without a plausible prior end); guide segment
  -> previous segment's end boundary. Projection tests feed the real ledger
  order (`user T0 -> assistant T0+Δ -> tool.result T0+Δ+ε/durationMs`) and
  assert `startedAt == T0`, tool start `T0+Δ`, thinking window `Δ`; they also
  cover the queue_drain boundary repro and the mid-tool guide boundary; an
  unstamped idle `user_prompt` after a timestamped turn stays undated (never
  inherits previous end).
- P2-1: `message-markdown.harness.tsx` `running` fixture is now built from
  real wire events and run through the production `ConversationProjection`;
  tests read `思考 · 持续了 2 秒` from the projected `TurnView` (non-vacuous).
- P1-2: `compaction/tokens.go` treats `Timestamp == 0` as unknown/latest and
  never advances the prefix watermark; `usage_test.go` adds live-answer
  regressions after committed history and after a compaction marker.
- P2-2: `httpapi` `stampUserMessagePayload` is shared by `/input` and
  `POST /v1/sessions/{id}/events`; `/events` replaces any client timestamp
  before vetting/commit; tests cover both paths.
- P2-3: `TurnRow` keeps a local started-at reference (`localRunStart`, keyed
  by session+turn, never written back) when a running segment has no plausible
  `startedAt`; harness `unstamped` phase asserts `工作中 9 秒`.
- P3: `internal/agent/timestamp_test.go` commits its input with the edge's
  commit timestamp and asserts `user.message` non-zero near now (no skip).

No persistent daemons were left: the temporary postgres container
`keel-601-pg` was removed; the baseline worktree `/private/tmp/keel-601-base`
is detached and can be removed with `git worktree remove`.
