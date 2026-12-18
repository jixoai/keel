# Keel Studio · Slice 3 evidence

- change: keel-ui-overhaul-slice3 · issue #228 · Slice 3 · Board / Bots / Teams / settings content / plugins / login
- base: origin/main · base commit: 1e6710ce2d21d28bd42124f0006afae8b81fce4b
- code commit: 3adc888607fcd00d715ffd8408be42589c729976 (2026-12-18T07:23:38+08:00)
- capture started: 2026-12-17T23:23:38.797Z · generated (files written): 2026-12-17T23:29:20.838Z · capture started clean: true
- checks: 913/913 · shots: 554 total / 439 unique by sha256 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs while the five states are harness captures for **both phases** at 390/1280 × light/dark × en/zh. **83 before/after pairs are byte-identical by design**: unchanged success routes (for example a zh/theme whose product face did not change) and the loading/empty/permission/storage-disabled state faces were intentionally preserved; those files prove state preservation, not a visual delta. The report lists every name in `identicalBeforeAfter`. The light captures boot the real appearance (`nsh:com.fde2e.keel:keel:appearance`); every light face’s luma and every same-screen light/dark pair is asserted. The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`. English copy checks target product chrome labels and permission/error feedback elements; fixture data (plugin titles/descriptions, demo account names) may legitimately contain Chinese and is excluded.

## Post-capture addendum (round 3)

After code commit `3adc8886`, the only product changes are `web/src/screens/settings.tsx`'s model-editor capability hint (`settings.models.enforcement.capabilityHint`, en/zh) and `web/src/screens/books/records.tsx`'s permission capability labels (`capabilityLabel`). Neither surface is in the 554 captured shots: the settings model **page** is captured, but the model metadata dialog is not; the records permission faces are not captured. `report.codeCommit` therefore remains `3adc8886`, and the visual conclusions above are unchanged. The two string/label deltas are covered by the English TUI tests for the model hint and both records permission faces.
