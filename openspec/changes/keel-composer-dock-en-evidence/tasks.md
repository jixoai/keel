# Tasks: keel-composer-dock-en-evidence

> Issue `jixoai/keel#781`（PR #780 / #775 复核 follow-up）。Base: `origin/main` @
> `eabaec896`.

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-composer-dock-en-evidence/` (proposal,
      tasks, `composer-dock-controls` delta).
- [x] 1.2 `openspec validate keel-composer-dock-en-evidence --strict`
      passes.

## 2. English widths + first frame

- [x] 2.1 Measure the English widths on the current layout (headless probe +
      before packaged build); record the actual rectangles (see proposal /
      evidence README): 320 Full access context 71 px with percent 166..179
      overlapping the button 164..279; en mid 380/384 row1 401 vs controls
      396/400 (6 px overflow); row1 needs 360 px.
- [x] 2.2 Adjust `composer-dock-layout.ts` (`DOCK_NARROW_MAX_PX=399`,
      `DOCK_COMPACT_ACCESS_MAX_PX=299`) and `composer-dock-controls-weight.tsx`
      (compact `fullShort` visible label below 300 px composer, mid model
      `flexShrink: 1`), keeping zh-CN cases green.
- [x] 2.3 `width = 0` (pre-measure) takes the narrow tier so narrow devices do
      not flash the wide layout; trade-off documented in the file comment.
- [x] 2.4 Tests: `composer-dock-layout-geometry.test.tsx` en locale cases
      (320/390 Full access, mid 380/384/395/400 in both en and zh-CN, overlong
      model name at mid 400 with `flexShrink` + clipped/left-aligned chip) +
      updated `composer-dock-layout.test.ts` boundaries, compact threshold and
      width=0; `weights.tui.test.tsx` pre-measure narrow first frame asserts the
      structural narrow face (no row-top, icon-only model, stacked meter and
      remaining strictly below the value line); `composer-dock-layout` 0→wide
      revert fails that TUI case. Negative control run on the old layout +
      controls code (`eabaec896`): 3 of the 6 new en cases fail — en 320 first
      on `expected "Full access" to be "Full"`, en 380/384 on
      `expected 401 <= 396/400`; en 390/395/400 pass on the old layout too.
- [x] 2.5 OpenSpec conflict fixed: the still-active
      `keel-composer-dock-row-layout` delta/spec/proposal/tasks now state the
      #781 numbers (narrow <= 399, mid 400–639, width 0 takes narrow) so the
      two changes agree; the new change's `MODIFIED`-style supersede wording and
      the old delta validate under `openspec validate --strict`.

## 3. Evidence and gates

- [x] 3.1 Script-generated before/after evidence committed under
      `openspec/changes/keel-composer-dock-en-evidence/evidence/` (11 widths +
      en/zh plus en/zh-CN mid-boundary 436/440/451/456, geometry JSON + PNGs,
      README bound to code head, servers/Chrome reclaimed).
- [x] 3.2 Gates: `cd web && nsh check`; targeted `nsh test files`; i18n fresh
      0; `check-test-practice`; `web-tests-shards --check`; ui-doctrine 0 new;
      `kit-imports`; openspec strict (both changes); `git diff --check`.
