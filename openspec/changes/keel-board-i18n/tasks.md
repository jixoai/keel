# Tasks: keel-board-i18n

## 1. Locale catalogue

- [x] 1.1 Add the `board.*` namespace to `web/locales/en.json` and
      `web/locales/zh-CN.json` (state/query/lease/deadline/age/needs/actor,
      labels/platforms/refs, provider errors, watcher actions, moves, notices,
      failure pages, queue, task, sync, automation, new task, channel and
      permission copy). Key sets are identical in both files.
- [x] 1.2 `web/src/data/board.ts`: import `t`; state-tab/state labels, filter
      summary, lease/deadline/age, needs, actor/label/platform/ref presentation,
      provider-error copy, watcher actions and moves read the namespace.
      Static label records become key maps/functions so a locale switch
      re-renders.
- [x] 1.3 `web/src/data/board.ts`: mutation notices, store failure fallbacks,
      `boardFailureOf`/`boardFailureCopy` and the channel switcher use the
      namespace.
- [x] 1.4 Replace every rendered Chinese literal in
      `page.tsx`, `queue.tsx`, `task.tsx`, `sync.tsx`, `automation.tsx`
      (including accessible labels, placeholders and empty/error copy).
- [x] 1.5 `permission.tsx`: a board `BoardPermission` wrapper passes localized
      title/description/request/back/copy/technical labels into the shared
      `PagePermission`.
- [x] 1.6 `books/common.tsx`: optional `requestLabel`/`retry*` props on
      `PageError`, and optional `title`/`description`/`request`/`backLabel`/
      `copyLabel`/`technicalDetail`/`accountName`/`buttonSize` on
      `PagePermission` and `buttonSize` on `PageEmpty`. Defaults keep the
      legacy Chinese face for non-board screens.
- [x] 1.7 No runtime fallback to hardcoded Chinese: nsh renders
      `<locale>.<key>` for a missing key; the i18n suite pins it.

## 2. Sizing roles

- [x] 2.1 Board form controls (Select/Input) pass `size="field"` and keep
      `fieldHeightProp()` for the 44px phone floor.
- [x] 2.2 Standard buttons (header actions, filter archive/open/reset/done,
      new-task/channel/rename/owner footers, task actions, reply send, dialog
      actions, empty-state actions) use `field` (34).
- [x] 2.3 View tabs and state tabs use the 38px `rowHeight.line`; state tabs
      keep the 44px touch floor on a phone.
- [x] 2.4 Dense inline actions (channel manage rows, owner remove/add, sync
      entry/dead-letter/failure retries, watcher/schedule row actions, load
      more, clear filters, queue task back/retry, shortcut icon) use `default`
      (28) and still pass `touchStyle()`.
- [x] 2.5 `AlertDialog` accepts an optional `size` (default unchanged); board
      release/reopen/schedule-cancel confirmations pass `field`.

## 3. Tests

- [x] 3.1 Pin `zh-CN` in `board.tui.test.tsx`, `board.web.test.tsx` and
      `data/board.test.ts` before the app/engine mounts; `afterEach` restores
      `null`.
- [x] 3.2 New `board.i18n.test.tsx`: English queue/task/new-task/sync/
      automation render no Chinese after removing fixture user data; `zh-CN`
      keeps the shipped copy; a missing key renders
      `en.board.missing.key`/`zh-CN.board.missing.key`.
- [x] 3.3 `board.web.test.tsx`: geometry at 1440 (34 action/field, 38 tab,
      28 dense) and 390 (all sampled controls ≥44).
- [x] 3.4 Re-run the board data suite, the board TUI suite and the board web
      suite.

## 4. Evidence and gates

- [x] 4.1 1440 + 390 screenshots of queue/new task/sync/automation in zh and en,
      with `getBoundingClientRect` geometry in the report.
- [x] 4.2 HTML evidence report, UNCOVERED=0.
- [x] 4.3 `nsh check`, board tests, `kit-size-lint`/`kit-icon-lint`/imports/
      `ui-alignment`, `openspec validate keel-board-i18n --strict`, citations.
- [x] 4.4 Commit and push; open the PR with file:line and command evidence.
