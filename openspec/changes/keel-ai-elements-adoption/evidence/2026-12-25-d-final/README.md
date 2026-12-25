# Slice D final evidence — keel-ai-elements-adoption (#604)

Script-generated **final evidence across Slices A–C**, gate transcript, macOS
native capture and review package for Slice D (the final slice of
`keel-ai-elements-adoption`). Nothing in this directory is hand-written except
this README, `review-handoff.md` and the #38 closure draft; every number,
image path and assertion is produced by `capture.mjs` -> `report.json` /
`report.html` / `coverage.json`.

- change: `keel-ai-elements-adoption` · issue #604 · Slice D
- Owner request 2026-12-23; design baseline `origin/main` `4b2d5efc`, pinned sg
  at design time `sg-v2.2.0` (`731782b0`); pinned sg at landing `sg-v2.4.2`
  (`third_party/nsh-solid-glass` at `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`);
  nsh 0.11.0 (`02c8f4f`)
- before build: pre-Slice-A main `6c65066028165cbf49ce801c108701151effa663` packaged web (sg-v2.4.1
  `aa85fcd`, nsh 0.11.0); package sha256 `3500bb2c3164d5ae`
- after build: code commit `798d543dae9b8f4165591d1a3ce47cf6ebc31da2` packaged web (sg-v2.4.2
  `8a4b6b5f`, nsh 0.11.0; Slice A+B+C applied); package sha256
  `e8eb5e1d66743358` recorded from the packaged build at the pre-rebase replay
  `5349c398` (byte-identical #604 A–C product tree; `builds.after.capturedAtCommit`)
- coverage diff base: `6c65066028165cbf49ce801c108701151effa663` (pre-Slice-A main); why: A/B/C are
  already merged into main, so the only cumulative base that is an ancestor of
  the final head and precedes all three slices is pre-Slice-A main. The diff
  therefore also carries files from main merges interleaved between the slices
  (`#629` sg-v2.4.2 bump, `#633` #602 archive move, `#631` itself = Slice B,
  `#550` board B2 + `#636` B3, `#628` kit floatingCanvas, `#637` CI pin); each
  is a typed exemption with its own evidence pointer (see `changedFiles` in
  `report.json`).
- code commit: `798d543dae9b8f4165591d1a3ce47cf6ebc31da2` (ancestor of the evidence head; only
  `web/src/screens/native-chat.test.tsx` + `scripts/web-tests-shards.json` —
  no product code, sg pin, theme or `nsh.json` change). The branch was
  rebased onto `origin/main` `1da22c15e` after the first capture (#637
  wasm-bindgen 0.2.131 pin + ps3 cache key; #636 #550 B3 board); the code
  commit replayed `5349c398` -> `798d543d` and the report was re-bound via
  `--recompute` (same 896 captures / 293 assertions / 0 failed; the cumulative
  diff gained 10 #636/#637 files, all typed exemptions, 2259 changed files).
- generator: `capture.mjs` (all phases: `node
  openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/capture.mjs
  --out <dir>`; partial: `--phases product,harness,tui,audit,report`,
  `--phase before|after`, `--screen <id>`, `--only-state/theme/locale/viewport`;
  gate/native logs are read from `logs/` inside this directory by default, or
  override with `--gates-dir/--tui-log/--tui-done/--native-log`; builds via
  `--before/--after` default to the packaged builds recorded in `builds`).
- outputs: `report.json` (captures + facts + assertions + coverage + gates +
  native + residuals), `report.html` (renders every capture and native shot),
  `coverage.json`, `shots/before/matrix/` (186 PNGs),
  `shots/after/matrix/` (186 PNGs), `shots/{before,after}/harness/`
  (84 PNGs), `shots/audit/` (440 PNGs + 2 TUI cursor dumps in
  `shots/audit/tui/`), `shots/{before,after}/tui/terminal-1024-zh.json`,
  `shots/native/` (6 macOS PNGs), `logs/` (gate transcript
  + TUI full-suite log + native run log), `review-handoff.md` (D.4),
  `issue-38-comment.md` (D.5 draft, NOT posted).
- numbers: **896 captures** (product 372 = 186 before +
  186 after; harness 84 = 21 states × 2 themes × 2 phases; audit
  440 = 22 states × 5 viewports × light/dark × zh/en) + 6
  native shots + 2 TUI cursor dumps + 2 terminal cell dumps · **293
  assertions · 0 failed** (293 passed) ·
  **UNCOVERED=0** · 2259 changed files
  (6 visual, 2253 exempt) · `sourceDirtyAtCapture=[]`
- `s3-evidence-template --check --base 6c65066028165cbf49ce801c108701151effa663 --head <evidence
  commit> --code-commit 798d543dae9b8f4165591d1a3ce47cf6ebc31da2 --coverage coverage.json --dir <this
  dir>`: PASS (2259 changed files, UNCOVERED=0, clean capture)
- gate transcript at `5349c3983a` (pre-rebase code commit) and re-run of the base-move gates at `798d543d` (all exit 0): 26 gates passed, 0 failed;
  TUI full suite `✓ 1603 tests: 1584 passed, 0 failed, 19 skipped (36m 22s)` (2183s);
  web-extras 60/60, headless 8/8, kit 75/75; `check-citations` actual
  `1508` (task said 1506; actual count reported);
  `openspec validate --strict`: `Change 'keel-ai-elements-adoption' is valid`.
- native macOS (D.3): `cd web && KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-chat.test.tsx` -> `✓ 4 tests: 4 passed, 0 failed (35.9s)`;
  4/4 named cases, 6 PNGs
  hash-bound in `report.json.native`; TUI/headless: 4 skipped (not evidence);
  Windows native/Mica NOT captured (`DOCUMENTED_NOT_CAPTURED`).
- captures verified: report.html renders 896 capture `<img>` tags +
  6 native `<img>` tags; every src exists on disk and is
  non-empty (asserted in `report.json`).

## Matrix and states

Viewports 1440×900, 1280×900, 1024×900, 768×900, 390×844 × light/dark ×
zh-CN/en.

- **Product matrix (30 screens, 186 cells per phase)**:
  - Slice A transcript + error/offline (20 screens): `chat-tools-folded` (tool group folded),
    `chat-tools-open` (group/family open, 3 tools, args/result, 3 copy
    buttons), `chat-weekly` (settled, reasoning folded, run summary, message
    footer), `chat-reasoning-open` (pressed trigger, body visible),
    `chat-group-open-family-folded`, `chat-approval` (approval card, waiting,
    attachment above bubble), `chat-stress-bottom` / `chat-stress-top` (1,000
    messages), `chat-empty` (welcome), `chat-failed` (turn error banner + failed
    summary), `chat-running-guide` (running indicator + elapsed + guide
    waiting), `chat-running-tools-open` (tool running/done), `chat-streaming`
    (indicator + partial), `chat-sent-settled` (settled after streaming),
    `chat-mcp-child`, `chat-plugin-child`, `chat-compact` (sg Marker),
    `chat-tools-open-en` (en chrome), `chat-inline-error` (banner dismissed →
    transcript InlineError), `login-offline` (non-fixture boot → auth-offline
    login gate).
  - Slice B composer/attachments/welcome (10 screens): `welcome` (sg Suggestion
    rows 56 pt), `composer-queue` (queue card + mode tabs), `attachment-ready`
    (sg Attachment), `composer-chips` (2 sg Tag chips + 2 remove controls),
    `welcome-prefill` (press prefills, no send), `composer-guide` (queue → guide
    switch), `composer-chips-remove` (remove 2 → 1), `welcome-en`,
    `composer-queue-en`, `attachment-ready-en`.
- **Harness states (21 states × 2 themes × 2 phases, 1024×900, `nsh test
  --target web` screenshots)**: attachment ready/loading/forbidden/error/
  file-forbidden; welcome default/prefill; embed readonly/frozen/welcome;
  freeze-history; message-markdown response/reasoning/turn and running
  before/streaming/tools/waiting/completed/interrupted/failed. The before
  worktree predates Slice B's two cosmetic harness edits; for the before run
  only those two lines are written and restored (`harnessRun.before.harnessPatched=true`,
  `harnessRun.after.harnessPatched=false`, recorded in `harnessSourceParity`).
- **Slice C audit (single-phase after tree, 22 states × 5 viewports ×
  light/dark × zh/en = 440 captures)**: 15 approval states (open, paused,
  typing-paused, sensitive masked/revealed, batch partial/skip, single-skip,
  skipped, timeout, cancelled, readonly, conflict, submitting, answered), 6
  picker states (default/session/tenant/empty/error/switch), 1 context-absent
  state (no fake ring), plus 2 TUI cursor cell dumps (`approval-option-marker-hold`
  present, `-approve` absent; `›` glyph + Enter hint in zh/en).
- **Native macOS (D.3)**: 4 real AppKit cases, 6 PNGs: settled+reasoning at
  1440/768/390, tool/trace presses at 1440, approval paused at 1440, welcome
  390.
- **1000-message scroll**: mounted transcript rows bounded (≤64) and no
  horizontal overflow at every viewport; `chat-stress-top`/`chat-stress-bottom`.
- **Terminal attachment face**: `nsh test --target tui` cell dump at 1024 zh:
  `图片附件 · 缩略图已就绪` + `shot.png` in both builds
  (`shots/{before,after}/tui/terminal-1024-zh.json`).

## Non-vacuous assertions (DOM/text/geometry/luminance — no visual PASS claimed)

All 293 assertions live in `report.json` and `report.html`; key families:

1. Coverage/cleanliness: UNCOVERED=0 over the cumulative `6c65066028..798d543d`
   diff; `sourceDirtyAtCapture=[]`; report.html renders every capture and
   native shot with existing non-empty images.
2. Slice A structure: sg Message user/assistant roots, BubbleContent, MessageFooter
   action line in after (absent in before); Reasoning testID on the sg trigger
   (role=button, 思考过程); tool group trigger is sg Trace; family open → 3 sg
   Tool triggers; localized 完成/失败/参数/结果 (no English defaults); 3 CodeBlock
   copy buttons (before < 3); press flips reasoning expanded false→true and
   reveals body; group open + family folded; running/done per tool; MCP/plugin
   children; sg Marker compaction.
3. Running/streaming/settled/error: #601 running indicator on both builds, after
   sg TurnStatus role=status label 运行中; elapsed 工作中 N 秒; streaming partial +
   indicator; settled after streaming; turn error banner + failed summary;
   inline error; login-offline auth-offline face both builds.
4. Slice B: 3 sg Suggestion rows with per-item testIDs and ≥56 px (before old
   Button labels `填入建议，不会发送：`); suggestion press prefills without
   sending; sg ComposerFooter/ComposerFooterEnd present after and absent before;
   queue card + 2 mode Tabs + guide switch; composer-chips 2 sg Tag chips + 2
   remove controls (remove drops 2→1); sg Attachment root facts/accessible name
   after vs old Card self-label before; narrow toolbar one row at 1440/1280/
   1024/768 (footer ≤40, controls inside) and 390 footer ≤48 + touch ≥44; no
   horizontal overflow at 390.
5. zh ≠ en chrome for A tool words and B welcome/composer/attachment, with pixel
   difference; light ≠ dark for every product screen/viewport on both builds
   (the 4 embed/freeze harness wrappers are theme-invariant because they lack
   restoreAppearance/backdrop — recorded honestly, not a product claim);
   before ≠ after pixel pair differs for every product screen at 1280 dark zh.
6. 1,000-message window bounded at every viewport; no horizontal overflow at
   390 for every product screen; stress top/bottom.
7. Harness states: every state × theme captured non-empty per phase; light ≠
   dark for theme-aware states; before/after differs on changed states; the
   markdown response body is pixel-identical before/after (Slice A kept the
   chat-markdown body) recorded as the honest unchanged row.
8. Slice C audit: per-state chrome text + protocol DOM facts across 5 viewports
   × light/dark × zh/en (42 state×locale assertions); press changes; 23
   web-visible `id:approval-*` selectors covered; TUI cursor markers; light ≠
   dark (220 pairs); zh ≠ en (220 pairs); no horizontal overflow anywhere;
   approval options ≥56 px at 1280/390; picker panel fits every viewport;
   context ring absent with no fake pane/ring.
9. Native (D.3): 4/4 cases, 6 screenshots hash-bound.
10. Gates: every gate exit 0; TUI full suite 1603 tests
    (1584 passed, 0 failed, 19 skipped).

## Gate transcript (D.2 at `5349c3983a`; base-move gates re-run at `798d543d`)

Exact commands and raw outputs: `logs/gates/*.result` (`name<TAB>exit<TAB>seconds<TAB>command`),
`logs/gates/*.log`, `logs/tui.log`, `logs/tui.done` (exit=0 elapsed=2183s),
`logs/native-macos.log`. Reproduce with `logs/gates/gates.sh` (adjusts paths at top).
Summary:

| gate | result |
| --- | --- |
| check-web / check-kit / check-apple (`nsh check`) | PASS (0 type errors each; kit 3 pre-existing warnings) |
| tui full suite (`nsh test --target tui`) | `✓ 1603 tests: 1584 passed, 0 failed, 19 skipped (36m 22s)` (2183s) |
| test-web-extras (conversation.web + workspace-s2c + settings-nav-floating + board + settings-models) | 60 tests: 60 passed, 0 failed (354s at 5349c398; re-run at 798d543d 60/60, 355s) |
| test-web-headless (conversation.mounts + toolbar-followup + b2-forms) | 8 tests: 8 passed, 0 failed |
| test-kit | 75 tests: 75 passed, 0 failed |
| solid-glass-imports | clean (only one door, exports public index) |
| kit-disposition | clean (47 modules, consumed=46 migrating=1 retained=0 waiting=0) |
| sg-no-style-override | clean (46 sg-consuming modules, no paint override) |
| gen-registry --check | PASS (kit + preview + pages byte-identical) |
| pages-coverage --check | PASS |
| preview-boundary | PASS (graph=manifest=package at 5349c398; SOURCE-PASS graph+manifest at 798d543d) |
| web-tests-shards --check | PASS (211 files at 798d543d: a=69, b=70, c=72) |
| lint-solid-glass (web / kit) | clean (441 / 43 consumer files) |
| git diff --check | clean |
| check-citations | CITATIONS OK (1508; task text said 1506) |
| openspec validate keel-ai-elements-adoption --strict | valid |
| ui-alignment / ui-doctrine-lint / kit-imports / theme-stock / inject-web-version || parity | PASS each (doctrine 0 new violations, baseline 585) |
| native-tui-skip / native-macos | 4 skipped / `✓ 4 tests: 4 passed, 0 failed (35.9s)` |

## Review package (D.4)

`review-handoff.md` maps the A/B/C axes to the exact report rows and shot
groups, explains the binding/provenance (pre-Slice-A `6c65066028` before build,
after build = `798d543d` (captured at `5349c398`), cumulative diff base `6c65066028`),
the harness shim and the residual list, and provides the defect-table JSON
skeleton for reviewers to fill. **No independent review is run or claimed
here** — the main agent dispatches reviewers after the PR is up, fills the
defect table and ticks D.4. `tasks.md` D.4 stays unchecked with that note.

## Issue #38 closure draft (D.5)

`issue-38-comment.md` (alias `🤖jixoai/keel@falls1⌨️`) maps every #38 bullet:
tool cards → Slice A; message actions → Slice A/#601; auto-scroll → main's
virtualized List, `MessageScroller` gap recorded; markdown P2 →
`keel-chat-markdown-streaming`; sources → data gap (`upstream-requests.md` §5);
native → D.3 (4/4 + 6 PNGs). Draft only: NOT posted, #38 NOT closed.

## Residuals / unreachable (in `report.json.residuals`)

- `binding`: before build is pre-Slice-A main `6c65066028` with sg-v2.4.1
  (not the design baseline `4b2d5efc`); after build is `798d543d` (captures at `5349c398`) with
  sg-v2.4.2; cumulative diff base `6c65066028` includes interleaved main merges
  (#629, #633, #631, #550, #628) as typed exemptions.
- `visionLimitation`: capture env vision model sees only text description; no
  visual PASS claimed — screenshots are for human/vision review, assertions are
  DOM/text/geometry/luminance based.
- `sliceC_singlePhase`: Slice C states are audited on the after tree only; A/B/C
  did not change ApprovalCard/BatchQuestionRow/SessionModelPicker/
  SessionStatusPane structure (Slice C adopted no sg component).
- `offlineUnreachable`: conversation OfflineBanner is unreachable in the static
  packaged build; the login gate's auth-offline face is captured for both builds.
- `harnessSourceParity`: before harness run uses the two cosmetic lines from
  Slice B written into the detached pre-A worktree and restored afterwards.
- `nativeScope`: macOS native captured; Windows native/Mica NOT captured
  (`DOCUMENTED_NOT_CAPTURED`); TUI/headless register the native suite as skipped.
- `acceptedDeltas`: inherited from A/B/C (failed tool tone, WorkActivityRail
  layout-only, input/output order, sg testID on trigger line, sg Tag remove
  control size, single-row composer, QueuePanel removal).
- `interleavedMainMerges`: files in the cumulative diff outside #604 are type-3
  exempt with their own evidence pointers.
