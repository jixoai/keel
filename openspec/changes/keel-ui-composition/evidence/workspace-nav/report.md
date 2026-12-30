# workspace-nav Weight decomposition — evidence (#717)

- Branch: `task/weights-misc-cleanup` (PR #740 misc lane; supersedes the base `refactor/weights-workspace-nav` snapshot below which described 12 machines on base `c9b6e552a`)
- Base commit: `b34185218218e5424b60db30aad902113bcda926` (origin/main, #739 books merged; rebased)
- Code commit: `3ca91c41b82e91550fe92e8e79cfdd033c7b4624`
- Domain: `web/src/weights/workspace-nav/` (17 pure machines — the 12 base machines + misc lane `app-shell`, `single-screen`, `side-pane`, `toasts`, `workspace-widths`; manifest, facts-driven kit faces, fixtures, domain runtime seam) + 5 base screens + `workspace-columns.tsx` / `App.tsx` shell consumers.
- Generated: 2026-12-30

> The "Delivered" section below is the base-snapshot description of the 12
> original workspace-nav machines (kept as history); the current lane's face
> coverage is in `evidence/misc/report.{json,md}` (all 17 weights in the
> harness/FACE_PREFIX gate).

## Delivered (review fixes)

- **Controllers are the render authority**: every screen branch reads `controller.state()`; controllers are derived from live facts through `createDerivedWeightController` (`web/src/weights/workspace-nav/runtime.ts`, sanctioned domain seam). All `untracked(() => dispatch facts)` effects and duplicate `*StateOf()` calls are gone from screens.
- **Mutations dispatch events with real ports**: mode select/query/search/clear-search/sandbox open-close (work-navigation); roster toggle/expand/load-more/teams-slow grace (roster); project-create open/close/submit/invalid/failed/success/reset-draft/open-sheet/close-sheet (project-create); row hover/focus/menu (row-interaction, per row key); project-group toggle/located (project-bot-group); columns width-sidebar/width-side-pane persistence; session-list query/search/clear-search/refresh; session-source select; draft abandon-open/cancel/confirm; status-pane session-activated/plugins-retry/refresh-deliverables/preview-open/close.
- **Faces compose in production**: `WorkNavigationFace`, `WorkModeFace`, `RosterFace`, `RosterEntryFace`, `ProjectCreateFace`, `ProjectBotGroupFace` (work-navigation), `WorkDraftPanelFace` (work-draft-panel), `SessionListFace` + `SessionSourceFace` (session-list), `SessionStatusPaneFace` (session-status-pane), `WorkspaceColumnsFace` (workspace-columns), `RowInteractionFace` (session-list/work-navigation). Faces take facts only; no `state?:` prop bypass anywhere.
- **Harness/tests drive facts, not state**: `weights.harness.tsx` passes `fixtures.ts` facts; `weights.tui.test.tsx` asserts machine-derived `*-face-<machineState>` markers for every declared state of all 17 Weights (12 base + 5 misc-lane) and checks a forged sibling-state marker is absent; negative control proves a forged marker fails `waitFor`.
- **Machine semantics fixed**: `rosterStateOf` puts `empty` before team-index degradation (count 0 → empty even with unreadable/failed/slow teams; tests both orders); `abandon-cancel` returns the pre-dialog state (`resume`, default `open`, never `created-retry`); `session-status-pane` emits `load-plugins`/`ensure-deliverables` only on `session-activated` (facts sync emits no effects — no refetch loop); `workspace-columns` claims no pane-toggle/pane-close event (the intent is the shell's prop); dead events removed across machines.
- **View seam**: moved from `web/src/data/work-navigation-view.ts` → `web/src/weights/workspace-nav/runtime.ts` (runtime.ts is the sanctioned seam; no hiding in data/); four dead duplicate width signals deleted.
- **SessionList denied detection** uses the capability gate (`permissionsLoaded() && !can("session.read")`), not a message regex.
- **CI fix (PR #727)**: `ensure-data` only kicks an unresolved read (`!loading && error === null`), so a failed initial Projects/sessions read stays on its error face until the reader presses retry; App.tui "Projects fixture navigation failure retries successfully" passes.
- **Review P2/P3 fixes**: one debounced search path (shared by query event + mode effect; sessions mode + searchAvailable guard); per-mount row/group controllers and draft abandon flag (no per-key Map leak, no module-level facts surviving unmount); `ProjectCreateFace` renders the host copy at the sheet (single `project-logo-unavailable`); `WorkDraftPanelFace` denied copy follows `denyReason`; session-list search timer cleanup; unused `rosterPhase`/aliases removed; work-mode test title + roster TUI empty assertions tightened; i18n baseline trimmed 13 entries (2894 → 2881).
- Manifest: `web/src/weights/workspace-nav/manifest.ts` `domainWeights` (17 entries, every state mapped to a PreviewStateId); registry up to date.

## Wired vs not (honest)

| Weight | Wired? | Notes |
|---|---|---|
| work-navigation | YES | derived state drives every phase branch; query/search/clear-search/sandbox events → port; face mounted |
| work-mode | YES | derived tab state; select → mode port (persist-mode/clear-selection/ensure-data) |
| roster | YES | derived phase (empty-first); toggle/expand/load-more/teams-slow → port; face renders error/empty/denied/team degradation |
| roster-entry | YES | derived per expanded group (permission/loading/error/empty/ready); face renders all rows |
| project-create | YES | derived phase drives Sheet open/submit; every mutation dispatches; port resets draft/sets error/toggles submitting |
| work-draft-panel | PARTIAL | derived phase + abandon open/cancel/confirm dispatch + port; composer submit lifecycle stays the store's |
| session-list | YES | derived phase drives faces; query/search/clear-search/refresh via dispatch+port; source select via dispatch+port; row hover/focus via per-row controller |
| session-source | YES | derived source from seam; select dispatch sets source through port; face marker mounted |
| session-status-pane | PARTIAL | derived phase for plugin/deliverables/preview branches; session-activated/plugins-retry/refresh-deliverables/preview open/close via dispatch+port; DeliverablesSection keeps its own rows/preview card body |
| workspace-columns | PARTIAL | derived layout phase drives single/split/split-with-side-pane; width commits dispatch persist-width; 4 per-instance measured-width signals remain (layout measurement, baseline-covered) |
| row-interaction | YES | per-row cached derived controller; hover/focus/menu events update seam facts through port; marker mounted per row |
| project-bot-group | YES | per-group cached derived controller; toggle/located dispatch updates seam facts through port; marker mounted per group |

## Gates (real output at code commit `d5fad0758`)

- `cd web && nsh check` → No type errors in .
- `nsh test --target tui App.tui.test.tsx` → 37 passed, 0 failed (including `Projects fixture navigation failure retries successfully`)
- `nsh test --target tui src/weights/workspace-nav/machines.test.ts src/weights/workspace-nav/weights.tui.test.tsx` → 26 passed, 0 failed (18 machines + 8 TUI)
- `nsh test --target tui src/screens/work-navigation.test.tsx src/screens/workspace-s2c.web.test.tsx` → 28 passed, 0 failed
- `nsh test --target tui src/screens/session-freeze.tui.test.tsx src/screens/share.tui.test.tsx` → 8 passed, 0 failed
- `node scripts/gen-weight-registry.mjs --check` → up to date (5 domains: books, example, settings, workspace-chat, workspace-nav)
- `node scripts/ui-composition-lint.mjs --web web` → 0 new violations (baseline 418; 72 resolved; 66 weights registered; 118 weight files)
- `node scripts/ui-doctrine-lint.mjs --web web` → 0 new violations (baseline 576; 2 resolved)
- `node scripts/i18n-lint.mjs --web web` → fresh 0, structural 0 (baseline 2881, tightened)
- `node scripts/ui-alignment.mjs --web web` → clean
- `git diff --check` → clean

## UNCOVERED / risks

- Status pane: deliverables denied/error/empty faces exist in the machine table and `SessionStatusPaneFace`, but the pane's TUI fixtures cover empty/plugins-loading/deliverables-loading only (no fresh per-state fixture for deliverables-denied/error/empty).
- `workspace-columns.tsx` keeps 4 per-instance layout signals (measured widths + restore flag) because layout measurement is per-mount; layout phase and width persistence are machine-derived.
- Baseline not tightened (`--update-baseline` skipped) to avoid cross-lane conflicts; note the 20 resolved entries for the merge lane.
- `weights/workspace-nav/runtime.ts` (sanctioned runtime seam) owns non-enumerable view values: expanded employee id, roster page limits, session-list query/source/refreshing, abandon flag, project-create submitting flag, sandbox target, row interaction facts, project group facts, teamsSlow grace flag.
- `tasks.md` 1.1 not ticked (shared cross-lane file).
