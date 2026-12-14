# Proposal: keel-decision-live-client

## Why

Issue #299 item 1 (Owner test of 0.19.0): the approval card has a countdown, but
the countdown keeps running while the reader is typing an answer, and there is no
way to stop it. The Owner asked for a stop-countdown control and for the timer to
stop while the user is acting. The same issue also exposed that the web client
never consumes the server push added by #300: it still learns about decisions only
by polling the durable journal.

Verified against `origin/main` (`42d4c5b9`, v0.20.0):

- `internal/harnessapi/decisions_stream.go` serves
  `GET /v1/sessions/{id}/decisions/stream`: one `decisions.snapshot` frame
  (`{decisions, epoch}`, no `id:`, no `seq`) then named
  `decision.opened|answered|timed_out|cancelled|paused|resumed|extended` frames
  with `id: <epoch>:<seq>`.
- `POST /v1/sessions/{id}/decisions/{decisionId}/deadline`
  (`internal/harnessapi/decisions.go:232-303`) pauses/resumes/extends the
  server-owned countdown. It is the only honest "stop the countdown" primitive:
  the durable deadline is kept and `pausedAt` freezes the remaining time.
- `web/src/data/http.ts` has only `decisions()` and `answerDecision()`; the
  stream is not subscribed anywhere, so every server frame is dropped.
- `web/src/data/store.ts` keeps two 1s journal polls:
  - **Poll A** (`COMMAND_DECISION_POLL_MS`, ~2953-2988) watches a pending
    destructive command's decision. It must work while the reader is on a
    different session, because the command's arguments only exist in the
    issuing tab.
  - **Poll B** (`DECISION_JOURNAL_POLL_MS`, ~4179-4226) watches the open
    session's parked turn/decision.
- `web/src/screens/messages.tsx` `ApprovalCard` renders `剩余 m:ss` from
  `store.decisionTimeout(id) ?? decision.deadline`, ticked by
  `conversation.tsx`'s 1s interval. `decision.paused` is not projected, and
  `onLiveEvent` ignores `paused`.

## What Changes

### 1. Live decision stream subscriber

`KeelHttp.decisionStream(sessionId, handlers)` reads
`GET /v1/sessions/{id}/decisions/stream` through the injected transport (the
session bearer must ride it, so not `EventSource`), with the same bounded
reconnect discipline as the storage stream:

- fresh connect → `decisions.snapshot`; the store treats it as replacement
  state: it rebuilds the deadline map and lets every row apply once;
- named frames → the store synthesizes the same `decision` payloads it already
  builds from the journal (`timed_out → timeout`, `paused`/`pausedAt` included)
  and applies them to the conversation projection. The newest journal seq per
  decision is tracked: a slow journal read that returns an older row cannot roll
  a paused/answered card back (a snapshot resets the watermark);
- `id: <epoch>:<seq>` cursors are accepted verbatim. Numeric ids from a legacy
  stream are still delivered (compatibility) but cannot be used to resume a
  named epoch; a malformed/foreign cursor simply reconnects to a snapshot;
- an epoch change or a reconnect snapshot replaces the projection's deadline map
  and applies every row once (no missed `answered`/`timed_out`/`cancelled`);
- an idle watchdog treats a connection with no frame (not even the server's
  heartbeat) for three heartbeat intervals as half-open: it reports non-live
  (re-arming the journal poll), aborts and reconnects;
- 401/403 and 404/501 stop the stream (unsupported/permission); 503 (the 8
  subscribers-per-session budget or a closed broker) drains its body, reports
  `unavailable` and retries with `Retry-After` (or the stream's own `retry:`
  hint, capped), while the journal poll covers the gap. The client never drops a
  decision because the push channel is saturated;
- installing a replacement chat transport stops the old decision stream and
  resubscribes the still-open session through the replacement.

The stream is started for the **active** session only, after the engine has
hydrated history (a decision applied before `hydrate()` would be reset). It is
stopped on close/switch/logout and fenced by an opening token.

### 2. Server-authoritative countdown controls

