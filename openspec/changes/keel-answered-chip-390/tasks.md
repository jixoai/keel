# Tasks

- [x] Trace the 390 clipping to the answered chip's one-row shrink-to-fit layout in `web/src/screens/messages.tsx` (issue #314).
- [x] Add the headless regression test `web/src/screens/approval-answered-layout.test.tsx`: 390 long answer must keep the full status text and body unclipped; 1280 must keep the compact single line.
- [x] Cap the chip at `maxWidth: "100%"` and let the status text shrink/wrap (`flexShrink: 1`, `minWidth: 0`); add `approval-answered` / `approval-answered-status` test ids.
- [x] Run the focused headless test on the old snippet (fails on clipping) and on the fix (passes).
- [x] Run `nsh check` and the adjacent approval TUI tests.
- [x] Build with `nsh package --target web`, serve with `?fixture=1`, capture 390/1280 × dark/light answered + reopened and generate the HTML report (UNCOVERED=0).
- [x] Open one PR; independent A/B/C review is required and is not claimed by this change.

## Review gates

- [ ] A (independent): decision contract, free-text payloads, pause/resume — unchanged; reviewer required.
- [ ] B (independent): answer → answered state → reopen still truthful; reviewer required.
- [ ] C (independent): 390/1280 dark/light answered + reopened evidence; reviewer required.
- [x] P0/P1 clear in this change's own scope; uncovered items, if any, are listed in the PR.
