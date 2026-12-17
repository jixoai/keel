# Keel Studio · Slice 3 evidence

- change: keel-ui-overhaul-slice3 · issue #228 · Slice 3 · Board / Bots / Teams / settings content / plugins / login
- base: origin/main
- code commit: 3c30e5884aab8a28d567c441b91bf5564ae195f3 (2026-12-18T05:14:07+08:00) · capture started clean: true · generated: 2026-12-17T21:14:16.175Z
- checks: 574/574 · shots: 344 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs; the five states are harness captures for **both phases** (the before harnesses are the same committed fixtures built against the before product) at 390/1280 × light/dark. The light captures boot the real appearance (`nsh:com.fde2e.keel:keel:appearance`); the report asserts each light face's luma and each light/dark pair's gap. The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`.
