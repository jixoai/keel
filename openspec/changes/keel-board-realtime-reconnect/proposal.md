# Proposal: keel-board-realtime-reconnect

## Why

Issue #185 (split from Owner feedback #178 item 1): the task queue still shows a
manual 「刷新」 button. The queue is a realtime surface fed by the board's SSE
stream, so the button implies polling, invites double-writes and makes the
reader distrust the live data. The audit in #188 pins the button at
`web/src/screens/board/page.tsx` (currently the shared board header); the queue
also has no explicit disconnected state or reconnect entry. A dropped stream
degrades to the header badge while stale rows keep rendering, and the only
recovery affordance the reader sees is the refresh button being removed.

The server contract already supports the correct shape: `GET /v1/board/events`
accepts `Last-Event-ID`/`after`, and `KeelHttp.boardStream`
(`web/src/data/http.ts:3150`) reconnects from the last cursor with bounded
backoff. The client must expose that mechanism instead of a manual reload.

## What Changes

- **No manual refresh in the realtime queue.** The shared board header keeps
  its reload action for the non-realtime management views (同步/自动化) but
  never renders it on the queue/task view. The queue's initial-read error keeps
  its explicit 「重试」 recovery; no control exists to paper over a live gap.
- **Explicit disconnected state.** While the stream is `offline`/`reconnecting`,
  the queue/task view shows 「实时连接已断开」 plus the fact that rows are the
  pre-disconnect data. Stale rows are never presented as live: the live badge
  leaves 实时 and the last-event line says the data is from before the drop.
- **Reconnect entry.** A 「重连」 action reopens the stream from
  `liveCursor`/`Last-Event-ID` without clearing the cache, filters or channel.
  It is not a queue refresh: it does not reset or poll the list. Automatic
  reconnect after transport recovery stays the primary path; the manual action
  is available while offline or while a backoff retry is pending.
- **Catch-up without duplicates or losses.** A reconnect that reaches `live`
  replays events after the cursor and reconciles the first page under the
  current query. The page response is merged with, not substituted for, the
  rows this tab already has: replay-inserted rows survive even when they are
  newer than page 1, and already-loaded pagination is preserved. The queue
  page's cursor is monotonic using exact uint64 decimal order (a stale page
  read can never lower it), the HTTP SSE reader advances `Last-Event-ID` with
  the same comparator, and the existing cursor/seen gates de-duplicate
  at-least-once delivery.
- **Task-thread stale recovery.** A cached thread whose read fails now offers
  an in-page 「重试」 (`board-task-retry`) instead of pointing at the removed
  refresh control. The copy describes the failed thread read/cached content;
  it does not claim the SSE stream is down, so the live badge may stay 实时.
- **No polling fallback.** Removing the button does not introduce a timer or a
  hidden list read; the queue reads only on open, filter/pagination changes,
  writes and reconnect catch-up.

Out of scope: changing the server SSE contract, sync/automation retry
semantics, or adding a general polling framework.

## Impact

- Spec: `agent-board` (realtime-only queue, disconnect status, reconnect).
- Code: `web/src/data/board.ts`,
  `web/src/screens/board/{page,harness}.tsx`, board data/TUI tests,
  `scripts/board-realtime-evidence.mjs`.
- Evidence: before/after and disconnect/recovery screenshots at 1440 and 390,
  generated HTML report with `UNCOVERED=0`.
