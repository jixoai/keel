# Books / chrome domain Weight evidence (#717)

Branch `task/weights-books-cleanup` (rebased onto origin/main `8fddb2c8b`), base doctrine `38d57f63e` (merged PR #720 contract/lint).

> **Historical pre-cleanup snapshot (superseded).** The sections from "Weights" through "Gates"
> below (11 machines, 15/15 machine tests, 5/5 TUI, composition baseline 435, doctrine 585,
> i18n 2911, 12 Weights / 2 domains) come from the old branch `refactor/weights-books` at
> `72fdfd86f` (report codeCommit `36e01e98a`, base doctrine `38d57f63e`; provenance sources in
> `report.json` → `historicalSnapshot`). They are kept as history only. `38d57f63e` itself has
> no `web/src/weights/books/manifest.ts` and no books report. The **current** state is the
> "Cleanup lane" section (code commit `a39f52f21`, rebased onto `8fddb2c8b`).

## Historical pre-cleanup snapshot (`72fdfd86f`, old branch `refactor/weights-books`; base doctrine `38d57f63e`)

### Weights (11 machines, 12 registered incl. example)

> **Note (PR #740 misc lane, rebased onto `b34185218`, code commit `3ca91c41b`):** on top of PR #739's 26 books machines, this PR
> adds 10 books machines (`login`, `action-outcome`, `panel`, `notice-feed`,
> `confirm-question`, `plugin-view`, `plugin-builtin`, `sandbox-tree`,
> `sandbox-detail`, `sandbox-grants`), giving the books domain **36 machines /
> 36 registered books weights** and the whole registry **110 weights across 6
> domains** (board 14 + books 36 + example 1 + settings 18 + workspace-chat 24
> + workspace-nav 17). PR #739's cleanup lane owns the remaining books-page
> machines and its own counts; see `evidence/misc/report.{json,md}` for this
> lane's full list and tests.


`web/src/weights/books/manifest.ts` exports `domainWeights` (plus default `{ domain, weights }`):
`books.chrome`, `books.identity`, `books.bots`, `books.teams`, `books.records`,
`books.run`, `books.plugins`, `books.command-palette`, `books.system-bar`,
`books.dialog`, `books.auth-gate` — each is a pure `./<name>.machine.ts`
(type-only imports, `machine` export) mapping every machine state onto a
solid-glass `PreviewStateId`.

### Weight components (base snapshot)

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

### Tests (base snapshot)

- `src/weights/books/machines.test.ts` — 15 table-driven cases: 15 passed.
- `src/weights/books/weights.tui.test.tsx` — 5 TUI cases: 5 passed.
- Targeted screens: system-bar 2/2, auth-gate 4/4, plugins-403 2/2,
  command-palette-states 2/2, work-navigation delete cases 2/2,
  bots-teams `detail-permission` 1/1.

### Gates (base snapshot)

- `cd web && nsh check` → No type errors.
- `node scripts/i18n-lint.mjs --web web` → violations 2911, baseline 2911, fresh 0, resolved 0.
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations, baseline 435, 91 files, 12 Weight registered.
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 new violations, baseline 585.
- `kit-size-lint` / `kit-icon-lint` / `kit-imports` → clean.
- `gen-weight-registry.mjs --check` → up to date (2 domains: books, example).
- `git diff --check` → clean.

## Cleanup lane — remaining books pages → Weight machines (#717 cleanup)

- Base commit: `8fddb2c8b308ae33f15669a16f151004079eaec5` (origin/main; PR #733 ComponentsPreview Weight state panel on top of board decomposition `779a9bb49`)
- Branch: `task/weights-books-cleanup`
- Code commit: `a39f52f219c09f67797b2ed0560676f312738aa7` (round-3 nits on top of `5caa80383`, which is review round-2 code `0fef7515d` rebased onto `8fddb2c8b`; original round-2 code `0fef7515d` → rebased `5caa80383` → round-3 `a39f52f21`)
- Rebase onto `8fddb2c8b`: conflicts in `web/src/screens/books/bots.tsx` and `run.tsx` resolved by keeping the 4-line compatibility shims and porting main's #733 preview/test seams (`selectBotSection`, `selectBotSectionForBot` into `weights/books/bots.tsx` using `botSection`/`lastBotId`; `setRunTaskPanelOpen` into `weights/books/run.tsx` using `taskPanelOpen`/`taskPanelSheetOpen`); shims re-export them (`export *`). #733 preview page imports from `screens/books/*` shims stay reachable; `pages-matrix-preview` + `pages-new-preview` + `preview-pages` 38/38 pass; `gen-weight-renderers --check` up to date.

### What moved

- 13 books component modules moved from `web/src/screens/books/` to `web/src/weights/books/`
  (`accounts.tsx`, `bots.tsx`, `groups.tsx`, `teams.tsx`, `run.tsx`, `records.tsx`,
  `common.tsx`, `shell.tsx`, `management.ts`, `nav-model.ts`, `bot-mark.tsx`,
  `persona-editor.tsx`, `task-panel.tsx`); compatibility re-export shims stay at the
  screens path so every consumer import path is unchanged.
- `nav-state.ts` and `plugin-top-panels.tsx` are thin shims over `weights/books/`.
- New pure machines (15) + manifest entries (`books.*` 11 → 26; registry 80 → 95 Weights):
  - `books.sheet` (closed/open overlays)
  - `books.toggle` (off/on: disclosure/copied flags)
  - `books.action` (idle/busy/error async action face; `reject` event for pre-flight refusals)
  - `books.notice` (hidden/success/danger result notice)
  - `books.form-dialog` (closed/open/busy/error/done form-dialog lifecycle — account create,
    reset password, bot create; drafts/error text/result payload are controller inputs gated
    by the machine state)
  - `books.checks` (empty/none/partial/all high-risk confirmation checklist gate)
  - `books.fold` (collapsed/expanded permission-group domain fold)
  - `books.accounts-section`, `books.bots-section`, `books.teams-section`, `books.inspector-tab`
    (tab/section selection machines + `createSelection` store; out-of-union `select` returns
    `{ state, error: "invalid-selection" }`)
  - `books.records-filter` (phone filter sheet closed/kind/result)
  - `books.nav-pref` (primary nav collapsed pref + restored gate)
  - `books.live-badge` (live/degraded/offline badge; `live-badge-weight.tsx` component wired
    into `common.tsx` `LiveBadge` and used by `system-bar.tsx` / `settings.tsx`)
  - `books.plugin-top-band` (empty/panels/slot; `plugin-top-panels-state.ts` controller)
- Transient inputs only in `web/src/weights/books/ui-state.ts` (`createCell`): one narrowed,
  reasoned `ui-composition: allow-weight-bare-signal` inline exemption for input data only
  (form drafts, query text, error message strings, dialog payload records, result payloads,
  keyboard cursor). Visible faces are machine states; payloads are read through state gates
  (`createKeyed` returns null while the sheet is closed, `createAction.errorText()` returns
  null unless the machine is `error`, `createFormDialog.result()` returns null unless `done`).
  No signals in `data/` or screens.
- `weights/books/runtime.ts` (`createDerivedWeightController`, `createSelection`, `createToggle`,
  `createSheet`, `createKeyed`, `createKeyedTarget`, `createAction`, `createActionTarget`,
  `createNotice`, `createFormDialog`, `createChecks`, `createFoldRegistry`, `createCell`
  re-export), `page-surface.ts` (domain-local copy, same 7 lines as screens),
  `plugin-top-panels-state.ts`.
- Production wiring of the new stores: `books.action` busy/error via `createAction` in bots
  avatar save (begin/reject/succeed/fail) and groups create/copy, and `createActionTarget` in
  accounts add-group / groups add-member (busy target id + error text); `books.form-dialog` in account create, reset password, bot create; `books.checks` in
  the three ledger sheets (required keys synced in an effect, not render body); `books.fold`
  in the group matrix (undecided keys follow the caller's granted-based default, toggles are
  machine-recorded); `books.notice` in records export and groups saved notice; `books.live-badge`
  via `LiveBadgeWeight`.

### Baselines (only own entries)

- `scripts/ui-composition-baseline.json`: **360 → 256** (only the 104 books entries removed,
  +0 added; the 72 resolved entries belonging to other lanes left untouched).
  Removed: 101 `bare-signal` (accounts 31, bots 26, groups 17, run 8, teams 13, records 3,
  nav-state 2, plugin-top-panels 1, common 0) + 3 `scattered-atoms` (accounts, common, groups);
  48 exemptions (47 pre-existing + 1 books `ui-state` cell). Metadata refreshed:
  `generatedAt` 2026-12-30, `scannedFiles` 250 after rebase (entries/counts unchanged).
- `scripts/ui-doctrine-baseline.json`: **570 → 570 parity** (80 books entries path-swapped
  `screens/books → weights/books`; 0 non-books changed; allowlist `run.tsx` DAG `ink()` repointed).
  Metadata refreshed: `generatedAt` 2026-12-30, `scannedFiles` 461 after rebase (entries/counts unchanged).
  Parity note: `weights/books/page-surface.ts` is a domain-local copy of `screens/page-surface.ts`
  (a Weight may not import screens), so doctrine exemptions are 12 now vs 11 at base; the copy
  carries the same reasoned `allow-no-decorative-gradient` marker.
- `scripts/i18n-baseline.json`: **2881 → 2881 parity** (+295/−295 path-move only, identical
  text set; `i18n-lint.test.mjs` 35/35).
- `scripts/table-columns.mjs` + `scripts/ui-doctrine-lint.mjs` allowlist repointed to
  `weights/books` gate metadata.
- Kit gates extended to scan `web/src/weights/**`: `scripts/kit-imports.mjs` (added
  `scanWeights`), `scripts/kit-size-lint.mjs` (`surfaces` + `scanRounded` roots),
  `scripts/kit-icon-lint.mjs` (`surfaces`), `scripts/ui-alignment.mjs` (`scanWeb`); all clean
  with the weights surface included, and each self-test still passes.

### Tests (targeted)

- `nsh test --target tui src/weights/books/machines.test.ts` → **19 passed, 0 failed**
  (+3 machines in manifest↔state mapping / state×event matrix; out-of-union `select` rejection
  with `invalid-selection` for accounts/bots/teams/inspector; form-dialog/checks/fold coverage;
  section/tab/filter/nav-pref reachability; live badge + plugin top band fact tables; action
  `reject` event in the matrix + idle/error → error and busy → `{state:busy, error:"busy"}`).
- `nsh test --target tui src/weights/books/weights.tui.test.tsx` → **6 passed, 0 failed**
  (LiveBadge live/degraded/offline harness case).
- `nsh test --target tui src/screens/books/books.tui.test.tsx` → **39 passed, 0 failed**.
- `nsh test --target tui src/screens/books/bots-teams.tui.test.tsx` → **41 passed, 0 failed**.
- `nsh test --target tui src/screens/books/run-subagent.tui.test.tsx src/screens/books/task-panel.tui.test.tsx src/screens/books/i18n-english.tui.test.tsx` → **28 passed, 0 failed**.
- `nsh test --target tui src/screens/books/groups-ledger.web.test.tsx src/screens/books/teams.web.test.tsx src/screens/books/table-geometry.tui.test.tsx src/screens/books/plugin-top-panels.test.tsx` → **6 passed, 0 failed** (listed explicitly; nsh does not expand braces).
- `nsh test --target tui src/screens/books/nav-model.test.ts` → **7 passed, 0 failed**.
- `nsh test --target tui src/screens/books/management.test.ts` → **1 passed, 0 failed**.
- `nsh test --target tui src/screens/app-shell-s2a.tui.test.tsx src/ui/kit/layout/materials.test.ts` → **26 passed, 0 failed**.
- `nsh test --target tui kit/preview/pages-matrix-preview.test.tsx kit/preview/pages-new-preview.test.tsx kit/preview/preview-pages.test.ts` (main #733 preview) → **38 passed, 0 failed**.

### Gates (real outputs)

- `cd web && nsh check` → `✓ No type errors in .`
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules; 19 bad findings, 0 clean, ratchet negative case fails a new hit)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 256 条，扫描 250 文件 = 69 屏幕 + 181 Weight 文件；已注册 95 个 Weight；说明豁免 48 条）`
- `node scripts/ui-doctrine-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 570 条，扫描 461 文件；说明豁免 12 条）`
- `node scripts/i18n-lint.mjs --web web` → `violations 2881 (baseline 2881, fresh 0, resolved 0, structural 0)`, scanned 450 files; `scripts/i18n-baseline.json` `scannedFiles` refreshed 446 → 450 (entries/maxViolations 2881 unchanged)
- `node scripts/i18n-lint.test.mjs` → 35 passed, 0 failed
- `node scripts/ui-alignment.mjs --web web` → clean (`web/src/screens, web/src/weights and web/App.tsx`)
- `node scripts/kit-imports.mjs --web web` → clean (`web/src/screens, web/src/weights and web/App.tsx`)
- `node scripts/kit-size-lint.mjs --web web` → clean (`web/src/screens, web/src/weights and web/App.tsx`)
- `node scripts/kit-icon-lint.mjs --web web` → clean (`web/src/screens, web/src/weights and web/App.tsx`)
- `node scripts/table-columns.mjs --web web` → clean
- `node scripts/gen-weight-registry.mjs --check` → up to date (6 domains: board, books, example, settings, workspace-chat, workspace-nav)
- `node web/kit/gen-weight-renderers.mjs --check` → up to date (1 domain(s): example)
- `git diff --check 8fddb2c8b..HEAD` → clean (exit 0; EOF blank lines in `groups.tsx`/`task-panel.tsx` removed, trailing spaces in section machine comments fixed)

### Residuals (honest)

- `weights/books/ui-state.ts` `createCell` is the remaining controller-input signal seam,
  narrowed to transient input data (draft/query/error-message/dialog-payload/result-payload/
  cursor) with a reasoned `allow-weight-bare-signal` exemption; visible faces (open/busy/error/
  done/notice tone/checklist gate/fold/tab/live badge) are machine states in
  `weights/books/*.machine.ts`. Payload content is read only while the owning state says visible.
  `runtime.ts` also keeps the internal rejection-code signal in `createDerivedWeightController`
  (same seam as settings/board runtime). No component declares a `signal`.
- `createFoldRegistry`: an undecided domain fold follows the caller's granted-based default
  until the reader toggles it; the `books.fold` machine records the toggle and its synced
  initial. The undecided default is computed from draft data, not a machine state.
- `createAccountFixedKind` in `accounts.tsx` is a dead seam on this branch: `openCreateAccount(kind?)`
  is only called with no argument (all four call sites in accounts.tsx), so the cell stays `null`
  and `fixedKind` is always null; recorded honestly, not removed (the sprite-account entry that
  passed a fixed kind left with the bot chapter).
- Page-level face functions (`botsStateOf`/`teamsStateOf`/`recordsStateOf`/`runStateOf`/
  `identityStateOf`/`chromeStateOf`/`pluginsStateOf`/`commandPaletteStateOf`) remain pure
  helpers called from components, not yet wrapped in per-page Weight components with
  controllers; sub-components are not each registered as separate Weights.
- ComponentsPreview catalog/renderer registration remains the preview lane's PR.
- Doctrine/i18n baselines are parity-only (path-move); the only exemption addition is the
  domain-local page-surface copy (12 vs 11) due to `weights-reverse-import`. No non-books
  entries changed.
- Stale IA/kit citations repointed: `scripts/keel-shell-nav-material-evidence.mjs` (shell/
  nav-model/nav-state → `weights/books/`), `web/kit/preview/shadcn-nsh-coverage.md`
  (groups:745, records:610, persona-editor:83, task-panel:257), `design/UI-V3.md` (paths →
  `weights/books/`, audit-time line numbers annotated with commit `f72f4caa`).
- Rebase onto `8fddb2c8b` (#733): conflicts in `screens/books/{bots,run}.tsx` resolved by keeping the shims and porting main's preview/test seams into `weights/books/{bots,run}.tsx`; #733 preview page tests 38/38. `command-palette.tsx`/`plugins.tsx` preview seams untouched (owned by #740).
- `books.action`: `createAction` drives bots avatar save (`begin`/`reject`/`succeed`/`fail`) and
  groups create/copy; `createActionTarget` drives accounts add-group and groups add-member
  (bots.tsx uses `createAction` only); `books.plugin-top-band`
  has its controller wired via `plugin-top-panels-state.ts`, while the `LiveBadgeWeight`
  component is wired in `common.tsx` (used by `system-bar.tsx` and `settings.tsx`).
