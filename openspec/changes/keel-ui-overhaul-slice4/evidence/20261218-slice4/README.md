# Keel Studio · Slice 4 evidence

- change: keel-ui-overhaul-slice4 · issue #228 · Slice 4 · People & organization + Slice 3 P2 polish
- base: origin/main · base commit: d94a27482f1c675eef5461789204160641e69843
- code commit: 0a60822a1038364c8d453440e240d4fdd0f0030b (2026-12-18T11:34:29+08:00)
- capture started: 2026-12-18T03:34:48.518Z · generated (files written): 2026-12-18T03:37:31.683Z · capture started clean: true
- checks: 473/473 · shots: 288 total / 274 unique by sha256 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. The five states are after-only harness captures in a 390-light-en / 390-dark-zh / 1280-light-zh / 1280-dark-en matrix; the before app is not a state reference because its state harnesses did not carry the new testIDs. Every light face’s luma and every same-screen light/dark pair is asserted. The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.

14 before/after success pairs are byte-identical: the Bots/Teams 390 cards and the matching identity card faces whose layout was already the target, plus `identity-groups-success-1280-dark-zh` and `identity-account-detail-1280-light-en`. They are listed in `report.json` under `identicalBeforeAfter`; they prove state preservation, not a missing capture.
