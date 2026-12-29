# Board domain Weight decomposition — evidence (#717)

- Branch: `refactor/weights-board`
- Base commit: `38d57f63e` (PR #720 doctrine contract + #714/#716 merged)
- Domain: `board` (13 Weights / 13 pure machines / 126 states)

## Delivered

- **Pure machines** `web/src/weights/board/{page,live,queue,task,composer,task-card,sync,automation,new-task,dialog,channel,fold,embed}.machine.ts`
  (`import type` only; enumerable `states`, `initial`, total deterministic `transition` with explicit
  rejection codes and pure `WeightEffect` lists driven through an injected port).
- **Weight components** `web/src/weights/board/{queue,task,sync,automation,surface,permission}-weight.tsx`
  built only from kit atoms / child Weights / domain atoms (`atoms.tsx`, `faces.tsx`) and driven through
  `createDerivedWeightController` (`runtime.ts`); `createLocalSignal` lives only in the exempt
  `runtime.ts` and is used for layout/focus values (view ref, root focus self-state) — no machine state.
  The embed view `web/src/embed/board-view.tsx` consumes `embed.machine` the same way.
- **Manifest** `web/src/weights/board/manifest.ts` — `domainWeights: WeightMeta[]` (13 entries, every
  machine state mapped to one solid-glass `PreviewStateId`); `web/src/weights/registry.generated.ts`
  regenerated (2 domains: board, example).
- **Single owner of board UI signals** `web/src/data/board-ui-state.ts` (dialog/sheet/cursor/draft/focus);
  `web/src/screens/board/state.ts` is a compatibility re-export. The six board screen files
  (`queue`, `task`, `sync`, `automation`, `surface`, `permission`) are compatibility re-exports of the
  Weight components; routes/testIDs/permission faces are unchanged.
- **Tests**
  - `web/src/weights/board/machines.test.ts` — table-driven coverage of every manifest state for all
    13 machines, reject/denied paths, `foldWeight`, meta↔machine state mapping, completeness check.
  - `web/src/weights/board/manifest.test.ts` — unique ids, one entry per machine, exact state mapping,
    negative controls (forged state unmapped, truncated meta reports missing states).
  - `web/src/weights/board/weights.tui.test.tsx` — real board harness fixtures drive each Weight's derived
    state (queue loading/empty/error/filtered; page permission/disabled/not-found/migrate/sync-*/automation-*;
    sync loading/error/disabled/empty/ready; automation loading/error/empty/revoked; task page loading/error/
    ready-two-pane; task card ready), plus a forged-state negative control that must fail.
- **Existing tests kept green** (see gates).

## Gates (real output)

- `cd web && nsh check` → `✓ No type errors in .`
- `nsh test --target tui src/weights/board/{machines,manifest}.test.ts src/weights/board/weights.tui.test.tsx` → 24 passed, 0 failed (with the board TUI suite below: 76 passed)
- `nsh test --target tui src/screens/board/board.tui.test.tsx` → 49 passed, 0 failed
- `nsh test --target tui src/screens/board/filter-close.test.ts src/screens/board/runtime.test.ts` → 9 passed, 0 failed
- `nsh test --target tui src/embed/board-view.tui.test.tsx src/embed/board-view.store.test.tsx src/embed/board-view.smoke.tui.test.tsx src/embed/board-runtime.test.ts src/screens/board/board.i18n.test.tsx` → 77 passed, 0 failed
- `node scripts/ui-composition-lint.mjs --self-test` → PASS (11 rules)
- `node scripts/ui-composition-lint.mjs --web web` → `0 新增违例（基线 377 条，扫描 99 文件 = 69 屏幕 + 30 Weight 文件；已注册 14 个 Weight；说明豁免 0 条）`; baseline tightened 435→377 (removed 58 board screen entries)
- `node scripts/gen-weight-registry.mjs --check` → `up to date (2 domain(s): board, example)`
- `node scripts/ui-doctrine-lint.mjs --web web` → `0 新增违例（基线 579 条，扫描 303 文件）`; board baseline entries removed 585→579 (6 board `no-middot-separator` entries resolved in the Weight move; board joins restructured to layout rows)
- `node scripts/i18n-lint.mjs --web web` → `violations 2911 (baseline 2911, fresh 0, resolved 0, structural 0)`
- `node scripts/ui-alignment.mjs --web web` → clean
- `node scripts/kit-size-lint.mjs --web web` / `kit-icon-lint` / `kit-imports` → clean
- `git diff --check` → clean

## UNCOVERED / risks (honest)

- **ComponentsPreview catalog + renderer** for the 13 board Weights is owned by the preview lane
  (`web/kit/preview/**`); this lane delivers the manifest (`domainWeights`) and components only.
- **Browser-target geometry** (`board.web.test.tsx`, `board-embed.web.test.tsx`) runs under `--target web`
  in CI `web-extras`; this lane ran them only under TUI (tests return early without a browser viewport by design).
  `board.tui.test.tsx` (49) is the TUI layout smoke and same-share geometry gate and passed.
- **Board UI signals outside machines**: `web/src/data/board-ui-state.ts` still owns 49 module-level
  input/lifecycle signals (dialog kind, sheet open flags, reply draft, queue cursor, channel drafts,
  automation sheet drafts). The Weight machines derive the visible *faces* from them (dialog, channel,
  new-task, fold etc.) and handle their transitions, but the typed text / cursor values themselves are
  transient input, not enumerated machine states. `board.channel` covers sheet open/busy/error faces;
  manage-list row actions and owner pickers stay on the shared signals.
- **Task dialogs**: `TaskDialogs` derives its open/closed/submitting/error face from `board.dialog`, but
  per-kind form drafts (complete result, fail reason, block reason, needs picker…) remain on
  `board-ui-state`; `NeedsDialog`/`ShortcutHelp` still read `boardDialog()` directly.
- **`board.composer`** derives disabled/idle/typing/sending/error/stale and dispatches `type`/`send`/
  `sent`/`failed`; the draft string itself is the shared input signal.
