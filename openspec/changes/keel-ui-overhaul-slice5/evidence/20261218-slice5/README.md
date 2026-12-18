# Keel Studio · Slice 5 evidence

- change: keel-ui-overhaul-slice5 · issue #228 · Slice 5 · Cross-host closeout + remaining P2
- base: origin/main · base commit: f355724d3d94ef815e23dbc92dd566a60bddc3cf
- code commit: 1b973fdb9c223888ddfb81a83bf6a5834ae2db46 (2026-12-18T18:07:30+08:00)
- capture started: 2026-12-18T10:08:03.363Z · generated (files written): 2026-12-18T10:10:47.629Z · capture started clean: true
- checks: 674/674 · shots: 296 total / 272 unique by sha256 · TUI dumps: 5 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. Records' five states are after-only captures inside the real App shell (system bar + chapter rail) driven by the evidence-only `recordsState` fixture switch; Board/Bots/Teams/Identity/Secrets states use their harnesses, which now carry the same system bar, chapter rail (or settings frame) and pending-approval badge. The TUI section is the real `nsh test --target tui` cell dump rendered as text; assertions in `slice5-tui.evidence.test.tsx` read the same dump. Every light face's luma and every same-screen light/dark pair is asserted. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.

fail-before.txt is the same five probes run on the baseline (f355724d): green Live on a blank queue error, the second channel row, the English 500 echoing a Chinese server sentence, 1 filters, and a TUI queue with no selected-row glyph all fail there. Reproduce it:

    git worktree add --detach /tmp/keel-slice5-baseline f355724d
    cp openspec/changes/keel-ui-overhaul-slice5/evidence/20261218-slice5/probes/baseline-probes.test.tsx /tmp/keel-slice5-baseline/web/src/screens/baseline-probes.test.tsx
    cd /tmp/keel-slice5-baseline/web && nsh test --target tui src/screens/baseline-probes.test.tsx | tee /tmp/fail-before.txt
