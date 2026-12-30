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

## Cleanup lane — remaining books pages → Weight machines (#717 cleanup)

- Base commit: `779a9bb498caa866ec9df1a4af8e2eb5ac3d7434` (board domain Weight decomposition on main)
- Branch: `task/weights-books-cleanup`
- Code commit: `32165febe347db226fcaf0860eeb49018f24b0ad`

### What moved

- 13 books component modules moved from `web/src/screens/books/` to `web/src/weights/books/`
  (`accounts.tsx`, `bots.tsx`, `groups.tsx`, `teams.tsx`, `run.tsx`, `records.tsx`,
  `common.tsx`, `shell.tsx`, `management.ts`, `nav-model.ts`, `bot-mark.tsx`,
  `persona-editor.tsx`, `task-panel.tsx`); compatibility re-export shims stay at the
  screens path so every consumer import path is unchanged.
- `nav-state.ts` and `plugin-top-panels.tsx` are thin shims over `weights/books/`.
- New pure machines (12) + manifest entries (`books.*` 11 → 23; registry 80 → 92 Weights):
  - `books.sheet` (closed/open overlays: stop/rerun/inspector/graph/task-panel/dialog sheets/tags,
    create/add-group/archive/issue/rebind/member/create-group/ledger/team dialogs)
  - `books.toggle` (off/on: show-all disclosure, copied, busy)
  - `books.action` (idle/busy/error async action face)
  - `books.notice` (hidden/success/danger result notice)
  - `books.accounts-section`, `books.bots-section`, `books.teams-section`, `books.inspector-tab`
    (tab/section selection machines + `createSelection` store)
  - `books.records-filter` (phone filter sheet closed/kind/result)
  - `books.nav-pref` (primary nav collapsed pref + restored gate)
  - `books.live-badge` (live/degraded/offline badge; `live-badge-weight.tsx` component)
  - `books.plugin-top-band` (empty/panels/slot; `plugin-top-panels-state.ts` controller)
- Transient inputs only in `web/src/weights/books/ui-state.ts` (`createCell`) with a reasoned
  `ui-composition: allow-weight-bare-signal` inline exemption — no signals in `data/` or screens.
- `weights/books/runtime.ts` (`createDerivedWeightController`, `createSelection`, `createToggle`,
  `createSheet`, `createKeyed`, `createBusy`, `createBusyTarget`, `createNotice`, `createCell`),
  `page-surface.ts` (domain-local copy, same 7 lines as screens), `plugin-top-panels-state.ts`.

### Baselines (only own entries)

- `scripts/ui-composition-baseline.json`: **360 → 256** (only the 104 books entries removed,
  +0 added; the 72 resolved entries belonging to other lanes left untouched).
  Books findings: accounts 32, bots 26, groups 18, teams 13, run 8, records 3, nav-state 2,
  plugin-top-panels 1, common 1 → 0; 48 exemptions (47 pre-existing + 1 books ui-state cell).
- `scripts/ui-doctrine-baseline.json`: **570 → 570 parity** (80 books entries path-swapped
  `screens/books → weights/books`; 0 non-books changed; allowlist `run.tsx` DAG `ink()` repointed).
- `scripts/i18n-baseline.json`: **2881 → 2881 parity** (+295/−295 path-move only, identical
  text set; `i18n-lint.test.mjs` 35/35).
- `scripts/table-columns.mjs` + `scripts/ui-doctrine-lint.mjs` allowlist repointed to
  `weights/books` gate metadata.

### Tests (targeted)

- `nsh test --target tui src/weights/books/machines.test.ts` → **18 passed, 0 failed**
  (+3 cases: sheet/toggle/action/notice, section/tab/filter/nav-pref reachability + rejections,
  live badge / plugin top band fact tables; total state×event matrix extended with new machines).
- `nsh test --target tui src/weights/books/weights.tui.test.tsx` → **6 passed, 0 failed**
  (new LiveBadge live/degraded/offline harness case).
- `nsh test --target tui src/screens/books/books.tui.test.tsx` → **39 passed, 0 failed**.
- `nsh test --target tui src/screens/books/bots-teams.tui.test.tsx` → **41 passed, 0 failed**.
- `nsh test --target tui src/screens/books/run-subagent.tui.test.tsx src/screens/books/task-panel.tui.test.tsx src/screens/books/i18n-english.tui.test.tsx` → **28 passed, 0 failed**.
- `nsh test --target tui src/screens/books/{groups-ledger.web,teams.web,table-geometry.tui,plugin-top-panels}.test.*` → **6 passed, 0 failed**.
- `nsh test --target tui src/screens/books/{nav-model,management}.test.ts` → **9 passed, 0 failed**.
- `nsh test --target tui src/screens/app-shell-s2a.tui.test.tsx src/ui/kit/layout/materials.test.ts` → **26 passed, 0 failed**.

### Gates (real outputs)

- `cd web && nsh check` → `✓ No type errors in .`
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 256 条，扫描 246 文件 = 69 屏幕 + 177 Weight 文件；已注册 92 个 Weight；说明豁免 48 条）`
- `node scripts/ui-doctrine-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条，扫描 454 文件；说明豁免 12 条）`
- `node scripts/i18n-lint.mjs --web web` → `violations 2881 (baseline 2881, fresh 0, resolved 0, structural 0)`
- `node scripts/i18n-lint.test.mjs` → 35 passed, 0 failed
- `node scripts/ui-alignment.mjs --web web` → clean
- `node scripts/kit-imports.mjs --web web` / `kit-size-lint` / `kit-icon-lint` → clean
- `node scripts/table-columns.mjs --web web` → clean
- `node scripts/gen-weight-registry.mjs --check` → up to date (6 domains: board, books, example, settings, workspace-chat, workspace-nav)
- `git diff --check` → clean

### Residuals (honest)

- `weights/books/ui-state.ts` `createCell` is the remaining controller-input signal seam
  (drafts/cursors); every visible face derives from a machine state. Inline exemption documented.
- The big books screens moved verbatim; their page faces still use the pre-existing pure state
  functions (`botsStateOf`/`teamsStateOf`/`recordsStateOf`/`runStateOf` and panels) while all
  dialog/tab/toggle/notice/selection/action state is now machine-backed through `runtime.ts`
  stores. Full per-subcomponent Weight extraction (e.g. each dialog as its own registered Weight)
  was not done in this cleanup lane; the composition-lint budget for books is zero.
- ComponentsPreview catalog/renderer registration remains the preview lane's PR.
