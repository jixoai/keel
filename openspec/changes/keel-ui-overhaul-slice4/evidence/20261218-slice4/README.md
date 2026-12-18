# Keel Studio · Slice 4 evidence

- change: keel-ui-overhaul-slice4 · issue #228 · Slice 4 · People & organization + Slice 3 P2 polish
- base: origin/main · base commit: d94a27482f1c675eef5461789204160641e69843
- code commit: 82dd13d415f5fa7270c722fa516eb63cfb399c4f (2026-12-18T13:03:00+08:00)
- capture started: 2026-12-18T05:03:22.245Z · generated (files written): 2026-12-18T05:06:03.985Z · capture started clean: true
- checks: 547/547 · shots: 316 total / 307 unique by sha256 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. The five states are after-only harness captures in a 390-light-en / 390-dark-zh / 1280-light-zh / 1280-dark-en matrix; the before app is not a state reference because its state harnesses did not carry the new testIDs. Every light face’s luma and every same-screen light/dark pair is asserted. The static server injects `#nsh-params` from the page query for harness scenarios; the product app still reads `?fixture=1` from `location.search`. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.

9 before/after success pairs are byte-identical: the Bots/Teams 390 cards and the identity-groups faces whose layout was already the target. They are listed in `report.json` under `identicalBeforeAfter`; they prove state preservation, not a missing capture.
