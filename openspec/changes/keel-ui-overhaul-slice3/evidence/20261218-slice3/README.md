# Keel Studio · Slice 3 evidence

- change: keel-ui-overhaul-slice3 · issue #228 · Slice 3 · Board / Bots / Teams / settings content / plugins / login
- base: `origin/main` @ `1e6710ce2d21d28bd42124f0006afae8b81fce4b` (v0.24.0 bump)
- code: `e09f48cdd98d71eed20a7b3cdb7dd64564b78128` (production source snapshot; later commits are tests/evidence only)
- before package: `7656ce58dd522933765f07b6745b161e9b90f773783c954f50c8b7dd5f1f08a4` (80 files)
- after package: `6d764bb9575cbeb664804be279f20bd34c237fe6be6aea7e88d9b4acb6421760` (80 files)
- checks: 60/60 · shots: 162 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs; five states are after-only harness captures (the committed harness entries are evidence-only and never shipped). The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`.

## Coverage map

| Surface | Success pairs | Five states |
|---|---|---|
| Board | 1280/390 × dark/light × zh/en | loading/empty/error/permission/success (after harness, 390 light en + 1280 dark zh) |
| Bots | same | bot-loading/empty/error/permission (after harness) |
| Teams | same | team-loading/empty/error/permission (after harness) |
| Settings · models | same | loading/empty/error/permission/success (after harness) |
| Settings · secrets | same | loading/empty/error/permission/success (after harness) |
| Plugins | same | permission (after harness) + success pairs |
| Login | success from the login harness | loading/empty/permission/error/success (after login harness) |
| Approval | open card at 390/1280, all themes/locales | answered receipt covered by `approval-answered-receipt.test.tsx` |
| Command palette | 390 all themes/locales | long placeholder replaced with a short one |

## Known residuals (not claimed fixed)

- Provider configure/add-provider/model-metadata/change-default deep dialogs still carry
  baseline Chinese copy; the models page's main content and primary actions are bilingual.
- Settings home is unchanged per Owner #381.
- Real backend/DB, native windows and physical-device touch are not covered.
- #473: the browser already clips the 390 straddling row (`clipped: true`); the old assertion
  compared the raw virtualized rectangle with the header. The gate now checks the painted
  intersection and requires the clip flag, and it runs in CI.
