# Tasks

- [x] Add the committed `web/BoardStates.tsx` entry so state packaging reads `web/nsh.json` and the real harness, not a nonexistent `zz-state-entry.tsx`.
- [x] Export `boardContextControls` and pin the collapsed/expanded `accessibilityControls` mapping in the TUI layout test.
- [x] Add TUI queue share plus task-page unclipped/copy-link bounds assertions at 1280×900 and 390×844; the task share floor is browser-only because the TUI host's before share already passes it.
- [x] Add the browser task-page share and copy-link `clipped === false` geometry case, plus the 390 claimed-task 40px scroll reveal for the below-fold copy link.
- [x] Run `board.web.test.tsx` with `--target web` as a CI shard-a step; install wasm32/llvm-tools/wasm-bindgen 0.2.129; add the guarded `scripts/patch-nsh-testing-wasm.mjs` prefetch + one-line `nsh-testing 0.9.0` wasm32 workaround (upstream longbridge/nsh#5348, fixed by #5115; remove when the nsh CLI pins `nsh-testing >= 0.10.0`); update stale non-CI notes.
- [x] Fix the 39px 390px primary tab width exposed by the first real browser gate run: mobile primary tabs apply the kit's `touchTargetStyle` (≥44×44, unclipped), keeping the existing `board.web.test.tsx` width/height/clip assertions unchanged.
- [x] Rebuild the #304 evidence from the committed manifest: before `49632345`, after the source commit, both five-state sets and sync/automation, queue/task, generated HTML report with UNCOVERED=0.
- [x] Run the focused TUI/web tests, `nsh check`, kit gates, shard `--check`, citations and `openspec validate keel-board-evidence --strict`.

## Review gates

- [x] A (independent): evidence provenance, deterministic capture and no missing/uncovered cells.
      Evidence: PR #417 final head `a4371f5e` delta re-review comment, "A: MERGE"; 72/72 cells, UNCOVERED=0.
- [x] B (independent): queue/task geometry assertions fail when the fix is reverted, not just a vacuous pass.
      Evidence: PR #417 final head `a4371f5e` delta re-review comment, "B: MERGE"; before browser task shares 0.6627/0.6030 sit under the 0.67/0.61 floors.
- [x] C (independent): 390/1280 dark/light evidence and the browser `clipped` semantics.
      Evidence: PR #417 final head `a4371f5e` delta re-review comment, "C: MERGE"; TUI 44/44, web 11/11.
- [x] P0/P1 clear in this change's scope; any residual P2 is listed in the PR.
      Evidence: PR #417 comments "No remaining P0/P1"; non-blocking body wording fixed before merge.
