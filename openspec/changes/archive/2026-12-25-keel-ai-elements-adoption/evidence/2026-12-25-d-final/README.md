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
- **Fixed commit (after build / codeCommit)**: `dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f` (packaged web,
  sg-v2.4.2 `8a4b6b5f`, nsh 0.11.0; Slice A+B+C + the P1-D-01 768 px clipping
  fix in `web/src/screens/messages.tsx` — assistant row stretch + RunSummaryRow
  wrap + ActionLine footer wrap at 768 en — with failing-first tests); package
  sha256 `91e4e1751c9ac727a752c6c297e0916c777225b589f770963e8dcdb88d03e278` (89 files)
  — captured from this packaged build (`builds.after.packagedAt = dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f`).
- before build: pre-Slice-A main `6c65066028165cbf49ce801c108701151effa663` packaged web (sg-v2.4.1
  `aa85fcd`, nsh 0.11.0); package sha256
  `3500bb2c3164d5ae07f82302b2c46ba8c716968119192abd4a7c68db614087f5` (89 files).
- coverage diff base: `6c65066028165cbf49ce801c108701151effa663` (pre-Slice-A main); why: A/B/C are
  already merged into main, so the only cumulative base that is an ancestor of
  the final head and precedes all three slices is pre-Slice-A main. The diff
  therefore also carries files from main merges interleaved between the slices
  (`#629` sg-v2.4.2 bump, `#633` #602 archive move, `#631` itself = Slice B,
  `#550` board B2 + `#636` B3, `#628` kit floatingCanvas, `#637` CI pin); each
  is a typed exemption with a concrete pointer (see `changedFiles` in
  `report.json`).
