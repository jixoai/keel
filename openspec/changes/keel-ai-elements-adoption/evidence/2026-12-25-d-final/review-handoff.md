# Slice D review handoff (D.4) — keel-ai-elements-adoption (#604)

> Prepared by the implementation lane. **No independent review has been run
> here** (D.4 is unchecked; the main agent dispatches the independent A/B/C
> reviewers after this PR is up and ticks D.4 with their verdicts). This file
> tells each reviewer exactly which report sections/rows/shots to audit, how
> the A/B/C helpers were captured, and where the defect table goes.

## 1. What is in this bundle

Path: `openspec/changes/keel-ai-elements-adoption/evidence/2026-12-25-d-final/`

| file | contents |
| --- | --- |
| `capture.mjs` | single generator (run `node …/capture.mjs --phases product,harness,audit,tui,report`); phases: `product` (Chrome CDP over both packaged builds), `harness` (`nsh test --target web` per build), `audit` (Slice C states via `nsh test --target web` on after tree + TUI cursor dump), `tui` (attachment terminal cell dump per build), `report` (coverage + assertions + html). |
| `report.json` | captures (with DOM/text/geometry facts per shot), assertions, changedFiles, tiers: `product`/`harness`/`audit` taps, `native`, `gates`, `tui`, `harnessRun`, `auditRun`, `builds`, `matrix`, `residuals`. |
| `report.html` | human-readable rows: cards, gates table, native shots (real PNGs), assertions table, captures (grouped by `phase/screen`, **one `<img>` per capture** — all rows rendered, verified by assertions `report.html renders every capture` and `every rendered <img> src exists on disk and is non-empty`), changed-file coverage, residuals. |
| `coverage.json` | same coverage manifest the template checks. |
| `shots/before/matrix/`, `shots/after/matrix/` | product matrix (A + B screens) from the real packaged builds. |
| `shots/before/harness/`, `shots/after/harness/` | harness states (attachment 5, welcome 2, embed readonly/frozen/welcome, session-freeze, message-markdown 10) at 1024 × light/dark. |
| `shots/audit/` | Slice C single-phase audit: 15 approval + 6 picker + 1 context-absent states × 5 viewports × light/dark × zh/en (440 PNGs) + `tui/tui-approval-cursor-1280-{zh,en}.json`. |
| `shots/native/` | 6 macOS native screenshots (D.3) hash-bound in `report.json.native`. |
| `shots/{before,after}/tui/terminal-1024-zh.json` | attachment terminal-face cell dumps. |
| `logs/` | gate transcript (`logs/gates/*.result` + `*.log` + `gates.sh`), TUI full-suite log (`logs/tui.log`, `logs/tui.done`), native run log (`logs/native-macos.log`). `capture.mjs` reads these by default (`--gates-dir/--tui-log/--tui-done/--native-log` override). |
| `issue-38-comment.md` | D.5 closure draft (NOT posted; main agent posts after merge). |
| `review-handoff.md` | this file. |
| `README.md` | summary + how to re-run + numbers + residual list. |

### Binding (read this before claiming provenance)

- **before build** = pre-Slice-A main `6c6506602` (packaged web, sg-v2.4.1 `aa85fcd`, nsh 0.11.0).
  Built in a detached worktree (pre-Slice-A checkout) with the pinned submodule
  `third_party/nsh-solid-glass` at `aa85fcdb…`; package hash in `report.json.builds.before.package`.
