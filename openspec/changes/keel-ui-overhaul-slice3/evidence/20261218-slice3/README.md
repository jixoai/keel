# Keel Studio · Slice 3 evidence

- change: keel-ui-overhaul-slice3 · issue #228 · Slice 3 · Board / Bots / Teams / settings content / plugins / login
- base: origin/main
- checks: 60/60 · shots: 162 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs; five states are after-only harness captures (the committed harness entries are evidence-only and never shipped). The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`.
