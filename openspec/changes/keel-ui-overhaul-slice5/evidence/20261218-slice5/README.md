# Keel Studio · Slice 5 evidence

- change: keel-ui-overhaul-slice5 · issue #228 · Slice 5 · Cross-host closeout + remaining P2
- base: origin/main · base commit: bf5598569327bdb1d61117922aaee263bb82a22c
- code commit: e0dccc8e257abb2317aa7cd9c123ac899ff467ce (2026-12-18T16:27:19+08:00)
- capture started: 2026-12-18T08:28:07.452Z · generated (files written): 2026-12-18T08:30:54.128Z · capture started clean: true
- checks: 573/573 · shots: 296 total / 275 unique by sha256 · TUI dumps: 5 · UNCOVERED: 0 · console errors before 0 / after 0 · overflow: 0
- report: [report.html](./report.html) · JSON: [report.json](./report.json)

Success routes are before/after pairs in the full 1280/390 × light/dark × zh/en matrix. Records' five states are after-only captures inside the real App shell (system bar + chapter rail) driven by the evidence-only `recordsState` fixture switch; Board/Bots/Teams/Identity/Secrets states use their harnesses, which now carry the same system bar and chapter rail. The TUI section is the real `nsh test --target tui` cell dump rendered as text; the same dump is kept as raw `nsh-tui-cells` JSON (`tui/*.json`), and assertions in `slice5-tui.evidence.test.tsx` read it. Every light face's luma and every same-screen light/dark pair is asserted. English copy checks target product chrome labels; fixture data (event sentences, account names) may legitimately contain Chinese and is excluded.

`fail-before.log` is the same five probes run on the baseline (`bf559856`): green
Live on a blank queue error, the second 「频道与视图」 row, the English 500 echoing
the backend's Chinese sentence, `1 filters`, and a TUI queue with no selected-row
glyph all fail there. The fixed tree passes every probe; the committed tests are
`board.tui.test.tsx`, `board.i18n.test.tsx`, `http.error.test.ts`, and
`slice5-tui.evidence.test.tsx`.
