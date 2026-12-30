# Board domain Weight decomposition — evidence (#717)

- Branch: `refactor/weights-board`
- Base commit: `121365683722117f547bbd1f26823a2fc9acd242` (doctrine #720 + #714/#716)
- Code commit: `d35aa3e5eef9a90b9dcf2d2076107c16aa4ba64f` (rebased onto `1dcbda10e` #727 workspace-nav)
- Domain: `board` (14 Weights / 14 pure machines / 128 states)
- Generated: 2026-12-30

## PR #730 round-1 review fixes

- **P0 (signals relocated to data/)**: deleted `web/src/data/board-ui-state.ts`. Face-selecting overlay visibility now lives in the `board.sheet` machine (`weights/board/sheet.machine.ts`) through one `createWeightController` store per overlay (`weights/board/overlay-state.ts`: new task, create channel, manage/rename/owners, filters, watcher/schedule creation, sync inbox, sync switch confirm, schedule cancel, watcher sheet). The open task dialog is the `board.dialog` singleton controller (`weights/board/dialog-state.ts`, with a `reset` event for route/readOnly reset). Remaining transients (draft fields, queue cursor, project retry token, focus flag, restore payloads) live in `weights/board/ui-state.ts` — inside the scanned `weights/` root — each with a reasoned `ui-composition: allow-weight-bare-signal <reason>` inline exemption (34 exemptions, docs/UI-COMPOSITION.md §6). No hidden `data/` module remains.
- **P1 (`createLocalSignal` alias)**: removed from `weights/board/runtime.ts`. Filter-sheet focus uses a plain view-ref closure; root focus keys bind/unbind on the root's own `onFocus`/`onBlur`; embed retry is a port effect of `embed.machine`'s `retry` event (`installTransport(true)`), no retry-counter signal.
- **P1 (`state?:` bypass)**: every board Weight now takes `facts?:` (same derived resolver as production, no state override): `BoardQueue`, `BoardTaskPage`, `BoardTaskCard`, `Composer`, `TaskDialogs`, `BoardSyncStatus`, `BoardAutomation`, `BoardSurface`, `NewTaskSheet`.
- **P1 (vacuous negative control)**: `weights.tui.test.tsx` mounts production `BoardQueue`/`BoardSyncStatus` through `weights.harness.tsx` with forged facts; the derived face marker renders and the mismatched marker never does (and disappears across a facts transition). `manifest.test.ts` keeps the pure meta/machine coverage.
- **P2 (decorative dispatch)**: `TaskDialogs` dispatches `submit`/`submitted`/`failed`/`unavailable` through the dialog machine; queue tabs, chips, `[`/`]` and 1–5 keys dispatch `filter-state` through the queue machine's port (`applyBoardQuery`); automation row actions (watcher deliveries/toggle/retry, schedule toggle/cancel) dispatch through the automation machine; the automation machine now allows toggling another schedule while one is revoked.
- **P2 (evidence)**: `codeCommit` and `baseCommit` bound (see header); manifest count is 14 Weights / 128 states (was 13 / 126); `generatedAt` added.
- **P2 (baselines)**: composition baseline 418 → 360 (only the 58 board screen entries removed, +0); doctrine baseline 576 → 570 (only the 6 board `no-middot-separator` entries removed, +0). Other lanes' resolved entries on main were left for their lanes.
- **P3**: `permission-weight.tsx` renamed `permission-face.tsx` (shared atom wrapper; the Weight boundary is `board.page` / `board.sync` / `board.automation`), so no unregistered `*-weight.tsx` remains.

## Delivered

- **Pure machines** `web/src/weights/board/{page,live,queue,task,composer,task-card,sync,automation,new-task,dialog,channel,sheet,fold,embed}.machine.ts`
  (`import type` only; enumerable `states`, `initial`, total deterministic `transition` with explicit rejection codes and pure `WeightEffect` lists driven through an injected port).
- **Weight components** `web/src/weights/board/{queue,task,sync,automation,surface}-weight.tsx` built only from kit atoms / child Weights / domain atoms (`atoms.tsx`, `faces.tsx`, `permission-face.tsx`) and driven through `createDerivedWeightController` (`runtime.ts`) or `createWeightController` (`dialog-state.ts`, `overlay-state.ts`). The embed view `web/src/embed/board-view.tsx` consumes `embed.machine` the same way.
- **Manifest** `web/src/weights/board/manifest.ts` — `domainWeights: WeightMeta[]` (14 entries incl. `board.sheet`, every machine state mapped to one solid-glass `PreviewStateId`); `web/src/weights/registry.generated.ts` regenerated (6 domains: board, books, example, settings, workspace-chat, workspace-nav).
- **Single owner of board transient UI inputs** `web/src/weights/board/ui-state.ts`; `web/src/screens/board/state.ts` re-exports it plus `overlay-state`/`dialog-state`. The six board screen files (`queue`, `task`, `sync`, `automation`, `surface`, `permission`) are compatibility re-exports of the Weight components; routes/testIDs/permission faces are unchanged.
- **Tests**
  - `web/src/weights/board/machines.test.ts` — 20 tests: table-driven coverage of every manifest state for all 14 machines (incl. `board.sheet`), reject/denied paths, dialog reset, `foldWeight`, meta↔machine state mapping.
  - `web/src/weights/board/manifest.test.ts` — 3 tests: unique ids, one entry per machine, exact state mapping, negative controls.
  - `web/src/weights/board/weights.tui.test.tsx` — 7 tests: facts-seam forged-facts negative controls (queue + sync), real board harness fixture states (queue loading/empty/error/filtered; page permission/disabled/not-found/migrate/sync-*/automation-*; sync loading/error/disabled/empty/ready; automation loading/error/empty/revoked; task page loading/error/ready-two-pane; task card ready).
  - `web/src/weights/board/weights.harness.tsx` — mounts production Weights through the `facts` seam (no state bypass).

## Wired vs not (honest)

| Weight | Wired? | Notes |
|---|---|---|
| board.page | YES | permission chain / phase / route / quiet 403 faces; refresh/navigate/open-task/back/workspace through port |
| board.live | YES | derived from liveStatus + blankQueueError; reconnect through port |
| board.queue | YES | derived face drives all branches; tabs/chips/keyboard filter-state, open-task, new-task, create-channel, clear/show-all/back-project/load-more/retry/open-filters through port; filter sheet open/close via board.sheet store |
| board.task | YES | derived face (loading/error/stale/ready/ready-two-pane/ready-compact); back/open-task/retry through port |
| board.composer | PARTIAL | derived face + `reply-send` port; the draft string is a transient input signal (`replyDraft`) |
| board.task-card | YES | derived face; copy-link port; move gating in machine |
| board.sync | YES | derived face; retry/retry-dead/toggle-switch through port; inbox sheet + switch confirm via board.sheet stores |
| board.automation | YES | derived face; retry/open-watcher-deliveries/toggle-watcher/retry-watcher-dead/toggle-schedule/cancel-schedule/open-create-*/submit-*/confirm-cancel/close-sheet through port; row actions dispatch |
| board.new-task | YES | derived face; open/close/submit/created via machine; sheet visibility via board.sheet store |
| board.dialog | YES | singleton machine state drives `TaskDialogs` faces; open/submit/submitted/failed/unavailable/reset events |
| board.channel | YES | four sheets derive from machine (manage-loading/ready/empty/error/permission/stale, create/rename/owners open/submitting/error); close/create/rename/switch through dispatch |
| board.sheet | YES | one controller per overlay; open/close/reopen machine state |
| board.fold | YES | CopyRow Collapsible fold |
| board.embed | YES | bootstrap gate; retry effect installs transport |

## Gates (real output at code commit `21e8c94f3`)

- `cd web && nsh check` → `✓ No type errors in .`
- `nsh test --target tui src/weights/board/machines.test.ts` → 20 passed, 0 failed
- `nsh test --target tui src/weights/board/manifest.test.ts` → 3 passed, 0 failed
- `nsh test --target tui src/weights/board/weights.tui.test.tsx` → 7 passed, 0 failed
- `nsh test --target tui src/screens/board/board.tui.test.tsx` → 49 passed, 0 failed
- `nsh test --target tui src/screens/board/{runtime.test.ts,board.i18n.test.tsx,filter-close.test.ts}` → 14 passed, 0 failed
- `nsh test --target tui src/embed/{board-view.tui.test.tsx,board-view.store.test.tsx,board-view.smoke.tui.test.tsx,board-runtime.test.ts}` → 72 passed, 0 failed
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules)
- `nsh test --target web src/screens/board/board.web.test.tsx` → 15 passed, 0 failed (incl. 320 sync lag wrap)
- `nsh test --target tui src/screens/app-shell-s2a.tui.test.tsx` → 12 passed, 0 failed (CI flake not reproduced locally)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 360 条，扫描 214 文件 = 69 屏幕 + 145 Weight 文件；已注册 80 个 Weight；说明豁免 47 条）`; board entries 58→0 (baseline 418→360, +0/-58)
- `node scripts/gen-weight-registry.mjs --check` → `up to date (6 domain(s): board, books, example, settings, workspace-chat, workspace-nav)`
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条，扫描 422 文件；说明豁免 11 条）`; board entries removed 6 (576→570, +0/-6)
- `node scripts/i18n-lint.mjs --web web` → `violations 2881 (baseline 2881, fresh 0, resolved 0, structural 0)`
- `node scripts/ui-alignment.mjs --web web` → clean
- `kit-size-lint` / `kit-icon-lint` / `kit-imports` → clean
- `git diff --check` → clean

## UNCOVERED / risks (honest)

- **ComponentsPreview catalog + renderer** for the 14 board Weights is owned by the preview lane (`web/kit/preview/**`); this lane delivers the manifest (`domainWeights`) and components only.
- **Browser-target geometry** (`board.web.test.tsx`, `board-embed.web.test.tsx`) runs under `--target web` in CI `web-extras`; this lane ran the TUI suites only.
- **Board transient inputs** (`weights/board/ui-state.ts`): drafts, queue cursor, project retry token, focus flag and overlay restore payloads are values, not rendered faces; each carries a reasoned `allow-weight-bare-signal` exemption (34).
- **Queue Filters controls**: the sheet's five Selects/archive/reset still call `applyBoardQuery` directly (same store path as the tabs); the primary tabs/chips/keyboard now dispatch `filter-state` through the queue machine. Manage-list archive and owner add/remove stay direct store writes.
- **Task dialogs**: per-kind form drafts remain transient signals; the open/submitting/submit-error/unavailable faces are machine states; `closeDialog` goes through the dialog machine's close event, `submit`/`submitted`/`failed`/`unavailable` go through the machine.
