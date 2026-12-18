# Keel Studio · Slice 5 evidence

- change: keel-ui-overhaul-slice5 · issue #228 · Slice 5 · Cross-host closeout + remaining P2
- base: origin/main · base commit: ae87746bc1db881ef46d1e0e273223dcde33c3bf
- code commit: 53ce6f03cb851a53f830ece4f72969344c7ae8c7 (2026-12-18T21:20:34+08:00)
- capture started: 2026-12-18T13:21:06.764Z · generated (files written): 2026-12-18T13:24:45.176Z · capture started clean: true
- checks: 776/776 · shots: 308 total / 290 unique by sha256 · TUI dumps: 5 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. Records' five states are after-only captures inside the real App shell (system bar + chapter rail) driven by the evidence-only `recordsState` fixture switch; Board/Bots/Teams/Identity/Secrets states use their harnesses, which now carry the same system bar, chapter rail (or settings frame) and pending-approval badge. The TUI section is the real `nsh test --target tui` cell dump: each `.json` is the raw dump and its `.txt` is the readable projection written in the same capture run; the capture re-parses the committed `.json` and asserts the projection equals the `.txt`, and refuses dumps older than the evidence code commit. Assertions in `slice5-tui.evidence.test.tsx` read the same dump. Every light face's luma and every same-screen light/dark pair is asserted. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.

fail-before.txt is the same five probes run on the baseline (ae87746b): green Live on a blank queue error, the second channel row, the English 500 echoing a Chinese server sentence, 1 filters, and a TUI queue with no selected-row glyph all fail there. Reproduce it:

    git worktree add --detach /tmp/keel-slice5-baseline ae87746bc1db881ef46d1e0e273223dcde33c3bf
    cp openspec/changes/keel-ui-overhaul-slice5/evidence/20261218-slice5/probes/baseline-probes.test.tsx /tmp/keel-slice5-baseline/web/src/screens/baseline-probes.test.tsx
    cd /tmp/keel-slice5-baseline/web && nsh test --target tui src/screens/baseline-probes.test.tsx | tee /tmp/fail-before.txt