`KeelHttp.adjustDecisionDeadline(sessionId, decisionId, request)` wraps the
deadline route. Every write sends a `requestId` (idempotency; extend relies on
it, pause/resume are naturally idempotent). The store exposes:

- `adjustDecisionDeadline(decisionId, "pause" | "resume" | "extend", {seconds?})`
  with one in-flight adjustment per decision, immediate local application of the
  answer row, and conflict handling for 404/409 (terminal row or adjustment cap);
- `decisionAdjusting(decisionId)` and `decisionConflict(decisionId)` for the
  card's pending/refused states.

`ApprovalCard`:

- while the free-text input is being edited, the first change pauses the
  countdown on the server; a blur, the card unmounting, or the app moving to the
  background resumes a typing-triggered pause (on the card's own session, even
  after a switch). Submitting resumes it **only if the decision is still open**
  (a failed submit must not leave the row frozen). The `pausedByTyping` fact
  stays set until a resume is accepted; a resume that collides with an in-flight
  adjustment is retried when it settles. An explicit pause is never auto-resumed;
- an explicit control for open decisions with a deadline: `暂停倒计时` when
  running, `继续倒计时` when paused. It maps to the server `pause`/`resume`
  modes, never to cancelling the decision, is labelled with the kit's ink token
  (readable in dark and light), and says exactly that;
- a paused countdown shows `已暂停 · 剩余 m:ss` using `deadline - pausedAt`;
  the visible number stops changing. `resume` uses the server's new deadline;
- submitting, conflict (409/404), and timeout states are visible inline; a
  timeout arrives as a `decision.timed_out` frame (chat word `timeout`).

The control is capability-gated: `decisions.deadline` from
`GET /v1/capabilities` must be true (the client registers its own half at boot).
The stream is used when the deployment says `decisions.stream` is true, or when
the field is unknown (an older deployment that might still serve it); a known
false or an unsupported route keeps the journal poll.

### 3. Polling becomes a fallback

- **Poll B is deleted from the live path**: while the active session's stream is
  `live`, the parked-window journal poll is not scheduled. It remains only as
  the fallback while the stream is `connecting`, `reconnecting`, `unavailable`,
  unsupported, or the transport does not offer the stream. This is required by
  the 8-subscriber/503 contract, the idle watchdog and older deployments;
  without it a saturated or half-open stream would silently stop drawing
  approvals.
- **Poll A stays** (documented exception): it watches a pending destructive
  command's decision for **any** session the tab issued it on, including
  background sessions. This client subscribes one decision stream for the active
  session only; opening one stream per background pending command would consume
  the per-session subscriber budget from this tab and still would not be
  equivalent (the command's session may never be opened in this tab, and the
  stream is per-session, not a journal broadcast). Poll A is bounded to the
  decision window, stops at terminal state, and is the only path that can replay
  the command's arguments. It is not replaced by this change.

## Impact

- Affected specs: `client-shell` (ADDED requirements; the existing
  `keel-approval-visible` requirement stays authoritative for the journal
  fallback).
- Affected code: `web/src/data/http.ts` (stream + deadline write),
  `web/src/data/store.ts` (subscriber, deadline/paused projection, controls,
  poll fallback), `web/src/data/contract.ts`, `packages/chat-surface/src/`
  (`DecisionView.paused/pausedAt`, `parseDecision`), `web/src/screens/messages.tsx`
  and `web/src/screens/conversation.tsx` (card controls/interval),
  `web/src/data/fixture.ts` (demo parity), `web/App.tsx` (client capability
  bits).
- No server/protocol change: #300 already ships the stream and the deadline
  route. No schema change.
- Tests: store decision-live stream cases (snapshot, epoch change, reconnect,
  paused/resumed/extended, timed_out/cancelled, 503 fallback), pending command
  Poll A regression, TUI pause/resume/typing cases, `nsh check`, affected TUI
  suites, shard manifest check.
- Evidence: script-generated HTML report under
  `openspec/changes/keel-decision-live-client/evidence/` with product-state
  screenshots at 1280 and 390, dark and light: typing (paused), explicit
  paused/stopped, resumed, timed_out, reconnect snapshot.
