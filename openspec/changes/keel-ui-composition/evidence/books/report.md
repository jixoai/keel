# Books / chrome domain Weight evidence (#717)

Branch `refactor/weights-books`, base doctrine `0302fa6d6` (PR #720 contract/lint).

## Weights (11 machines, 12 registered incl. example)

`web/src/weights/books/manifest.ts` exports `domainWeights` (plus default `{ domain, weights }`):
`books.chrome`, `books.identity`, `books.bots`, `books.teams`, `books.records`,
`books.run`, `books.plugins`, `books.command-palette`, `books.system-bar`,
`books.dialog`, `books.auth-gate` — each is a pure `./<name>.machine.ts`
(type-only imports, `machine` export) mapping every machine state onto a
solid-glass `PreviewStateId`.

## Weight components

- `native-admin-gate.tsx` — NativeAdminGateWeight (auth-gate machine, `retry` → `reconnect` effect port); wired into `screens/auth-gate.tsx`.
- `connection-notice.tsx` — ConnectionNoticeWeight + pure `connectionNoticeOf`; wired into `screens/app-chrome.tsx`; `system-bar.tsx` `systemBarConnectionNotice` delegates to the same state function.
- `confirm-dialog.tsx` — ConfirmDialogWeight (dialog machine); wired into `screens/delete-dialog.tsx`.
- Screen page states now derived via the pure machines: `books/chapters.tsx` (chrome),
  `books/identity.tsx` (identity), `books/bots.tsx` (bots), `books/teams.tsx` (teams),
  `books/records.tsx` (records), `books/run.tsx` (run), `plugins.tsx` (plugins),
  `command-palette.tsx` (command-palette).

## Tests

- `src/weights/books/machines.test.ts` — 14 table-driven cases (every `(state,event)` path,
  refused codes, manifest↔machine mapping, negative control): 14 passed.
- `src/weights/books/weights.tui.test.tsx` — 4 TUI state cases (negative control,
  NativeAdminGate 3 states, ConnectionNotice 4 states, ConfirmDialog 4 states): 4 passed.

Existing domain tests: 90 run, 88 passed. Two pre-existing failures also fail on
the untouched baseline (confirmed by `git checkout` spot-check):
- `books.tui.test.tsx` › 记录——默认打开首条… (`›` cursor marker)
- `bots-teams.tui.test.tsx` › 新建 Bot 提交中… (`你是忙态精灵。不应写入`)

## Gates

- `cd web && nsh check` → No type errors.
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations, baseline 435, 91 files, 12 Weight registered.
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 new violations, baseline 585.
- `kit-size-lint` / `kit-icon-lint` / `kit-imports` → clean.
- `gen-weight-registry.mjs --check` → up to date (2 domains: books, example).
- `git diff --check` → clean.
