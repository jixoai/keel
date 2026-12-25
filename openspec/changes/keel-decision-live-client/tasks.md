# Tasks: keel-decision-live-client

## 1. Contract and transport

- [x] 1.1 Add `DecisionView.paused` / `pausedAt` (optional) and parse them in
  `packages/chat-surface/src/events.ts`; update the projection's open-row update
  and terminal clear.
- [x] 1.2 Add decision stream + deadline-adjustment UI types to
  `web/src/data/contract.ts`.
- [x] 1.3 `KeelHttp.decisionStream(sessionId, handlers)`: fetch SSE through the
  injected transport, snapshot/event frames, `epoch:seq` and numeric ids,
  bounded reconnect, `retry:` hint, 503 body drain + `Retry-After`, unsupported/
  permission stop, and a frame-idle watchdog that reports non-live and reconnects.
- [x] 1.4 `KeelHttp.adjustDecisionDeadline(sessionId, decisionId, request)`:
  POST the deadline route, parse the returned decision row, share the row parser
  with `decisions()`.
- [x] 1.5 Register `decisions.stream` / `decisions.deadline` client capabilities
  in `web/App.tsx`.
- [x] 1.6 `installChatTransport` stops the old decision stream and resubscribes
  the open session through the replacement transport.

## 2. Store

- [x] 2.1 Start the active session's decision stream after history hydration;
  stop it on close/switch/logout; fence callbacks by opening token + session.
- [x] 2.2 Treat `decisions.snapshot` as replacement state: rebuild
  `decisionDeadlines`, reset applied rows, apply every row once on epoch change
  / reconnect.
- [x] 2.3 Project stream frames through the same row-apply path as the journal
  (`opened|answered|timed_out|cancelled|paused|resumed|extended`), including
  `paused`/`pausedAt` and the new deadline on resume/extend.
- [x] 2.4 Poll B becomes fallback-only: no parked-window poll while the stream
  is live; keep it for connecting/reconnecting/503/unsupported/absent stream.
- [x] 2.5 Keep Poll A for pending commands and document the reason in code and
  the PR.
- [x] 2.6 `store.adjustDecisionDeadline(decisionId, mode, options)` with
  requestId, one in-flight adjustment per decision, local answer apply, terminal
  replay, 404/409 conflict state, and an explicit target session for a card that
  unmounted after a session switch.
- [x] 2.7 Per-decision journal seq watermark: an older row from a slow journal
  read is ignored; a snapshot resets it.

## 3. UI

- [x] 3.1 `ApprovalCard`: paused-aware badge (`已暂停 · 剩余 m:ss` from
  `deadline - pausedAt`), no visible tick while paused.
- [x] 3.2 First free-text edit pauses the server countdown; submit resumes when
  the decision is still open.
- [x] 3.3 Explicit `暂停倒计时` / `继续倒计时` control for open decisions with a
  deadline (server pause/resume, never cancel), capability-gated.
- [x] 3.4 Inline submitting / conflict / timeout states.
- [x] 3.5 `conversation.tsx` clock ticks only for a busy run or an open,
  unpaused decision.
- [x] 3.6 Typing-pause self-healing: blur, unmount and app-background resume the
  card's own session; `pausedByTyping` clears only on an accepted resume; an
  in-flight retry is remembered; explicit pause is never auto-resumed.
- [x] 3.7 The countdown button uses the kit `label`/ink token (readable in dark
  and light), not a hand-styled child text.

## 4. Fixture parity

- [x] 4.1 Fixture `adjustDecisionDeadline` mutates the seeded decision event
  (pause/resume/extend) and emits the matching decision event, so TUI cases and
  the demo exercise the same card states.
- [x] 4.2 Fixture advertises `decisions.stream` / `decisions.deadline` when it
  serves the controls.

## 5. Tests

- [x] 5.1 `web/src/data/store.decisions-live.test.ts`: existing journal fallback
  cases stay green; add stream snapshot, terminal-without-poll, paused/resumed,
  epoch-change reconnect snapshot, numeric id, and 503 fallback cases.
- [x] 5.2 `web/src/data/commands.pending.test.ts`: Poll A still replays a
  background command after the decision terminal state (the replay is the
  distinguishing assertion; the vacuous transport-state check was removed).
- [x] 5.3 `web/src/screens/conversation.tui.test.tsx`: explicit pause freezes the
  visible countdown; resume ticks again.
- [x] 5.4 `web/src/screens/approval-prompt.tui.test.tsx`: typing pauses the
  free-text countdown; submit still answers; blur/unmount/in-flight retry/
  explicit-pause cases.
- [x] 5.5 `web/src/screens/approval-visibility.test.tsx`: app-background resume
  (headless; the TUI shard runs it and skips the headless-only lifecycle API).
- [x] 5.6 `nsh check`; affected TUI files; headless visibility case; `node
  scripts/web-tests-shards.mjs --check` (141 files, a=48/b=47/c=46).

## 6. Evidence and PR

- [x] 6.1 Script-generated HTML report + product-state screenshots (1280/390,
  dark/light) for typing-paused, explicit paused, resumed, timed_out and
  reconnect snapshot; UNCOVERED=0; bound to the final head.
- [ ] 6.2 PR with behavior, seams, remaining polls and why, test results,
  evidence paths; note independent A/B/C review is required.

## 7. Residual P2s (issue #324)

- [x] 7.1 `installChatTransport` resubscribe arms `syncDecisionPoll` for the
  replacement's connecting window from the open conversation's view and stops
  it when the stream is live; tests cover a hanging replacement fetch and a
  capability-off replacement (distinguishing: fails without the explicit arm).
- [x] 7.2 Unmount cleanup retry rechecks `pausedByTyping`/`open` on every tick
  (`typingResumeRetry`, test in `approval-prompt.tui.test.tsx`) so it cannot
  send a duplicate resume or a 409 for a settled decision.
- [x] 7.3 Transient resume-write failure is retried once with the same
  `requestId` (`DECISION_RESUME_RETRY_MS`); 4xx refusals and a decision settled
  in the window are not retried; tests in `store.decisions-live.test.ts`.
- [x] 7.4 Numeric `Retry-After` reconnect-delay timing test in
  `store.decisions-live.test.ts`.
- [x] 7.5 `nsh check`; decision/approval TUI files; `node
  scripts/web-tests-shards.mjs --check`.
