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
- [ ] Run deterministic gates in the worktree and record exit codes:
  `cd web && nsh check`; `cd web/kit && nsh check && nsh test`;
  `cd web && nsh test src/ui/kit/components/toolbar-followup.test.tsx`;
  `node web/kit/gen-registry.mjs --check`;
  `node scripts/preview-boundary.mjs --web web --kit web/kit`;
  `node scripts/kit-imports.mjs --web web`;
  `node scripts/kit-size-lint.mjs --web web`;
  `node scripts/kit-icon-lint.mjs --web web`;
  `node scripts/ui-alignment.mjs --web web`;
  `node scripts/web-tests-shards.mjs --check`; `git diff --check`;
  strict OpenSpec validation.
- [ ] Build the before (`fbb9dc1a` + demo-only commit) and after (code head)
  packaged kit previews; run `evidence/capture.mjs` for 1280×800 / 390×844 ×
  dark/light across the Toolbar variants/states with the fold, overflow and
  390 geometry assertions, 0 console/page/HTTP errors, no horizontal
  overflow, dark/light screenshot hashes differing, red-path checks failing
  on the before build, UNCOVERED=0, `sourceDirty=false`, `sourceCommit` bound
  to the code head, and recorded port/process cleanup.
- [ ] Commit with the 🤖 marker, push `task/kit-toolbar-followup`, open the PR
  (`Refs #466`, `Refs #463`, `Refs #433`), wait for CI green and record it;
  do not merge.