- **after build** = code commit `dd34ff33aeaa5c8ae70047d23fc1f5c99e9b216f` (packaged web, sg-v2.4.2 `8a4b6b5f`, nsh 0.11.0). This is the rebased Slice D branch (`1da22c15e` base) with the independent-review **P1-D-01 fix** (768 px transcript clipping: layout-only stretch wrapper in `web/src/screens/messages.tsx` + `RunSummaryRow` wrap + failing-first geometry test in `web/src/screens/conversation.web.test.tsx`). Captures were taken from the packaged build of `dd34ff33a`; package hash in `report.json.builds.after.package` (`builds.after.capturedAtCommit = dd34ff33a`).
- **coverage diff base** = `6c6506602` (pre-Slice-A main), head = the code commit above.
  Why: A/B/C are already merged into main, so the only cumulative base that is an
  ancestor of the final head and precedes all three slices is pre-Slice-A main.
  `git diff 6c6506602..dd34ff33a` therefore also carries files from main merges
  interleaved between slices (#629 sg-v2.4.2 pin bump, #633 #602 archive move,
  #631 = Slice B itself, #550 board B2 + #636 B3, #628 kit floatingCanvas, #637
  CI pin/docs). Those are typed exemptions (type 1 CI/docs/tooling, type 2
  docs/archive, type 3 interleaved-other-change with their own evidence
  pointers); the 28 A/B/C files are each mapped: 6 visual rows + type-1
  exemptions with slice attribution. `UNCOVERED=0` (2259 changed files, including the fix commit's `messages.tsx` + `conversation.web.test.tsx` edits).
- **Slice C states are single-phase (after tree only)**: Slice C adopted no sg
  component and A/B didn't touch `ApprovalCard`/`BatchQuestionRow`/
  `SessionModelPicker`/`SessionStatusPane`, so product structure is unchanged
  pre-A → head. Recorded in `residuals.sliceC_singlePhase`; matches Slice C's own
  precedent. Reviewer should NOT expect before/after pairs for `shots/audit/`.
- **before-toolchain**: before build is pre-Slice-A `6c6506602` **with sg-v2.4.1**,
  not the older design baseline `4b2d5efc` (sg-v2.2.0). `6c6506602` is the PR base
  Slice A used, so this bundle is continuous with Slice A's before/after.
- **Before harness shim**: pre-A `6c6506602` predates Slice B's two cosmetic harness
  edits (`attachment-row.harness.tsx` backdrop + `restoreAppearance()`,
  `conversation-welcome.harness.tsx` `restoreAppearance()`). For the before harness
  run only, those two lines are written into the detached tree and restored after;
  the after run uses the committed harness files unchanged. Provenance:
  `report.json.harnessRun.before.harnessPatched=true`, `.after.harnessPatched=false`
  (verify).

## 2. Axis → report rows / shots

### A 轴 — 安全红队 (security / red-team)

Look at:
- **Static audit + gates**: `report.json.gates` — `solid-glass-imports`,
  `kit-disposition`, `sg-no-style-override`, `lint-solid-glass-web` (441 files),
  `lint-solid-glass-kit` (43), `ui-doctrine-lint`, `ui-alignment`, `kit-imports`
  (one door, no second import). `report.html` §"Gate transcript".
- **No sg paint override**: Slice A/B/C evidence (`evidence/2026-12-24-{a,b}/report.json`
  `staticAudit.paintViolations=[]`, `directImports=[]`) and D's `solid-glass-imports`
  + `sg-no-style-override` clean at the final head. Reviewer should spot-check
  `web/src/screens/{messages,composer,attachment-row}.tsx` for `style` paint on sg
  components (layout-only wrappers are listed in Slice A/B READMEs).
- **Permissions / route / state ownership**: product screens `chat-approval`
  (approval card intact), `login-offline` (non-fixture boot → auth-offline face),
  harness `embed-readonly` (`conversation-readonly` + no composer), `embed-frozen`
  (`session-frozen-banner` + no composer), `freeze-history` (frozen banner + queue).
  `conversation.web.test.tsx` readonly/queue/geometry cases pass
  (`report.json.gates.test-web-extras` (the gate row's tests line)).
- **Sensitive values**: Slice C `approval-sensitive-masked` assertion
  `secretInTexts=false`, `valueMatchesSecret=true` (audit rows in `report.json`
  assertions `audit approval-sensitive-masked`), and Slice C sanitizes `SECRET` to
  `[REDACTED]` in captured facts.
- **Native screenshot honesty**: `report.json.native`; macOS run log
  `logs/native-macos.log` (4/4, nsh 0.11.0, see report.json.native for the run's summary) — check `passedCases`.
- **Dirty tree**: `report.json.sourceDirtyAtCapture` must be `[]`.

### B 轴 — 功能与链路红队 (functional / linkage)

Look at `report.html` §"Assertions" (prefix `after ` / `composer` / `harness` / `audit`)
and §"Captures":
- **Slice A transcript** rows (`msg-*`, `bubble-*`, `actions-*`, `reasoning-*`,
  `activity-group-*`, `tool-family-*`, `tool-*`) — assertions `after chat-*: sg ...`.
- **Press → state change**:
  - reasoning: `reasoning open` (press flips `expanded=false→true`, body visible)
  - tool group/family: `after chat-tools-open` (family open, 3 tools, args/results,
    3 copy buttons), `group open + family folded`
  - tool running/done: `after chat-running-tools-open` + `tool running/done`
  - tool failed: `chat-tools-open` (失败 word) + `chat-failed` (banner + summary)
  - inline error: `chat-inline-error` (banner dismissed → `InlineError` summary)
  - streaming/settled: `chat-streaming` (indicator) → `chat-sent-settled` (summary)
  - 1000-message scroll: `chat-stress-top`/`chat-stress-bottom`, bounded rows assertions
  - plugin/MCP child: `chat-plugin-child`, `chat-mcp-child`
  - compaction: `chat-compact`
- **Slice B composer/attachments/welcome**:
  - `welcome` (3 Suggestion rows ≥56, per-item testIDs), `welcome-prefill` (prefill
    only, no send, no running indicator)
  - `composer-queue` (queue card + 2 mode tabs), `composer-guide` (tab switch →
    guide placeholder), `composer-chips` (2 sg Tag chips + 2 remove controls),
    `composer-chips-remove` (remove drops 2→1)
  - `attachment-ready` (sg Attachment root, facts, delivery, download), plus harness
    attachments loading/forbidden/error/file-forbidden, terminal dump
  - single-row narrow toolbar (1440/1280/1024/768 footer ≤40 + controls inside;
    390 footer ≤48, attach/send ≥44)
- **Slice C approval/picker/context** (`audit` prefix assertions; all rows across
  5 viewports × light/dark × zh/en): approval open/paused/typing-paused/sensitive
  masked+revealed/batch partial+batch skip/single-skip/skipped/timeout/cancelled/
  readonly/conflict/submitting/answered; picker default/session/tenant/empty/
  error/switch; context-absent (no fake ring). Each state's expected text + DOM
  facts + press changes are in `report.json` assertions named `audit <state> <locale>: ...`.
- **Native D.3**: `report.json.native.passedCases` (4) and shots.
- **Harness states**: `report.json.assertions` names `harness (${phase}) <id>` — light/dark
  pairs + all 21 states captured per phase.
- **Gates**: `report.json.gates` (all pass, `commit=` per row) + `report.json.tui`
  (the full TUI suite's summary/elapsed, recorded in `logs/tui.log` + `logs/tui.done`).
- **Defect table (to be filled by reviewers)**: see §4.

### C 轴 — 视觉与设备红队 (visual / device)

Look at `report.html` §"Captures" plus `shots/`:
- **Matrix**: light/dark × zh/en × 1440/1280/1024/768/390 for A+B product screens
  (A: 20 screens, B: 10 screens; en screens at 1280/768; extras at 1280/768) —
  186 product shots per phase (before + after), plus 21 harness states × 2 themes
  per phase (84 total), plus 440 audit shots.
- **Before/after rows where state changed**: assertions `before/after: every product
  screen pixel-differs at 1280 dark zh`, `before/after pixel pair differs` per A/B
  screen (individual rows).
- **Honest single-phase rows**: `shots/audit/` (Slice C — product structure unchanged;
  see §1), plus `login-offline` (has before+after on both builds — the offline login
  face).
- **light ≠ dark**: assertions `after product matrix: light != dark ...` (every
  screen/viewport), `before product matrix: light != dark ...`, `harness (${phase}):
  light != dark for every state`, `audit light ≠ dark ...` (220 pairs).
- **zh ≠ en**: assertions `after zh vs en chat-tools-open ...` (en tool chrome),
  `after zh vs en <welcome/composer-queue/attachment-ready> ...`, `audit zh ≠ en ...`
  (220 pairs).
- **No overflow at 390 / any viewport**: assertions `390 <screen>: no horizontal
  overflow`, `stress ...: no horizontal overflow`, `audit: no horizontal overflow at
  any viewport ...`; `audit approval options ≥ 56 px ...`; `audit model picker panel
  fits every viewport`.
- **Native geometry**: `report.json.native.shots` (real AppKit screenshots; dimensions
  2880×1800 etc. = 2× pixels at 1440×900).
- **No visual PASS claimed**: `residuals.visionLimitation` — capture env's vision
  model only gets a text description; reviewers must do the pixel/visual read
  themselves (open `report.html` or `shots/`).
- **Residuals to check**: `report.json.residuals` — binding, sliceC_singlePhase,
  offlineUnreachable, harnessSourceParity, nativeScope, acceptedDeltas,
  interleavedMainMerges.

## 3. Defect table (structure — reviewers fill counts/verdicts)

```json
{
  "reviewers": { "A": null, "B": null, "C": null },
  "head": "<fill: PR head SHA>",
  "verdict": null,
  "P0": { "count": null, "items": [] },
  "P1": { "count": null, "items": [] },
  "P2": { "count": null, "items": [{ "id": "P2-d-01", "file": "", "description": "", "commit": "", "destination": "backlog | fixed in PR | closed won't-fix", "exemption": "" }] },
  "P3": { "count": null, "items": [] },
  "fixCommits": [],
  "notes": ""
}
```

Rules (per tasks.md D.4 / 审查门禁):

- P0/P1 must be zero for MERGE; P2 go to backlog with a destination; P3 notes
  allowed.
- Reviewer-A must confirm: no sg paint override / no second import door
  (`solid-glass-imports` + `kit-disposition` green), no route/permission/state
  regression (message ownership, session switch, readOnly, embed boundary), no
  secret leak (approval sensitive, attachment permission).
- Reviewer-B must confirm: each listed interaction flips a real state and the UI
  reflects it; five states present; 1000-msg window bounded; queue/guide/stop/copy/
  retry/attachment/prefill not regressed.
- Reviewer-C must confirm: states × themes × viewports screenshots exist; sg AI
  components as-is (no paint override); no overflow; no mixed language;
  before/after UNCOVERED=0.

## 4. What the implementation lane did NOT do (leave for the main agent)

- D.4 independent reviews are **not run** and not ticked in `tasks.md`.
- D.5 comment is **drafted only** (`issue-38-comment.md`); #38 is not commented on
  or closed.
- The change is **not archived**; #604 is **not closed**; the PR is **not merged**.
- No product code/sg pin/theme/`nsh.json` change in Slice D: only
  `web/src/screens/native-chat.test.tsx` + `scripts/web-tests-shards.json` + the
  evidence bundle + `tasks.md`.


## 5. Independent review round 1 (PR #638 at `77002024f`) — NO-MERGE-until-fixed → fixed in `dd34ff33a`

Verdict: A PASS, B PASS, C FAIL; P0 0, P1 2, P2 1, P3 9. Fixes in this round:

- **P1-D-01 (blocking, C) 768 px transcript clipping** — fixed in `web/src/screens/messages.tsx`: sg `MessageContent` is `alignItems: flex-start`, so its children shrink-to-fit to max-content (assistant column 249 px, child View 293 px, painted to 788 of card 760 at 768). Added a layout-only stretch wrapper `<View style={{ width: "100%", minWidth: 0 }}>` inside `MessageContent` and `flexWrap: "wrap"` on `RunSummaryRow` (its model badge had no wrap room inside the 249 px column). The `ActionLine` footer (`MessageFooter`) likewise wraps with a layout-only row (`flexWrap: "wrap"`, `minHeight: space["2xl"]` in place of fixed height) because Copy answer + Retry + the stamp is 281 px inside a 249 px column at 768 en (pre-existing clip, visible once the actions scroll into view: the stamp painted to 777 of 744 in the before build too). No sg paint/typing/color change. Failing-first tests: `conversation.web.test.tsx` "WEB: 768/1440 助手正文留在卡片内边距内——不越过卡片右缘（P1-D-01）" (pre-fix: `msg-assistant-content-t_1` children at right=788, limit 744 — fails; post-fix passes at 768 and 1440) and "WEB: 768 en 动作行换行留在卡片内边距内——时间戳不越出列右缘（P1-D-01）" (fails on the first fix commit at 768 en, passes with the wrap; 768/1024/1440 zh+en verified). Re-captured after build from the fixed commit; 768 shots now wrap inside the card (text max 743 ≤ 744). Native `native-chat-settled-768.png` re-captured (4/4 passed at `dd34ff33a`).
- **P1-D-02 (blocking, evidence integrity) raw logs not tracked + `--recompute` failed from shipped tree** — fixed: all `logs/*.log` + `logs/gates/*.log` are force-added (`git add -f`, global `*.log` ignore untouched; noted in README). `logs/gates/gates.sh` now writes `commit=<sha>` per row; the full TUI suite is a sibling `logs/gates/tui-full.sh` recording `logs/tui.log` + `logs/tui.done`. Verified with a clean checkout outside the worktree: `node capture.mjs --out <copy> --recompute <copy>/report.json --code-commit dd34ff33a --base-commit 6c6506602` → 0 failed, identical counts (see README "Reproduce").
- **P2-D-01 overflow assertions could not see clipped content** — fixed: FACT now records `cardRect`, `msgAssistantContentRects`, `assistantContentOverflow`, `transcriptTextMaxRight`, `listScrollOverflow`; assertion block 9b checks every product screen × viewport (1440/1280/1024/768/390, both themes, before/after) that on-screen content descendants stay inside the assistant column (`assistantContentOverflow == []`) and the furthest on-screen transcript text stays inside the card's 16 px inset edge (`transcriptTextMaxRight <= card right − 16`); plus 14 explicit 768 before/after wrap checks (`chat-weekly`, `chat-reasoning-open`, `chat-streaming`, `chat-stress-top/bottom`, `chat-tools-folded`, `chat-sent-settled`). Geometry is scoped to rows intersecting the viewport: the virtualized list mounts off-screen overscan rows (a recycled row can hold a stale width at y≈78730 vs viewport 56..728, flagged in 1–3 of 5 repeated 1024 stress-top captures) which cannot paint; `listScrollOverflow` is recorded for review but not asserted for the same reason. The new assertion caught a real remaining 768 en clip of the ActionLine timestamp (see P1-D-01).
- **P3-D-01** openspec gate command normalized (no `/Users/` path in report.json/html/README/tasks; `bunx --bun @fission-ai/openspec validate --strict keel-ai-elements-adoption` recorded and re-run at head).
- **P3-D-02/03/04** `issue-38-comment.md`: sg line numbers corrected to landing pin sg-v2.4.2 (`Tool` ai.tsx:1957, `MessageScrollerViewport` 638-690, `Sources` 2246, `InlineCitation` 2303); requirement name replaced with the real heading "A short fence run at a frame's end keeps a block" (+ "Every streamed prefix preserves the parsed code"); mounted-row counts 30/30/27/24/21 now cited from evidence stress facts (`mountedTranscriptRows`, report.json), with `conversation.mounts.test.tsx` as the bound pin.
- **P3-D-05** every `gates/*.result` and `tui-full.result` row now carries `commit=dd34ff33a`; all gates re-run at `dd34ff33a` (no mixed 5349c398/798d543d rows).
- **P3-D-06** generic exemption proofs replaced with concrete pointers (`.github/workflows` -> #637 pin/ps3 lines; `third_party/nsh-solid-glass` -> #629; board files -> #550 B2/B3 tests; kit files -> kit 75/75; scripts/docs/NOTICE -> named gates/files).
- **P3-D-07** D.6 note reworded: PR-body part done; archive/close left for main agent.
- **P3-D-08** residual `fixtureDataMixedLanguage`: en audit decision labels come from fixture decision data (fixture.ts:3445), not locale chrome.
- **P3-D-09** residual `harnessFactsAreExpectations`: harness facts' `expectedText` is the generator's expectation list, not observed DOM text; the harness run enforces observed text.

## Round-2 delta confirmation (head `e156c9eaa`)

- Verdict: MERGE — P0 0 · P1 0 · P2 0 · P3 5; round-1 P1-D-01, P1-D-02 and P2-D-01 confirmed fixed.
- Remaining P3 (non-blocking): (1) tasks.md D.1 `1 failed`/dirty leftovers — fixed in the closing commit; (2) tasks.md `26 gates` — fixed to 28; (3) PR body commit count — fixed to 4; (4) 13 board/kit test-only exemptions keep the generic proof sentence (board/kit suites are covered by the D.2 gate transcript: test-web-extras 62/62, test-kit 75/75, conversation.tui 19/19, headless 8/8); (5) `phase-product.json` documented in README outputs.
