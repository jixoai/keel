# Tasks

- [x] Fix fold eligibility in `web/src/ui/kit/components/toolbar.tsx`: a
  `ToolbarItem` folds only when it provides a `menu` row; the `foldable`
  default follows `Boolean(menu)`, an explicit `true` without a menu still
  cannot fold, and a `fold="unit"` group with a non-foldable member stays
  whole.
- [x] Add the phone touch floor: `touchTargetStyle` on the overflow trigger
  and `ToolbarItem` box, `TouchTargetContext` so a `Button` / `Toggle` inside
  a tool grows to 44×44 itself, and a 44px trigger reserve in the folding
  budget (`PHONE_MAX_WIDTH = 768`, terminal excluded).
- [x] Add the demo tool without a `menu` (`标尺`, priority 0) to the Toolbar
  compose in `web/kit/kit-manifest.tsx`; record the #469 overlap check in
  `design.md` (no `preview-manifest.tsx` / `listbox.tsx` change).
- [x] Add focused TUI tests: `web/src/ui/kit/components/harness-toolbar-followup.tsx`
  and `toolbar-followup.test.tsx` (no-menu tool stays visible/pressable,
  `foldable={false}` stays, overflow menu complete and selectable, 390
  trigger/tool/control ≥44×44 and no horizontal overflow); verify the same
  test fails on the baseline (red path).
- [x] Create this OpenSpec change: proposal, design, tasks and the `ui-kit`
  spec deltas for folding eligibility and the 44px touch floor.
- [x] Run deterministic gates in the worktree and record exit codes:
  `cd web && nsh check` 0; `cd web/kit && nsh check && nsh test` 0
  (48/48); `cd web && nsh test src/ui/kit/components/toolbar-followup.test.tsx`
  0 (2/2); `nsh test src/ui/kit/components/p1-batch2.test.tsx` 0 (3/3);
  `node web/kit/gen-registry.mjs --check` 0;
  `node scripts/preview-boundary.mjs --web web --kit web/kit` 0;
  `node scripts/kit-imports.mjs --web web` 0;
  `node scripts/kit-size-lint.mjs --web web` 0;
  `node scripts/kit-icon-lint.mjs --web web` 0;
  `node scripts/ui-alignment.mjs --web web` 0;
  `node scripts/web-tests-shards.mjs --check` 0; `git diff --check` 0;
  strict OpenSpec validation 0.
- [x] Build the before (`fbb9dc1a` + demo-only commit `64c2cec4`) and after
  (code head `9821086c`) packaged kit previews; run `evidence/capture.mjs` for
  1280×800 / 390×844 × dark/light across the Toolbar variants/states:
  448/448 checks, 17/17 red-path checks observed on the before build (10
  measured sizes, 7 observed by absence — 6 swallows and the folded tool box
  that has no box to measure), 72 screenshots, 0 console/page/HTTP errors, no
  horizontal overflow, dark/light screenshot hashes differ, UNCOVERED=0,
  `sourceDirty=false`, `sourceCommit` bound to the code head, ports 13600
  freed after each capture.
- [x] Commit with the 🤖 marker, push `task/kit-toolbar-followup`, open the PR (PR #472)
  (`Refs #466`, `Refs #463`, `Refs #433`), wait for CI green and record it;
  do not merge.
- [x] Review follow-up (PR #472 NO-MERGE round): add the narrow-bar fallback
  (`flexWrap` on the overflow track and its groups when folding cannot fit the
  kept tools), the `ui-kit` scenario for a 180px bar with no fold candidate,
  and the headless assertion that every kept tool and the trigger stay inside
  the bar (red on `33274bc4`: trigger right edge 225 vs bar right 188;
  green after).
- [x] Review follow-up: run `toolbar-followup.test.tsx` headless once in the
  CI `web-extras` job, because the `--target tui` shard branch skips the point
  geometry; correct the before demo commit to `64c2cec4`; record each
  capture red check's basis (measured size vs observed absence) and count the
  absence-based ones separately; move `TouchTargetContext` to the internal
  `touch-target.ts` so the public runtime export count returns to 286 and the
  `EXCLUDED_KIT_EXPORTS` line is removed.
- [x] Review follow-up: re-run every deterministic gate and the affected
  headless/TUI tests, regenerate the evidence bound to the new code head with
  `sourceDirty=false` and UNCOVERED=0, and update PR #472 (no merge).
