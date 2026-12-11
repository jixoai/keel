# Tasks: keel-board-realtime-reconnect

## 1. Audit and reproduction (issue #185)

- [x] 1.1 Confirm the refresh control location after #196 and record the queue
      path that renders it (`web/src/screens/board/page.tsx`, shared header).
- [x] 1.2 Reproduce a dropped SSE on the real `keel serve` + packaged web
      build: header badge leaves 实时, rows stay, and there is no reconnect
      entry other than the refresh button.

## 2. Realtime-only queue

- [x] 2.1 `web/src/screens/board/page.tsx`: do not render the header refresh
      action on the queue/task view; keep it for the snapshot management views
      (同步/自动化).
- [x] 2.2 Add the queue/task disconnected notice: 「实时连接已断开」, stale
      rows named as pre-disconnect data, and a 「重连」 action (`board-connection`
      / `board-reconnect`).
- [x] 2.3 `web/src/data/board.ts`: add `reconnect()` that reopens the feed from
      the current cursor without clearing cache/query; map a manual first
      attempt to `reconnecting`; catch up on `live` for manual and automatic
      reconnects.
- [x] 2.4 Keep the queue page cursor monotonic so a reconcile read cannot move
      `Last-Event-ID` backwards; no polling path is added.

## 3. Tests

- [x] 3.1 Data tests: no queue read while disconnected; manual reconnect passes
      the last cursor, reaches `live`, reconciles the current query once and
      keeps ids unique; older page cursors do not lower the cursor.
- [x] 3.2 TUI tests: the queue has no `board-refresh`; the disconnect notice and
      `board-reconnect` are visible; pressing it restores 实时 and the
      「已恢复实时更新」 notice; automatic transport recovery clears the notice.
- [x] 3.3 Keep the existing board TUI/data suites green (filters, channel,
      new task, pagination, five states).

## 4. Evidence

- [x] 4.1 `scripts/board-realtime-evidence.mjs`: real `keel serve`, packaged
      web, Chromium at 1440×900 and 390×844; before queue (refresh present),
      after queue (absent), disconnect (server killed), status + reconnect,
      recovery with a task created while disconnected; HTML report,
      `UNCOVERED=0`, head SHA recorded. Result:
      `openspec/changes/keel-board-realtime-reconnect/evidence/ui-20261211T160032Z/report.html`.
- [x] 4.2 Gates: `cd web && nsh check`; targeted board TUI/data tests;
      `openspec validate keel-board-realtime-reconnect --strict`;
      kit-size/icon/imports/ui-alignment; clean worktree after evidence.

## 5. Review fixes (PR #210)

- [x] 5.1 P1: catch-up page reconciles with replay-inserted ids and loaded
      pagination instead of replacing `queueIds`; >`PAGE_LIMIT` regression with
      a newest task created while disconnected.
- [x] 5.2 P2.1: already-loaded pages survive reconnect; no collapse to page 1.
- [x] 5.3 P2.2: cached-root task-thread stale has an in-page 「重试」 and copy
      describes the failed thread read/cached content, not a realtime
      interruption; the live badge may stay 实时. Copy no longer points at the
      removed refresh control.
- [x] 5.4 P3: offline/401/403/404 covered; no-poll assertion exceeds the 1s
      lease clock; uint64 ref comparison uses exact decimal order; reconnect
      notice is shared by queue/task/sync/automation; unreachable task refresh
      branch removed; manual copy is neutral; stopped board fetches cannot
      report live.
- [x] 5.5 Evidence seeds >50 work tasks and labels branch base vs
      `origin/main` at capture separately.
- [x] 5.6 Re-review P1: task-stale copy no longer claims SSE interruption;
      TUI probe asserts `badge=实时` while stale and no 「实时更新中断」 text.
- [x] 5.7 Re-review P3: `KeelHttp.boardStream` advances `Last-Event-ID` with
      the same exact uint64 comparator; probe delivers ...992 then ...993 and
      asserts the reconnect header is ...993.
