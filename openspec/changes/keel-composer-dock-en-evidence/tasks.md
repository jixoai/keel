# Tasks: keel-composer-dock-en-evidence

> Issue `jixoai/keel#781`（PR #780 / #775 复核 follow-up）。Base: `origin/main` @
> `eabaec896`.

## 1. OpenSpec

- [ ] 1.1 Create `openspec/changes/keel-composer-dock-en-evidence/` (proposal,
      tasks, `composer-dock-controls` delta).
- [ ] 1.2 `pnpm exec openspec validate keel-composer-dock-en-evidence --strict`
      passes.

## 2. English widths + first frame

- [ ] 2.1 Measure the English widths (320/390/mid 380–395/480/768/1024/1280)
      on the current layout; record the actual rectangles.
- [ ] 2.2 Adjust `composer-dock-layout.ts` tier thresholds and/or mid-row
      control sizing so en 320/390 Full access does not overlap and mid does
      not overflow; keep zh-CN cases green.
- [ ] 2.3 `width = 0` (pre-measure) takes the narrow tier so narrow devices do
      not flash the wide layout; document the trade-off in the file comment.
- [ ] 2.4 Tests: `composer-dock-layout-geometry.test.tsx` en locale cases
      (320/390 Full access, mid 380–395) + updated `composer-dock-layout.test.ts`
      boundaries and width=0; negative control proved (old layout fails the en
      cases).

## 3. Evidence and gates

- [ ] 3.1 Script-generated before/after evidence committed under
      `openspec/changes/keel-composer-dock-en-evidence/evidence/` (11 widths +
      en/zh, geometry JSON + PNGs, README bound to code head, servers reclaimed).
- [ ] 3.2 Gates: `cd web && nsh check`; targeted `nsh test files`; i18n fresh
      0; `check-test-practice`; `web-tests-shards --check`; ui-doctrine 0 new;
      `kit-imports`; openspec strict; `git diff --check`.
