# Slice C evidence — keel-ai-elements-adoption (#604)

Script-generated **single-phase current-state audit** for Slice C (approval
card, model picker, context/sources gaps and safe sub-piece evaluation).
Slice C adopts no sg AI component (C.4 = keep unchanged; see
`../../slice-c-evaluation.md`), so no product UI surface changed: the packaged
product code is identical at base `3716ee453` and at the Slice C code commit
`6a25f6a5b` (only docs, tests and a harness changed). This bundle is therefore
an audit of the pinned tree, not a before/after diff; no before/after pairs are
claimed or required (visual rows = 0; all 7 changed files are type-1
exemptions). The evaluation note (C.1) and upstream drafts (C.2/C.3, not filed)
are in the change directory, not in this evidence dir.

- change: `keel-ai-elements-adoption` · issue #604 · Slice C
- base: `3716ee453` (`origin/main`, 2026-12-25); pinned sg `sg-v2.4.2`
  (`third_party/nsh-solid-glass` at `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`);
  NSH 0.11.0
- code commit: `6a25f6a5b` (ancestor of the evidence head; changes 7 non-evidence
  files: 4 docs, 1 test shard manifest, 2 test/harness files — no product code)
- generator: `capture.mjs` (re-run on the code commit: `node
  openspec/changes/keel-ai-elements-adoption/evidence/2026-12-24-c/capture.mjs
  --code-commit 6a25f6a5b --base-commit 3716ee453 --tui-log <focused tui log>
  --out <dir>`; `--recompute <report.json>` recomputes assertions/coverage from
  existing captures/facts; partial runs use `--only-state/theme/locale/viewport`.
  After rebasing onto `3716ee453` (product code identical; only tests/docs/
  shard manifest changed in `3716ee453..6a25f6a5b`), the report was re-bound
  via `--recompute --code-commit 6a25f6a5b --base-commit 3716ee453` — the same
  capture facts and 440 shots, now bound to the new base/code commits)
- outputs: `report.json` (facts + assertions + coverage), `report.html`,
  `coverage.json`, `shots/audit/*.png` (440), `shots/audit/tui/*.json` (2 TUI
  cell dumps)
- numbers: **440 captures** (22 states × 5 viewports × light/dark × zh/en) +
  2 TUI dumps · **63 assertions · 0 failed** · **UNCOVERED=0** · 7 changed files
  (all exempt) · `sourceDirtyAtCapture=[]`
- capture run: `nsh test --target web` 88/88 passed (22 states × 2 themes × 2
  locales; each test captures the 5 viewports via `setViewport`; the temporary
  evidence tests were removed after the run); `nsh test --target tui`
  2/2 passed for the cursor dumps; focused TUI suites (bound via `--tui-log`)
  `64 tests: 60 passed, 0 failed, 4 skipped` (the 4 skipped are the pre-existing
  pixel-layout cases that self-skip on the terminal grid)
- `s3-evidence-template --check --base 3716ee453 --head <head> --coverage
  coverage.json --dir <this dir>`: PASS (7 changed files, UNCOVERED=0, clean
  capture)

## Matrix and states

Viewports 1440×900, 1280×900, 1024×900, 768×900, 390×844 × light/dark ×
zh-CN/en; each state is opened once per (theme, locale) at 1440×900 and the
other viewports are captured with `app.setViewport` (live reflow — the same API
the web geometry tests use).

- **Approval (15 states)**: `approval-open` (发布审批 fixture: open card,
  countdown, pause control, risk line, 3 option rows incl. 推荐),
  `approval-paused` (explicit pause → `已暂停 · 剩余` / `Paused · … left`,
  resume control + hint), `approval-typing-paused` (审批输入 fixture: typing
  pauses the server countdown; per-viewport re-taking after blur self-heal),
  `approval-sensitive-masked` (sensitive harness: bullets, toggle 显示输入 /
  Show input, hint 输入内容已掩码 / Input is masked, secret never in texts),
  `approval-sensitive-revealed` (toggle → 隐藏输入 / Hide input, hint 输入内容当前可见 /
  Input is visible now), `approval-batch-partial` (batch harness: q1 locked
  已跳过, q2 answerable, badge 共 2 题 · 剩余 1 题 / 2 questions · 1 remaining),
  `approval-batch-skip` (q2 locked, q1 skippable), `approval-single-skip`
  (single decision: skip control enabled; 跳过 / Skip), `approval-skipped`
  (after pressing skip → answered receipt `已跳过 · 已记录你的选择` / `Skipped ·
  Recorded your choice` + `此决定不可撤销。`), `approval-timeout` (timed-out
  card + `已超时，选项不再可用。`), `approval-cancelled` (`已取消` + `审批已取消。`),
  `approval-readonly` (frozen session: `审批只读` + reason, options disabled),
  `approval-conflict` (answer refused with a real 409 through KeelHttp →
  `approval-conflict` inline refusal `该审批已在其他窗口处理，正在同步最新状态。`),
  `approval-submitting` (answer write never settles → `提交中…` / `Submitting…`,
  options disabled), `approval-answered` (receipt: `由 李娜 于 12月17日 18:02 确认` /
  `Confirmed by 李娜 at Dec 17, 18:02`, no option rows).