- branch: `feat/604-d-final`, rebased onto `origin/main` `1da22c15e` (#637
  wasm-bindgen-cli 0.2.130→0.2.131 + `ps3` cache key, #636 #550 B3 board). The
  rebase replayed the native-test commit `5349c398` → `798d543d`; the P1-D-01
  fix `dd34ff33a` sits on top and is the binding code commit for this bundle.
  After #639 merged to main as `41ba26d1c`, the base was kept at `1da22c15e`
  (PR mergeable CLEAN, `git merge-tree --write-tree` clean; evidence binding
  `6c6506602..dd34ff33a` unaffected); the main agent rebases onto current main
  at merge time.
- generator: `capture.mjs` (all phases: `node
  openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/capture.mjs
  --out <dir>`; partial: `--phases product,harness,tui,audit,report`,
  `--phase before|after`, `--screen <id>`, `--only-state/theme/locale/viewport`;
  gate/native logs are read from `logs/` inside this directory by default, or
  override with `--gates-dir/--tui-log/--tui-done/--native-log`; builds via
  `--before/--after` default to the packaged build paths recorded in `builds`).
- outputs: `report.json` (captures + facts + assertions + coverage + gates +
  native + residuals), `report.html` (renders every capture and native shot),
  `coverage.json`, `shots/before/matrix/` (186 PNGs),
  `shots/after/matrix/` (186 PNGs), `shots/{before,after}/harness/`
  (84 PNGs), `shots/audit/` (440 PNGs + 2 TUI cursor dumps in
  `shots/audit/tui/`), `shots/{before,after}/tui/terminal-1024-zh.json`,
  `shots/native/` (6 macOS PNGs), `logs/` (gate transcript
  + TUI full-suite log + native run log), `phase-product.json` (product-phase
  capture cache used by `--phases report`; content identical to the product
  captures in `report.json`), `review-handoff.md` (D.4),
  `issue-38-comment.md` (D.5; posted on #38 at close).
- numbers: **896 captures** (product 372 = 186 before +
  186 after; harness 84 = 21 states × 2 themes × 2 phases; audit
  440 = 22 states × 5 viewports × light/dark × zh/en) + 6
  native shots + 2 TUI cursor dumps + 2 terminal cell dumps · **339
  assertions · 0 failed** (339 passed) ·
  **UNCOVERED=0** · 2259 changed files
  (6 visual, 2253 exempt) · `sourceDirtyAtCapture=[]`
- `s3-evidence-template --check --base 6c65066028165cbf49ce801c108701151effa663 --head <evidence
  commit> --code-commit dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f --coverage coverage.json --dir <this
  dir>`: PASS (2259 changed files, UNCOVERED=0, clean capture)
- gate transcript at `dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f` (all rows carry `commit=`): 28 gates passed, 0 failed;
  TUI full suite `✓ 1634 tests: 1615 passed, 0 failed, 19 skipped (37m 51s)` (2273s) — also recorded as
  `logs/gates/tui-full.result`; web-extras 62 tests: 62 passed, 0 failed; headless 8 tests: 8 passed, 0 failed; kit 75 tests: 75 passed, 0 failed;
  `check-citations` `citations checked: 1508 | CITATIONS OK (1508)`; `openspec validate
  --strict` via `bunx --bun @fission-ai/openspec`: valid.
- native macOS (D.3): `cd web && KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-chat.test.tsx` -> `✓ 4 tests: 4 passed, 0 failed (32.7s)`;
  4/4 named cases, 6 PNGs
  hash-bound in `report.json.native`; TUI/headless: 4 skipped (not evidence);
  Windows native/Mica NOT captured (`DOCUMENTED_NOT_CAPTURED`).
- captures verified: report.html renders 896 capture `<img>` tags +
  6 native `<img>` tags; every src exists on disk and is
  non-empty (asserted in `report.json`).

## Reproduce (from a clean checkout of the branch)

1. `logs/` files are **force-added** to git: the repo's root `.gitignore` has
   `*.log`, so `logs/tui.log`, `logs/native-macos.log` and `logs/gates/*.log`
   are tracked via `git add -f` (`.gitignore` untouched). `git ls-tree -r HEAD
   openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/logs`
   lists them.
2. Rebuild the report from the shipped bundle without recapturing:
   `node <copy>/capture.mjs --out <copy> --recompute <copy>/report.json
   --code-commit dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f --base-commit 6c65066028165cbf49ce801c108701151effa663`
   → `896 captures, 339 assertions, 0 failed, 0 uncovered, 2259 changed files`.
   (`--recompute` seeds captures/runs from the bundle's `report.json` and reads
   its own `logs/`; no network, no build dirs needed.)
3. Recapture (needs the packaged builds + Chrome): `--phases product --phase
   after --after <after>/Keel`; `--phases harness` (needs the pre-A worktree via
   `--before-web`); `--phases tui`; `--phases audit`; then `--phases report`.
4. Gates: `zsh logs/gates/gates.sh` (all D.2 rows, writes `commit=<sha>` from
   `git rev-parse --short=10 HEAD`) and `zsh logs/gates/tui-full.sh` (full TUI
   suite → `logs/tui.log` + `logs/tui.done`). `AFTER_BUILD=<after>/Keel` feeds
   `preview-boundary --package`.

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
  Harness facts record `{bytes, expectedText, harness, state}` where
  `expectedText` is the generator's expectation list asserted by the harness
  run, not observed DOM text (residual `harnessFactsAreExpectations`, P3-D-09).
- **Slice C audit (single-phase after tree, 22 states × 5 viewports ×
  light/dark × zh/en = 440 captures)**: 15 approval states (open, paused,
  typing-paused, sensitive masked/revealed, batch partial/skip, single-skip,
  skipped, timeout, cancelled, readonly, conflict, submitting, answered), 6
  picker states (default/session/tenant/empty/error/switch), 1 context-absent
  state (no fake ring), plus 2 TUI cursor cell dumps (`approval-option-marker-hold`
  present, `-approve` absent; `›` glyph + Enter hint in zh/en). en audit shots
  show the fixture's decision-option labels (`批准发布`/`暂缓`/`先通知团队`,
  `web/src/data/fixture.ts:3445`), which are server-supplied data, not
  locale chrome (residual `fixtureDataMixedLanguage`, P3-D-08).
- **Native macOS (D.3)**: 4 real AppKit cases, 6 PNGs: settled+reasoning at
  1440/768/390, tool/trace presses at 1440, approval paused at 1440, welcome
  390 — re-captured at the fixed commit `dd34ff33a` (the 768 shot wraps inside
  the card after P1-D-01).
- **1000-message scroll**: mounted transcript rows bounded (≤64) and no
  horizontal overflow at every viewport; `chat-stress-top`/`chat-stress-bottom`.
- **Terminal attachment face**: `nsh test --target tui` cell dump at 1024 zh:
  `图片附件 · 缩略图已就绪` + `shot.png` in both builds
  (`shots/{before,after}/tui/terminal-1024-zh.json`).

## Non-vacuous assertions (DOM/text/geometry/luminance — no visual PASS claimed)

All 339 assertions live in `report.json` and `report.html`; key families:

1. Coverage/cleanliness: UNCOVERED=0 over the cumulative `6c65066028..dd34ff33ae`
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
7. **P1-D-01 / P2-D-01 content-in-card geometry** (added after review round 1):
   block 9b asserts, for every product screen × viewport (1440/1280/1024/768/390,
   light/dark, both builds): no on-screen descendant of an assistant content
   column paints past the column's right edge (`assistantContentOverflow == []`),
   and the furthest on-screen transcript text leaf (`transcriptTextMaxRight`)
   stays inside the card's 16 px inset edge (`card right − 16`). Geometry is
   scoped to rows intersecting the viewport: the virtualized list mounts
   off-screen overscan rows (a recycled row can hold a stale width at y≈78730 vs
   viewport 56..728 — seen transiently in 1024 `chat-stress-top`) which cannot
   paint; `listScrollOverflow` is recorded per capture for review only, for the
   same reason. 14 explicit 768 before/after checks (`chat-weekly`,
   `chat-reasoning-open`, `chat-streaming`, `chat-stress-top/bottom`,
   `chat-tools-folded`, `chat-sent-settled`, both themes) assert the after text
   stays inside the limit and wraps (post-fix: max 743 ≤ 744 at 768; pre-fix the
   clipped layout painted to 788 past the 760 card border) with a differing
   pixel pair. The assertion also caught the en action line clipping its stamp
   at 768 (`Copy answer` + `Retry` + `24 min ago` = 281 px in a 249 px column;
   the before build clipped it too, at 777 of 744): `message.tsx` ActionLine
   now wraps. Failing-first web tests: `conversation.web.test.tsx`
   "WEB: 768/1440 助手正文留在卡片内边距内——不越过卡片右缘（P1-D-01）" and
   "WEB: 768 en 动作行换行留在卡片内边距内——时间戳不越出列右缘（P1-D-01）".
8. Harness states: every state × theme captured non-empty per phase; light ≠
   dark for theme-aware states; before/after differs on changed states; the
   markdown response body is pixel-identical before/after (Slice A kept the
   chat-markdown body) recorded as the honest unchanged row.
9. Slice C audit: per-state chrome text + protocol DOM facts across 5 viewports
   × light/dark × zh/en (42 state×locale assertions); press changes; 23
   web-visible `id:approval-*` selectors covered; TUI cursor markers; light ≠
   dark (220 pairs); zh ≠ en (220 pairs); no horizontal overflow anywhere;
   approval options ≥56 px at 1280/390; picker panel fits every viewport;
   context ring absent with no fake pane/ring.
10. Native (D.3): 4/4 cases, 6 screenshots hash-bound.
11. Gates: every gate exit 0; TUI full suite 1634 tests
    (1615 passed, 0 failed, 19 skipped).

## Gate transcript (D.2 at `dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f`)

Exact commands and raw outputs: `logs/gates/*.result` (`name<TAB>exit<TAB>seconds<TAB>command<TAB>commit=<sha>`),
`logs/gates/*.log`, `logs/gates/tui-full.result`, `logs/tui.log`, `logs/tui.done`,
`logs/native-macos.log`. Reproduce with `logs/gates/gates.sh` (rows write
`commit=`) and `logs/gates/tui-full.sh` (full TUI suite). Summary:

| gate | result |
| --- | --- |
| check-web / check-kit / check-apple (`nsh check`) | PASS (0 type errors each; kit 3 pre-existing warnings) |
| tui full suite (`nsh test --target tui`) | `✓ 1634 tests: 1615 passed, 0 failed, 19 skipped (37m 51s)` (2273s) |
| test-web-extras (conversation.web + workspace-s2c + settings-nav-floating + board + settings-models) | 62 tests: 62 passed, 0 failed |
| test-web-headless (conversation.mounts + toolbar-followup + b2-forms) | 8 tests: 8 passed, 0 failed |
| test-kit | 75 tests: 75 passed, 0 failed |
| test-conversation-tui | 19 tests: 19 passed, 0 failed |
| solid-glass-imports | clean (only one door, exports public index) |
| kit-disposition | clean (47 modules, consumed=46 migrating=1 retained=0 waiting=0) |
| sg-no-style-override | clean (46 sg-consuming modules, no paint override) |
| gen-registry --check | PASS (kit + preview + pages byte-identical) |
| pages-coverage --check | PASS |
| preview-boundary | PASS (graph=manifest=package) |
| web-tests-shards --check | PASS (211 files: a=69, b=70, c=72) |
| lint-solid-glass (web / kit) | clean (441 / 43 consumer files) |
| git diff --check | clean |
| check-citations | `citations checked: 1508 | CITATIONS OK (1508)` |
| openspec validate keel-ai-elements-adoption --strict | valid (`bunx --bun @fission-ai/openspec`) |
| ui-alignment / ui-doctrine-lint / kit-imports / theme-stock / inject-web-version / parity | PASS each (doctrine 0 new, baseline 585) |
| native-tui-skip / native-macos | 4 skipped / `✓ 4 tests: 4 passed, 0 failed (32.7s)` |

## Review package (D.4)

`review-handoff.md` maps the A/B/C axes to the exact report rows and shot
groups, explains the binding/provenance (pre-Slice-A `6c65066028` before build,
after build = `dd34ff33ae` = rebased `1da22c15e` + P1-D-01 fix, cumulative diff base
`6c65066028`), the harness shim, the residual list, the defect-table JSON
skeleton, and §5 lists the review-round-1 findings and their fixes. **No
independent review is run or claimed here** — the main agent dispatches
reviewers and ticks D.4 with their verdicts. `tasks.md` D.4 stays unchecked.

## Issue #38 closure draft (D.5)

`issue-38-comment.md` (alias `🤖jixoai/keel@falls1⌨️`) maps every #38 bullet:
tool cards → Slice A; message actions → Slice A/#601; auto-scroll → main's
virtualized List, `MessageScroller` gap recorded; markdown P2 →
`keel-chat-markdown-streaming`; sources → data gap (`upstream-requests.md` §5);
native → D.3 (4/4 + 6 PNGs). Draft only: NOT posted, #38 NOT closed. sg line
citations use the landing pin `sg-v2.4.2` (Tool ai.tsx:1957,
MessageScrollerViewport 638-690, Sources 2246, InlineCitation 2303).

## Residuals / unreachable (in `report.json.residuals`)

- `binding`: before build is pre-Slice-A main `6c65066028` with sg-v2.4.1
  (not the design baseline `4b2d5efc`); after build is `dd34ff33ae` with
  sg-v2.4.2; cumulative diff base `6c65066028` includes interleaved main merges
  (#629, #633, #631, #550, #628, #637) as typed exemptions.
- `rebase`: base moved `b0aca4186` → `1da22c15e`; native-test commit replayed
  `5349c398` → `798d543d`; P1-D-01 fix `dd34ff33a` is the binding code commit;
  the bundle was recaptured from the fixed packaged build.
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
- `interleavedMainMerges`: files in the cumulative diff outside #604 are typed
  exemptions with concrete pointers.
- `fixtureDataMixedLanguage` (P3-D-08): en audit decision labels are fixture
  decision data (fixture.ts:3445), not locale chrome.
- `harnessFactsAreExpectations` (P3-D-09): harness `expectedText` is the
  generator's expectation list, not observed DOM text.
