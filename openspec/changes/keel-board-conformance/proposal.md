# Proposal: keel-board-conformance

## Why

Issue #197 (P1, track:ui) closes the design-conformance gaps found by the
independent #188 audit against
`openspec/changes/archive/2026-11-28-keel-board-v1/ui/DESIGN.md` (1372 lines,
96 prototype frames). The audit's baseline is v0.15.0 (`7384f929`); the gaps
below were re-checked against the #217 head (`003414fb`) before this change.

The board has the ledger shell, the paper, the queue/thread split and the five
states, but six P1 faces still drift from the contract:

1. the queue flattens nine state tabs instead of five primary tabs plus the
   five `open` sub-chips (§4.1.3);
2. the sync/automation 403 deep link still renders the full page header —
   live/read-only badges, view tabs, channel switcher, refresh and new-task
   entries (§8.1, REVIEW);
3. the new-task sheet is 346px on desktop instead of 480px, and a 390 phone
   gets a bottom card instead of a full-screen sheet (§4.1.8);
4. `ready` uses `info` + inbox, `claimed` uses `success` + lock (green, the
   same family as `completed`) and `blocked` uses `alert` instead of the
   specified `default`/`info`/`warning` + inbox/play/message glyphs (§3.3);
5. the sync entry exposes only a read-only `启用/已停用` badge although
   `PATCH /v1/board/sync/entries/{key}` accepts `enabled`; there is no switch,
   confirmation or rollback (§4.4.2);
6. sync/automation read failures reuse the write-uncertainty copy
   (`连接中断，结果未确认` / `可能已经写入`), telling a reader a read may have
   written something (§8.4, §9.3).

`刷新` on the non-queue views is **not** a defect: §4.4.1/§4.5.1 specify an
explicit refresh for the sync and automation observability pages, which have no
live stream. The realtime contract forbids it only on the queue; that removal
is owned by #185 and is already true in `page.tsx` (`view !== "queue"`).

## What Changes

- **Queue state IA.** Five primary tabs (`open/completed/failed/canceled/all`)
  with the five `open` chips (`open/waiting/ready/claimed/blocked`). The
  existing query vocabulary and deep links (`?state=ready`, `?state=all`, …)
  remain valid: an open sub-state selects the primary `open` tab and its chip.
  Keyboard `[`/`]` cycles the primary tabs; `1`–`5` select chips while `open`.
  No dead link: every state still maps to a real query.
- **Quiet permission face.** A sync/automation 403 (client capability or the
  server's `permission` phase) renders only the explanation and a return path
  to the queue. No header, live/read-only badge, view tabs, channel switcher,
  refresh or new-task action.
- **New-task sheet dimensions.** Desktop uses a 480px right sheet; ≤767 uses a
  full-screen sheet (100% width/height, radius 0, fixed footer). Fields keep
  the existing `size="field"` / touch-floor contract.
- **Status tokens.** `ready` → `default` + `inbox`; `claimed` → `info` + `play`;
  `blocked` → `warning` + `message`; `waiting`/`completed`/`failed`/`canceled`
  keep the §3.3 mapping. Every badge keeps text + icon + tint; lucide remains
  the only glyph set.
- **Sync entry switch.** A `Switch` on each sync entry calls
  `PATCH /v1/board/sync/entries/{key}`. Disabling confirms first (an
  `AlertDialog` explains that sending/receiving stops and copies stay);
  enabling is immediate. The store applies the optimistic value, rolls back on
  failure, exposes a per-entry busy state and shows an inline failure line.
  The tenant `board.sync.enabled=false` state stays a deployment empty state,
  not an editable switch.
- **Read-error copy.** Sync/automation read failures say `没能读到同步/自动化
  状态`, state that nothing was written and offer retry + request id. The
  write-uncertainty sentence remains only on write paths.
- **Non-queue refresh.** Keep the explicit refresh on sync/automation and pin
  it with a test; the queue keeps zero refresh controls (reconnect only).

Out of scope (residual P2, listed in the PR): filter semantics/counts, row
height 68–76, paper width 1180, pagination copy, view-tab counts, task-card
facts, sync health summary badge, new-task field order and claim-now gating.

## Impact

- Affected spec: `agent-board` (queue IA, permission faces, sheet dimensions,
  status tokens, sync entry switch, read-error copy, refresh boundary).
- Affected code: `web/src/screens/board/{page,queue,sync,automation}.tsx`,
  `web/src/screens/board/state.ts`, `web/src/screens/board/harness.tsx`,
  `web/src/data/{board,board-wire,http,fixture-board}.ts`,
  `web/locales/{en,zh-CN}.json`, board tests.
- No route, wire-format or permission-key change. #213 owner UI, #218 tests,
  #210 reconnect and every deep link stay intact.
