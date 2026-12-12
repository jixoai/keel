# Proposal: keel-board-i18n

## Why

Issue #191 (P1, track:ui), split from the #188 audit's item 2: the board's five
screens (`page`, `queue`, `task`, `sync`, `automation`) shipped roughly 400
Chinese literals and zero `t()` calls. Their only locale key was
`shell.chapter.board`. An English-locale user got a fully Chinese board, and a
missing translation had no defined behaviour because every string was the
fallback.

The same audit found the sizing *roles* drifted even though `kit-size-lint` was
clean (it rejects raw numbers, not a wrong size choice): header actions 24,
view tabs 24, state tabs 36, filter Selects 28, archive 24, new-task controls
28, footer buttons 28. The design contract is controls at the 34px field
height, a 38px tab line, and the 44px touch floor on a phone.

## What Changes

- **One board locale namespace.** `web/locales/{en,zh-CN}.json` gain `board.*`
  keys for state/query/lease/deadline/age/labels/platforms/refs/provider
  errors/moves/notices/failures plus the queue, task, sync, automation, new-task,
  channel and permission copy. The two catalogues have identical key sets.
- **Every board string goes through `t()`.** The five screens and `data/board.ts`
  (state labels, filter summaries, lease/deadline copy, provider-error copy,
  mutation notices and failure pages) call the namespace. Static label maps
  become functions so a locale switch re-renders. No Chinese literal remains in
  a rendered path; comments and user/server data are not UI copy.
- **Missing keys are visible, never a Chinese fallback.** nsh's runtime prints
  `<locale>.<key>` when no catalogue has a key; a test pins `en.board.missing.key`
  / `zh-CN.board.missing.key`. `zh-CN` keeps the shipped wording; `en` is new.
- **Role-based kit sizes.** Board controls map to kit tokens instead of mixing
  24/28/36:
  - standard actions, form fields and dialog/empty-state actions: `field` (34);
  - view tabs and state tabs: the 38px `rowHeight.line` tab line;
  - dense inline/icon actions: `default` (28);
  - every phone control passes the kit's `touchStyle()`/`touchHeightProp()` and
    clears 44px.
  `AlertDialog` gains an optional `size` prop (default unchanged) so a board
  confirmation can use `field`; `PageError`/`PageEmpty`/`PagePermission` gain an
  optional `buttonSize` with the legacy default preserved.
- **Behaviour and test IDs stay.** Channel switching, reconnect, new-task,
  filters, watchers/schedules, the five states and every test ID are unchanged.
  A locale-pinned test (`board.tui`, `board.web`) keeps asserting the Chinese
  copy; a new `board.i18n` suite asserts English paths contain no Chinese.

Out of scope (owned by #197): status-tab IA, quiet 403 header, Sheet
width/height, status colours, sync enable switch, sync/automation read-error
wording, row height and paper width.

## Impact

- Affected spec: `agent-board` (locale contract, sizing roles).
- Affected code: `web/locales/en.json`, `web/locales/zh-CN.json`,
  `web/src/data/board.ts`, `web/src/screens/board/{page,queue,task,sync,automation}.tsx`,
  new `web/src/screens/board/permission.tsx`, `web/src/screens/books/common.tsx`
  (optional localized props only), `web/src/ui/kit/components/alert-dialog.tsx`
  (optional `size`).
- Tests: `board.tui.test.tsx`/`board.web.test.tsx` pin `zh-CN`; new
  `board.i18n.test.tsx` covers en/zh/missing keys; `board.web.test.tsx` gains
  1440/390 geometry assertions.
- No wire format, storage, permission-key or route change.