- **Model picker (6 states)**: `picker-default` (tenant default in force:
  `未选择 · 使用租户默认` / `Not selected · using tenant default`, 只读 /
  Read-only badge, reset disabled, 4 provider groups / 3+ rows),
  `picker-session` (after choosing a session model: `本会话使用中` / `In use in
  this session`, reset enabled), `picker-tenant` (after reset: tenant default
  badge, reset disabled again), `picker-empty` (`没有可执行的 Provider` +
  `打开模型设置` action, no rows, no registry note), `picker-error`
  (`真实模型暂不可用` note + `技术细节` disclosure, no rows),
  `picker-switch` (`surface-switch-confirm` card: `需要新建会话`, target,
  `取消`/`新建会话并应用`).
- **Context (1 state)**: `context-absent` (status pane at 1440/1280 shows
  only the summed per-run usage fact `用量 输入 2.2k · 输出 268` / `Usage Input
  2.2k · output 268`; no `ContextRing`/`Context` control, no context-usage
  wording, no testID; at 1024/768/390 the pane does not fit and is not mounted,
  no fake pane or ring).
- **TUI terminal cursor**: `shots/audit/tui/tui-approval-cursor-1280-{zh,en}.json`
  — `approval-option-marker-hold` shown after ↓ (`›` glyph + Enter hint
  `↑↓ 选择 · Enter 确认` / `↑↓ select · Enter confirm`), `-approve` marker absent.
  These are the two terminal-only selectors the web matrix cannot cover.

## Non-vacuous assertions (DOM/text/geometry/luminance — no visual PASS claimed)

1. **Per-state chrome text + protocol DOM facts** (each of the 21 web states ×
   zh/en × 5 viewports × 2 themes = 420 checks across 42 assertions): the state's localized text is
   present (zh and en separately), the other locale's chrome words are absent,
   and the state-specific DOM facts hold — e.g. open gives 3 enabled option
   rows + pause control; paused gives resume + hint and no pause; typing-paused
   has a non-empty draft and the typing resume state; sensitive masked has the
   secret in the input value but never in rendered texts, revealed flips the
   toggle label; batch-partial locks q1 (answer chip present, q1 options/skip
   absent) while q2 stays answerable; single-skip has an enabled skip; skipped
   changes text after the skip press and shows the answered receipt; conflict
   changes text after the refused answer and shows the inline conflict; submitting
   changes text after the answer press, shows the spinner word and disables the
   option; answered shows the server actor/time note and no option rows; picker
   default/session/tenant check the current badge label, reset enabled state and
   press changes; empty shows the empty face + action and no rows; error shows
   the registry note and no rows; switch shows the confirmation card.
2. **Press changes** encoded in those facts: pause (paused), skip press
   (skipped), answer press → 409 (conflict), answer press → held write
   (submitting), choose model (picker-session), reset (picker-tenant), reveal
   toggle (sensitive-revealed) — each requires `before != after` text where
   applicable.
3. **Selector coverage** — all 23 web-visible distinct `id:approval-*`
   selectors referenced by the protocol tests are present across the captured
   matrix (`total ids=66` in the approval/picker states), and the two
   terminal-only `approval-option-marker-*` selectors are verified from the TUI
   cell dumps.
4. **light ≠ dark** — 220/220 state × viewport × locale pairs differ in
   luminance and pixels.
5. **zh ≠ en** — 220/220 state × viewport × theme pairs differ in pixels (and
   the chrome words are swapped, proven by assertion 1).
6. **Geometry** — no horizontal overflow (no unclipped visible node crossing
   the window edge; clipped scroll content is excluded) at any viewport for
   440/440 captures, and at 390 for 88/88; the approval card / picker panel lie
   inside the window horizontally at 390 (84/84); approval option rows are
   exactly 56 px at 1280/390 (row height == button height, 24/24 options); the
   picker panel fits every viewport (120/120).
7. **Context absence (honest)** — 20/20 `context-absent` captures scan the
   accessibility labels and layout-tree testIDs with zero ContextRing/Context
   control and zero context-usage wording; the status pane at 1440/1280 shows
   only the summed per-run usage fact; at 1024/768/390 the pane is not mounted.
8. **Coverage** — `sourceDirtyAtCapture=[]`; 7 changed files, all type-1 exempt
   (docs, test-only harness/test, shard manifest); UNCOVERED=0;
   `s3-evidence-template --check` PASS.
