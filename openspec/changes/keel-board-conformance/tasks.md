# Tasks: keel-board-conformance

## 1. Queue state IA (#197 P1-1)

- [ ] 1.1 `data/board.ts`: add the five primary tabs, the five `open` chips and
      the state→primary/chip mapping; keep the nine-token query vocabulary and
      `boardQueryFromSearch`/`boardSearchOf` unchanged.
- [ ] 1.2 `queue.tsx`: render five primary `Tabs` (line) and, while `open`, the
      five chips; chips set `state`, primary tabs set their own state; keep
      `board-state-tab-<state>` IDs for the primary faces and add
      `board-state-chip-<state>`.
- [ ] 1.3 Keyboard `[`/`]` cycles primary tabs; `1`–`5` selects chips while
      `open`; shortcut help lists both.
- [ ] 1.4 Update the TUI/web geometry tests for five primary + five chips while
      retaining the #218 390-wrap and 1280-single-line coverage.

## 2. Quiet permission faces (#197 P1-2)

- [ ] 2.1 `page.tsx`: when the route is sync/automation and `board.manage` is
      absent (or the server phase is `permission`), render only the permission
      explanation + return-to-queue; no header, live badge, view tabs, channel
      switcher, refresh or new-task.
- [ ] 2.2 `permission.tsx`/`PagePermission`: allow the board permission face to
      return to the queue (existing workspace default kept for other screens).
- [ ] 2.3 Tests assert `board-header`, `board-view-tabs`, `board-live` and
      `board-refresh` are absent on both client and server 403 faces.

## 3. New-task sheet dimensions (#197 P1-3)

- [ ] 3.1 `page.tsx`: desktop (>767) right sheet width 480px; ≤767 full-screen
      (100% width/height, radius 0), footer fixed.
- [ ] 3.2 Browser test measures the panel (480 at 1280; viewport-covering at
      390) and keeps the 44px footer/field floor.

## 4. Status tokens (#197 P1-4)

- [ ] 4.1 `data/board.ts`: `boardStateTone`/`boardStateIcon` map `ready` to
      default+inbox, `claimed` to info+play, `blocked` to warning+message; the
      other four states keep §3.3.
- [ ] 4.2 Data test pins the full mapping; queue badges reuse it (no local
      overrides).

## 5. Sync entry switch (#197 P1-5)

- [ ] 5.1 `board-wire.ts`/`http.ts`: `boardSyncEntryEnabled(key, enabled)` via
      `PATCH /v1/board/sync/entries/{key}`; parse the `{entry}` answer.
- [ ] 5.2 `data/board.ts`: `setSyncEntryEnabled` with optimistic update,
      per-entry busy, rollback + inline failure, success notice.
- [ ] 5.3 `sync.tsx`: Switch on each entry; disabling opens an `AlertDialog`
      with the stop/copies-stay copy; enabling is immediate; inline error.
- [ ] 5.4 Fixture + harness implement the PATCH and a `sync-toggle-error`
      scenario; tests cover confirm, success, rollback and the five states.
- [ ] 5.5 `board.sync.enabled=false` stays a deployment empty state; no fake
      tenant switch.

## 6. Read-error vs write-uncertainty copy (#197 P1-6)

- [ ] 6.1 Add `board.sync.errorTitle/errorDescription` and
      `board.auto.errorTitle/errorDescription` (en/zh parity, placeholder
      parity); remove the write-uncertainty composition from both read pages.
- [ ] 6.2 Sync/automation error pages show the read copy + request id + retry;
      the write path keeps its “result unconfirmed” copy.
- [ ] 6.3 Tests pin the read copy and assert `可能已经写入` is absent on both
      error faces.

## 7. Refresh boundary (issue inspection)

- [ ] 7.1 Keep the explicit refresh on sync/automation (§4.4.1/§4.5.1) and
      assert the queue still has none; document the justification in the PR.

## 8. Evidence and gates

- [ ] 8.1 Script-generated 1280 + 390 before/after shots for queue (5 states,
      all statuses, `state=ready`), task, new-task, sync (5 states + toggle
      confirm/error), automation (5 states), permission faces; en spot checks.
- [ ] 8.2 HTML report with per-file → state mapping and UNCOVERED=0.
- [ ] 8.3 `nsh check`, kit size/icon/imports lints, `openspec validate
      keel-board-conformance --strict`, targeted board data/TUI/i18n/web tests,
      then the full TUI suite (record totals).
- [ ] 8.4 Rebase onto `origin/main` with `git rebase --onto origin/main
      003414fb` after #217 lands; verify `git diff origin/main...HEAD` contains
      only this conformance change.
- [ ] 8.5 Focused commits with the `🤖jixoai/keel@quarry49⌨️` trailer, push,
      open the PR with `Closes #197`, evidence links, gap mapping and residual
      P2 list.
