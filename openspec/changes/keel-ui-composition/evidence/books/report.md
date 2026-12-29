# Books / chrome domain Weight evidence (#717)

Branch `refactor/weights-books`, base doctrine `38d57f63e` (merged PR #720 contract/lint).

## Weights (11 machines, 12 registered incl. example)

`web/src/weights/books/manifest.ts` exports `domainWeights` (plus default `{ domain, weights }`):
`books.chrome`, `books.identity`, `books.bots`, `books.teams`, `books.records`,
`books.run`, `books.plugins`, `books.command-palette`, `books.system-bar`,
`books.dialog`, `books.auth-gate` — each is a pure `./<name>.machine.ts`
(type-only imports, `machine` export) mapping every machine state onto a
solid-glass `PreviewStateId`.

## Weight components

- `native-admin-gate.tsx` — NativeAdminGateWeight (auth-gate machine, initial
  `native-checking`, `retry` → `reconnect` effect port); wired into `screens/auth-gate.tsx`.
- `connection-notice.tsx` — ConnectionNoticeWeight renders only from
  `controller.state()` (facts synced in an effect; `connectionNoticeOf` is the
  same state function as a pure helper); wired into `screens/app-chrome.tsx`;
  `system-bar.tsx` `systemBarConnectionNotice` delegates to `connectionNoticeOf`.
- `confirm-dialog.tsx` — ConfirmDialogWeight renders distinct faces per state
  (open AlertDialog / busy spinner + `common.retrying` / failed Alert + retry
  label / closed); wired into `screens/delete-dialog.tsx`, and `DeleteDialog`
  is mounted at the app root (`web/App.tsx`), replacing the old inline
  `DeleteConfirm` AlertDialog (same `delete-session-dialog` testID/labels).
- Screen page states derived via the pure machines: `books/chapters.tsx` (chrome;
  `teamsAllowed` checked before `runId` so a denied account never mounts TeamRunPage),
  `books/identity.tsx` (identity), `books/bots.tsx` (bots), `books/teams.tsx` (teams),
  `books/records.tsx` (records), `books/run.tsx` (run), `plugins.tsx` (plugins;
  `loading` = no inventory/no error yet, `empty` = loaded zero rows),
  `command-palette.tsx` (command-palette).

## Tests

- `src/weights/books/machines.test.ts` — 15 table-driven cases: manifest↔state
  mapping, unknown-event rejection, a total state×event matrix over all 11
  machines, every fact table, dialog/palette/auth-gate transition paths, and a
  negative control: 15 passed.
- `src/weights/books/weights.tui.test.tsx` — 5 TUI cases (negative control,
  NativeAdminGate 3 states, ConnectionNotice 4 states, ConfirmDialog
  open/busy/failed/closed distinct faces, confirm-close path): 5 passed.
- Targeted screens: system-bar 2/2, auth-gate 4/4, plugins-403 2/2,
  command-palette-states 2/2, work-navigation delete cases 2/2,
  bots-teams `detail-permission` 1/1.

Two earlier headless failures (`books.tui.test.tsx` 记录 cursor marker and
`bots-teams.tui.test.tsx` 新建 Bot 提交中) are host-mode differences (headless
`platform.idiom` is not `terminal` / markdown editor), not product
regressions: under CI's `nsh test --target tui` both pass (spot-checked).

## Gates

- `cd web && nsh check` → No type errors.
- `node scripts/i18n-lint.mjs --web web` → violations 2911, baseline 2911, fresh 0, resolved 0.
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations, baseline 435, 91 files, 12 Weight registered.
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 new violations, baseline 585.
- `kit-size-lint` / `kit-icon-lint` / `kit-imports` → clean.
- `gen-weight-registry.mjs --check` → up to date (2 domains: books, example).
- `git diff --check` → clean.