9. **Focused TUI suites** (from `--tui-log`): `64 tests: 60 passed, 0 failed, 4
   skipped` — approval-batch/prompt/answered-receipt/visibility, the two
   pixel-layout files, the new `approval-model-ai-elements.tui.test.tsx` (4/4),
   conversation, conversation-i18n, composer-ai-elements, slice5 evidence.
   The 4 skipped are the pre-existing pixel-layout cases that self-skip on the
   terminal grid (they require a pixel-reporting host and time out headless in
   this environment on the clean base too — see Residuals).

## Decisions and Owner as-is rule

- **No sg AI component adopted** (C.4 = keep unchanged; details in
  `../../slice-c-evaluation.md` §4): ApprovalCard/BatchQuestionRow,
  SessionModelPicker and SessionStatusPane stay Keel-owned and unchanged; no
  selector moved, no test edited, no new sg component mounted. Option/action
  buttons already sit on sg-backed kit `Button` (`kit/components/button.tsx:42`
  imports sg `Button`), so no second visual path exists.
- **Approval card protocol** cannot be expressed by pinned sg `Confirmation`
  (`ai.tsx:2442-2505`, status only `pending|approved|denied`), `AskCard`
  (`solid-ai.tsx:1016-1061`, question + 28 pt string-option pills, record face
  has no answer/receipt facts) or `Questionnaire*` (`solid-ai.tsx:1563-1813`,
  wizard with Previous/Next and radio/checkbox roles). Every missing prop/slot
  is listed with file:line in `slice-c-evaluation.md` §1; upstream draft in
  `upstream-requests.md` §2.
- **ModelSelector** lacks controlled open, header/footer/note/empty slots, a
  per-row renderer, per-row effort levels and a confirmation gate; keep the
  picker (`slice-c-evaluation.md` §2; draft §3).
- **ContextRing/Context** not mounted: no authoritative used-context field;
  `RunSummary.tokensIn/out` are per-run totals summed only by the status pane
  (`session-status-pane.tsx:120-135`); the server estimator
  `EstimateContextTokens` (`internal/compaction/tokens.go:254-313`) is not in
  the conversation projection. Draft in `upstream-requests.md` §4.
- **Sources/InlineCitation** not mounted (no structured sources/citations
  fields). Draft §5. **Data-driven components** (Plan/Task/Checkpoint/
  StackTrace/TestResults/FileTree/Terminal/Subagent/TaskNotice/DiffView) not
  mounted; `StepRow` diff only when `ToolCallView` gains a `patch` field. Draft
  §6. Two C.2 asks from earlier slices are already resolved in `sg-v2.4.2`
  (`43fae2a`: `Suggestion` rows/testIDs, `AttachmentMedia` image children,
  `MessageHeader`/`MessageFooter` testIDs) — recorded, no upstream issue needed.
- **Test-only additions** (the only non-doc changes): `cancelled` and
  `conflict` (real 409) scenarios in `approval-conversation.harness.tsx`; new
  `approval-model-ai-elements.tui.test.tsx` (4/4 PASS) pinning the keep-unchanged
  decision, the answered receipt facts, the picker states and the no-fake-context
  absence; `web-tests-shards.json` declares it in shard c (209 files: a=68,
  b=69, c=72).

## Residuals / unreachable

- **Vision limitation (honest)**: the capture environment's vision model
  receives only a text description of a screenshot (no pixels). No visual PASS
  is claimed; the 440 screenshots + 2 TUI cell dumps are in `shots/` for
  human/vision review; every assertion is DOM/text/geometry/luminance based.
- **Pre-existing mixed-language conflict copy (not introduced by Slice C)**:
  the store's decision-conflict sentences are hard-coded Chinese strings
  (`web/src/data/store.ts:5114,5117,5120,5122,5152-5213`), so in the English
  conflict state the inline refusal line reads Chinese while the card chrome is
  English. Kept unchanged; the audit asserts the English chrome and the Chinese
  refusal as-is rather than masking it. `approval.empty.*` locale keys
  (`locales/*.json:2115-2116`) are likewise pre-existing and unused.
- **Pre-existing headless pixel-layout timeout**: `approval-layout.test.tsx`
  and `approval-answered-layout.test.tsx` require a pixel-reporting host; run
  headless in this environment they time out on the clean base `3716ee453`
  (reproduced by stashing this slice's changes; the TUI target self-skips them:
  the 4 skipped cases). Recorded by Slice A as a base issue; not introduced or
  fixed here.
- **Native macOS evidence** not captured in Slice C (Slice D owns it).
- **Single-phase audit** (no before/after pairs): Slice C changed no product
  UI; the diff base..head is docs/tests only. The template `--check` is bound
  to base `3716ee453` and the evidence head with the code commit `6a25f6a5b` as
  its ancestor.
