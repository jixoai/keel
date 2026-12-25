# Tasks: keel-ai-elements-adoption (#604)

> Design-only change (Owner 2026-12-23, issue #604). A task is checked only
> when its evidence exists in the tree and the gates named on it were run.
> Unchecked tasks are not implemented and MUST NOT be claimed in a PR, status
> report or demo. Slices are independent PRs; each carries changed-file
> coverage and evidence under
> `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-<slice>/`.
> **Do not duplicate #601** (timestamps/loading), #602 (floating shell),
> #603 (header buttons), or issue #38 (superseded; closed at Slice D).

## 0. Planning and contract freeze (this change)

- [x] 0.1 Read issue #604, Owner quote, #38, #601 scope; record baseline
      `origin/main` `4b2d5efc`, pin `sg-v2.2.0`
      (`731782b05e6abdec38ca6fd8d95dec727470655e`), `solid-glass.ts:20-24`
      ("AI/effects not mounted").
- [x] 0.2 Inventory sg AI kit (`src/sg/kit/ai.tsx`, `solid-ai.tsx`, tests,
      fixtures, `INTEGRATION.md:614-635`, `research/solid-glass-ai-parity.md`)
      and Keel chat surfaces (`conversation.tsx`, `messages.tsx`,
      `message-markdown.tsx`, `composer.tsx`, `attachment-row.tsx`,
      `model-picker.tsx`, `session-status-pane.tsx`, `embed/chat-view.tsx`,
      `session-freeze.tsx`, `command-invocation.tsx`, plugin/MCP slots).
      Evidence: `design.md` §§1–2.
- [x] 0.3 Write surface-by-surface mapping with adapt/keep/gap classes,
      region selectors and gap/upstream asks.
      Evidence: `proposal.md` §§1–3, `design.md` §2–3.
- [x] 0.4 Record slice plan (A transcript rows/reasoning/tools; B composer/
      attachments/welcome; C approval/model/context/gaps; D evidence/review/#38),
      dependency on #601 and merge order (#603 → #601 → #602 → #604).
      Evidence: `proposal.md` §4, `design.md` §4, §6.
- [x] 0.5 Planning docs committed on branch `docs/plan-floating-ai` and PR
      opened docs-only with `Refs #604 #601 #38`; no product code, no pin
      change, no merge.
- [x] 0.6 Spec delta written as ADDED requirements with scenarios in
      `specs/client-shell/spec.md` (rows/reasoning/tools/markers, markdown +
      virtualized list, loading glyph after #601, composer/attachments/welcome,
      approval + model picker exemptions, no fabricated data components) and
      validates with `openspec validate keel-ai-elements-adoption --strict`
      (exit 0). Archive only after all slices are delivered.

## 1. Slice A — transcript rows, reasoning, tool work, dividers, loading glyph

### A. Rows and message shell

- [x] A.1 `UserInputRow` (`messages.tsx:150`) → sg `Message`/`MessageContent`/
      `BubbleGroup`/`Bubble`/`BubbleContent` + `MessageFooter`; keep
      attachments above, guide/downgraded Badges, copy/time footer,
      `TextView` user text, `input.consumed/pending/inert` state and all
      accessibility labels.
- [x] A.2 `AssistantHeader` (`messages.tsx:857`) → `MessageHeader` +
      `MessageAvatar icon="sparkles"` (spark→sparkles map); assistant answer
      row wrapped in `Message`/`MessageContent`; markdown body stays
      `MessageResponse` (`nsh/base TextView`, `chat-markdown` spec).
- [x] A.3 `ReasoningBlock` (`messages.tsx:260`) → sg `Reasoning`
      (`ai.tsx:1841`): localized `title`/`streamingDescription`/
      `durationLabel` from `conversation.thinking.*` (no raw English or
      seconds mixing; when `durationLabel` is set, `duration` omitted),
      controlled `open`/`onOpenChange` with per-segment keys,
      `testID=reasoning-<turn>-<segment>` (press by label if sg puts the id on
      the line), `accessibilityLabel=t("conversation.thinking.a11y")`, body
      `MessageResponse compact`; `expandedThinking` prune of dead keys not
      required but record memory if segments grow.
- [x] A.4 `ToolRow` (`messages.tsx:386`) → sg `Tool` (`ai.tsx:1929`):
      `title`, `status` (`toolTone`: done→done, failed→error, running→running;
      `denied` is not a ChatView state), `description` (`formatArgs` +
      duration), `input` (`argumentBody`), `output` (`resultText`, MCP
      indexed text first), `inputLabel`/`outputLabel` from
      `conversation.tool.args`/`.result`, `statusLabels` for
      running/done/failed requires NEW zh-CN/en locale keys (existing
      `conversation.tool.*` has no status words and no `denied`; no English
      defaults may show), children = `PluginToolRendererSlot` + `McpAppSlot`
      + waiting text (`conversation.tool.waiting`); `defaultOpen` for
      `hasPluginToolRenderer`; `testID=tool-<id>`; record input/output order
      as accepted sg order delta, and record the failed-result error tone as
      an accepted delta + upstream ask: the old ToolRow colored
      `props.call.error` result text with `color.danger`, while pinned sg
      `Tool`/`CodeBlock` has no error-tone prop (fixed foreground) and no sg
      style override is added — the failed state stays marked by the sg error
      status word/icon and the group "N 个失败" count. Keep result text
      fallback rules (1400 preview) and the failed status word/icon.
- [x] A.5 `ToolGroup` (`messages.tsx:520`) and `ToolFamilyGroup` (:482) → sg
      `Trace` (`ai.tsx:1645`) for the folded group/family line with sg `Tool`
      rows (or `StepGroup`/`StepList`/`StepRow` when all calls are plain
      steps), `title`=`summarizeCalls`/`familyLabel`, `description`=
      `familyDetail`/count, `icon`=`FAMILY_ICON`/family icon, `status` from
      failed/running; default collapsed preserved for ordinary groups
      (`conversation.tui.test.tsx:137-159`), plugin-rendered opens by default;
      `activity-group-<segment>` testID; `conversation.tool.preparing` waiting
      body; `tool-families.ts` remains the grouping source.
- [x] A.6 `CompactionRow` (`messages.tsx:834`) and guide divider (:1283) →
      sg `Marker` (legacy divider form) with existing labels + note text.
- [x] A.7 `ActionLine`/`CopyPress` (`messages.tsx:971,931`) → `MessageFooter`
      with kit Button copy/retry and #601 timestamp; preserve hover/always-
      visible modes, copied state, touch targets; no duplicate spinner logic
      (#601 owns running indicator visibility).
- [x] A.8 Running indicator presentation (from #601's bottom line/spinner):
      use sg `StatusGlyph`/`DotLoader`/`TurnStatus`/`RollingNumber`
      (`solid-ai.tsx:516,1123,655,560`) for the glyph/loader; localize
      `label`; omit `since` unless elapsed formatting is localized (sg
      `formatDuration` is English seconds); reduced motion honored. Do not
      alter #601 tests' visibility/timestamp assertions except selector moves
      listed in the PR.
- [x] A.9 Keep/verify untouched: `RunSummaryRow`, `TurnErrorBanner`,
      `OfflineBanner`, `InlineError`, `RetryPress`, `ExternalRunRow`,
      `ExternalEventRow`, `PluginMessagePartSlot`, `McpAppSlot`,
      `ApprovalCard` (Slice C), `GuideWaitingRow`, `EmptyConversation`
      (Slice B), `CommandInvocationRow`, `FrozenBanner`/`FrozenQueue`,
      `conversation-viewport`/`List`/top collar/composer dock. `WorkActivityRail`
      (`messages.tsx:570`): decide drop vs layout-only wrapper from light/dark
      evidence (sg Reasoning/Trace carry their own visual); record decision.

### B. Tests and evidence

- [x] A.10 Update/extend tests whose structure or selectors move; list every
      moved selector in the PR: `message-markdown.test.tsx` (reasoning test
      `:60-79`, turn row streaming `:81-136`), `conversation.tui.test.tsx`
      (tools folded/expanded `:137-160`, running/queue/stop `:286-316`,
      i18n labels in `conversation-i18n.tui.test.tsx:34-55`), `App.tui.test.tsx`
      (`:137-160`, `:778`), `message-markdown.harness.tsx`,
      `oar-run.harness.tsx`. Keep every selector from design §2's list or
      record its replacement; no test deleted without a replacement assertion.
- [x] A.11 Gates: `nsh check` (`web`, `web/kit`, apple), `nsh test --target
      tui` (conversation/App/approval suites), `nsh test --target web`
      (`conversation.web.test.tsx`, `conversation.mounts.test.tsx` for the
      1,000-message window), `nsh test src/screens` focus suites,
      `solid-glass-imports`, `kit-disposition` (unchanged),
      `sg-no-style-override`, `gen-registry --check`, `pages-coverage --check`,
      `preview-boundary`, `web-tests-shards --check`, `lint-solid-glass`,
      `git diff --check`, `check-citations`.
- [x] A.12 Evidence: script-generated bundle at
      `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-a/` with
      matrix 1440/1280/1024/768/390 × light/dark × zh (en chrome states) over
      fixture sessions (发布审批, 并行工具检查, 发布准备周报, 1000 条消息, 空会话),
      states: empty/welcome, running/streaming, thinking, tool group folded/
      open, family folded/open, tool running/done/failed (ChatView never
      emits `denied`), plugin/MCP tool child, settled+run summary,
      error/offline; non-vacuous assertions
      (component present text + before/after press changes + light≠dark +
      zh≠en where chrome differs), `s3-evidence-template --check` PASS,
      `UNCOVERED=0`, `sourceDirtyAtCapture=[]`, base/codeCommit recorded.
- [x] A.13 Review A/B/C (security/functional/visual) from parent; P0/P1 zero;
      Owner as-is cited (no sg paint overrides; layout-only wrappers listed).
      Evidence: independent review delta MERGE on head `3a5209871`, P0/P1 zero,
      PR CI 10/10 (run 51525934937), Owner #604 as-is cited; merged as
      `bccd2aff3` (#627).

## 2. Slice B — composer controls, attachments, welcome suggestions

- [x] B.1 `composer.tsx`: wrap the toolbar controls row with sg
      `ComposerFooter` + `ComposerFooterEnd` (`solid-ai.tsx:213,236`) keeping
      existing kit buttons, mode `Tabs`, hint, stop/send and their testIDs
      (`composer-surface`, `composer-input`, `composer-attach`,
      `composer-mode`, `composer-mode-queue`, `composer-mode-guide`,
      `composer-stop`, `composer-send`, `composer-hint`); `ComposerPick`
      evaluated for mode select (not required if `Tabs` contract stays; record
      decision); keep RichEditor/Input, queue card, commands, completion,
      draft restore, touch targets (`conversation.web.test.tsx:476-508`).
- [x] B.2 Pending attachment chips (`composer.tsx:813-833`) → sg `Tag`
      (`solid-ai.tsx:1182`): icon, name, `onRemove` with localized
      `removeLabel`, testID per chip; keep `composer.attachmentsA11y` /
      `composer.attachmentA11y` / `removeAttachmentA11y` labels; no upload
      progress until a real state exists.
- [x] B.3 `AttachmentRow` (`attachment-row.tsx:88`) → sg `Attachment` family:
      `Attachment` root with `state` mapping (ready→done, loading→processing,
      forbidden/error→error, terminal face stays child), `AttachmentContent` +
      `AttachmentTitle` + `AttachmentDescription` (name/size/mime),
      `AttachmentActions`/`AttachmentAction` or kit Button for download,
      `AttachmentTrigger` for open if a whole-card press exists; keep
      thumbnail as Keel Image/Skeleton block outside `AttachmentMedia`
      (sg `AttachmentMedia` renders no children — task C.4 upstream ask),
      keep `attachment-<id>`, `attachment-state-loading/forbidden/error/
      file-forbidden`, `attachment-thumb-pending/failed`, `attachment-delivery`,
      `attachment-terminal-face` and `PluginAttachmentPreview`.
- [x] B.4 `EmptyConversation` (`messages.tsx:2389`): suggestion rows → sg
      `Suggestion` (`ai.tsx:2708`) with `onSelect` prefill; resolve touch size
      (56 pt rows / 44 pt mobile floor) via layout-only wrapper or upstream
      prop, keep `conversation-welcome`, `conversation-welcome-title`,
      `conversation-welcome-suggestion-N` testIDs (wrapper if sg lacks
      per-item testID); `QueuePanel` (`messages.tsx:2336`): remove dead code
      if no caller/test depends, else record TODO.
- [x] B.5 Tests: `conversation-welcome.layout.test.tsx`,
      `conversation-queue-preview.tui.test.tsx`,
      `conversation.web.test.tsx:511-540`, `composer-*`, `attachment-row`
      harness/tests, `App.tui.test.tsx:137-160`; update selectors explicitly;
      keep prefill-never-send behavior.
- [x] B.6 Evidence: composer/attachments/welcome states matrix (queue card +
      guide mode + mode tabs, attachment loading/ready/forbidden/error/
      terminal, welcome default + pressed prefill, light/dark × zh/en ×
      viewports 1440/1280/1024/768/390) with non-vacuous assertions
      (attachment remove changes list, suggestion prefills input without
      sending, queue mode switch, touch size≥44 at 390), template `--check`
      PASS, gates as A.11.

## 3. Slice C — approval card, model picker, context/sources and gaps

- [x] C.1 Write the protocol-vs-component evaluation note (design §3):
      `Confirmation`, `AskCard`, `Questionnaire*` vs Keel ApprovalCard states
      (deadline, pause/resume, typing-pause self-heal, sensitive mask/reveal,
      free-text, batch locking, skip, recommendation, readonly, conflict,
      timeout, cancelled, answered receipt) and list every missing prop/slot.
      No component replacement unless an upstream capability is pinned.
      Evidence: `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/slice-c-evaluation.md`
      §1 (states matrix + missing props/slots with file:line; chosen over
      appending to design §3, which now links here).
- [x] C.2 Write upstream request texts (draft in evidence/report, link as
      issue bodies when an upstream repo issue is opened by the owner):
      virtualized `MessageScroller`/List adapter; `Confirmation`/decision card
      protocol extensions or new `DecisionCard`; `ModelSelector` slots
      (header/footer/note/renderOption/controlled open) for session-vs-tenant
      picker; `AttachmentMedia` children/image; `Suggestion` touch size and
      per-item `testID`.
- [x] C.3 Data-gap requests recorded without inventing facts: context usage
      (`contextUsage {used,window}` or per-run context tokens), structured
      `sources[]`/`citations[]`, data-driven plan/task/checkpoint/stack/
      test/file/terminal/subagent/notices/diff (evaluate `StepRow` diff when
      `ToolCallView` gains a patch field). Confirm `ModelSelector` adoption
      decision (keep picker now; revisit when slots exist) and `ContextRing`/
      `Context` absence honest state (no fake ring).
- [x] C.4 Safe sub-piece adoption only if it keeps full protocol tests green:
      e.g. option rows/buttons using sg-backed kit components or `AskCard` for
      record-only answered state if it preserves all 129 approval selector
      assertions; else record "keep unchanged" with evidence. Update
      `approval-*` tests only for selector moves explicitly listed.
      Evidence: `slice-c-evaluation.md` §4 — keep unchanged, zero selector
      moves; measured 6 approval files (28 tests / 95 expect / 82 id: refs) and
      132 `approval-*` tokens / 110 `id:approval-*` refs / 25 distinct selectors
      across 12 test files (the task's "~129" is not exactly reproducible);
      new `approval-model-ai-elements.tui.test.tsx` 4/4 PASS.
- [x] C.5 Evidence: approval state matrix (open, paused, typing-paused,
      sensitive masked/revealed, batch partial, skipped, timeout, cancelled,
      readonly, conflict, submitting, answered receipt) × light/dark × zh/en
      × viewports; model picker states (default/empty/error/surface-switch
      confirm/current-tenant); context ring not mounted (absent, truthful);
      template `--check` PASS; gates as A.11.
      Evidence: `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/2026-12-24-c/`
      (single-phase audit, code `6a25f6a5b`: 22 states × 5 viewports × light/dark
      × zh/en = 440 captures + 2 TUI cursor dumps, 63 assertions 0 failed,
      UNCOVERED=0, `sourceDirtyAtCapture=[]`; `s3-evidence-template --check`
      PASS; README/report.json/report.html/coverage.json).

## 4. Slice D — evidence, gates, native, issue #38 closure

- [x] D.1 Script-generated final evidence across A–C: matrix light/dark ×
      locale × 1440/1280/1024/768/390; states list from design §5; coverage
      bound to real diff; `UNCOVERED=0`; `sourceDirtyAtCapture=[]`;
      `s3-evidence-template --check` PASS on final head; report.html/json.
      Evidence: `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/2026-12-25-d-final/`
      — 896 captures (product 372 = 186 before + 186 after; harness 84;
      Slice C audit 440) + 6 native shots + 2 TUI cursor dumps + 2 terminal
      cell dumps; 339 assertions 0 failed; UNCOVERED=0; 2259 changed files
      (6 visual, 2253 exempt); `sourceDirtyAtCapture=[]`;
      `s3-evidence-template --check` PASS; report.html renders every capture.
      Recaptured at the fixed code commit `dd34ff33ae` (P1-D-01 768 px fix + action-line
      wrap, failing-first tests): after build repackaged and product matrix, harness,
      TUI dumps, Slice C audit and native shots recaptured; before build unchanged
      (`6c6506602`). P2-D-01 content-in-card geometry assertions added (on-screen
      assistant overflow, transcript text max vs card inset edge) for every product
      screen × viewport and en 1280/768, plus 14 explicit 768 zh + 2 en 768 wrap
      pairs. Clean-checkout `--recompute` from the committed branch head: 0 failed.
- [x] D.2 Gate transcript: `nsh check` (web, kit, apple), `nsh test --target
      tui`, `nsh test --target web` (conversation.web + geometry),
      `nsh test` kit/web, `solid-glass-imports`, `kit-disposition`,
      `sg-no-style-override`, `gen-registry --check`, `pages-coverage --check`,
      `preview-boundary`, `web-tests-shards --check`, `lint-solid-glass`,
      `git diff --check`, `check-citations` (1506), `openspec validate
      keel-ai-elements-adoption --strict` with spec delta.
      Evidence: `evidence/2026-12-25-d-final/logs/` (`gates/*.result` + `gates/*.log`
      + `tui.log`/`tui.done`, 28/28 gates exit 0 at code `dd34ff33ae`, every row
      `commit=`; re-run from the fixed commit; raw `.log` files force-added to git
      (root `.gitignore` `*.log` untouched); `gates.sh` + sibling `tui-full.sh`;
      TUI full suite `✓ 1634 tests: 1615 passed, 0 failed, 19 skipped (37m 51s)` (2273s); web-tests-shards
      211 files a=69 b=70 c=72; `check-citations` 1508; `openspec validate
      keel-ai-elements-adoption --strict` via `bunx --bun @fission-ai/openspec`: valid).
- [x] D.3 Native run if target available (macOS): chat transcript/reasoning/
      tool/composer/attachment/approval states captured; else documented residual.
      Evidence: `web/src/screens/native-chat.test.tsx`; macOS `nsh test --target
      macos` 4/4 passed at `dd34ff33ae` (`✓ 4 tests: 4 passed, 0 failed (32.7s)`); 6 PNGs in
      `evidence/2026-12-25-d-final/shots/native/` hash-bound in `report.json.native`
      (768 shot wraps inside the card after P1-D-01); run log
      `logs/native-macos.log`; Windows/Mica not captured (`DOCUMENTED_NOT_CAPTURED`).
- [x] D.4 Independent A/B/C reviews: A security/red-team (no sg paint
      override, one door, no permission/route/state regression, no testID
      smuggling); B functional/link (each button/press → real state change →
      UI reflects; five states; queue/guide, copy, retry, approval answer,
      attachment download/remove, suggestion prefill, model picker, 1000-msg
      scroll); C visual/device (states×themes×viewports, contrast AA, no
      overflow, no mixed-language chrome, sg components as-is). P0/P1 zero;
      P2 backlog; defect table filled.
      Evidence: independent A/B/C reviewer on PR #638 round 1 (head `77002024f`)
      → A PASS · B PASS · C FAIL: P0 0 · P1 2 (`P1-D-01` 768 px transcript
      clipping, `P1-D-02` raw logs untracked + documented `--recompute` failed)
      · P2 1 (`P2-D-01` overflow assertions could not see card-clipped text)
      · P3 9. Fixed in `dd34ff33a` (messages.tsx layout-only stretch wrapper +
      RunSummaryRow/ActionLine wrap; failing-first 768/1440 geometry tests) and
      the recaptured bundle `e156c9eaa` (logs force-added, clean-checkout
      `--recompute` 0 failed, block 9b content-in-card assertions, P3s). Delta
      confirmation on `e156c9eaa`: **MERGE — P0 0 · P1 0 · P2 0 · P3 5**
      (doc/hygiene notes; P3-1/2 tasks numbers fixed in the closing commit,
      P3-3 PR body commit count fixed, P3-4 partial generic proofs recorded as
      residual, P3-5 phase-product.json listed in README). Defect table:
      `evidence/2026-12-25-d-final/review-handoff.md` §3 + round-1/round-2
      verdicts; 2 P1 fixed with commits, P2 all folded into the fixed bundle,
      P3 non-blocking.
- [x] D.5 Close issue #38 with a disposition comment linking #604 and
      mapping each #38 bullet (tool cards → Slice A; message actions →
      Slice A/#601; auto-scroll → already delivered in main List, scroller gap
      recorded; markdown P2 → `chat-markdown` delivered; sources → data gap;
      native → D.3) — no parallel implementation.
      Evidence: posted on #38 (`#issuecomment-8062553039`) and #38 closed 2026-12-25; text from `evidence/2026-12-25-d-final/issue-38-comment.md` (sg-v2.4.2 line numbers, real chat-markdown headings, mounted-row source).
- [x] D.6 PR body cites Owner 2026-12-23, `sg-v2.2.0`, baseline `4b2d5efc`,
      `Refs #604 #601 #602 #603 #38`, evidence paths, validation output; after
      merge archive this change (with Slice A's spec delta) and close #604
      only when all slices delivered.
      Evidence: PR #638 body (owner `2026-12-23`, `sg-v2.2.0`, baseline
      `4b2d5efc`, `Refs` only, no closing keywords; `closingIssuesReferences`
      empty verified) squash-merged as main `a26fd4a5e`; #38 disposition
      comment posted (`#issuecomment-8062553039`) and #38 closed before merge;
      this archive PR moves the change to
      `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/` and
      syncs the `client-shell` delta (8 ADDED requirements) into
      `openspec/specs/client-shell/spec.md`; #604 closes on that merge.

## 审查门禁（交付前必须全勾；缺一不得声称「完成」）

- [x] **A 安全红队**（独立子代理）：无 sg 样式覆盖/第二导入门；无路由/权限/状态归属回归（消息归属、会话切换、readOnly、embed 边界）；无敏感值泄漏（审批敏感字段、附件权限）；`solid-glass-imports` + `kit-disposition` 绿。
  - 证据：`openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-<slice>/report.json`（A 轴段）
  - 状态：独立 A 轴复核 PASS（PR #638 round 1 `77002024f`；round-2 delta `e156c9eaa` 确认修复：P0 0 · P1 0）；门禁 `solid-glass-imports` / `kit-disposition` / `sg-no-style-override` 全绿（28 gates）。
- [x] **B 功能与链路红队**（独立子代理）：transcript/reasoning/tool/group/composer/attachments/approval/model picker 逐项「点击/输入 → 真实状态变化 → UI 反映 → 失败可读」；运行/流式/思考/工具/审批/完成/错误/空 五态齐备；1000 条消息仍受窗；队列/引导/停止/复制/重试/附件/预填不回归。
  - 证据：`openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-<slice>/report.html`（B 轴段）
  - 状态：独立 B 轴复核 PASS（PR #638 round 1 `77002024f`；round-2 delta `e156c9eaa` MERGE）；339 断言 0 失败，TUI 1634/1615/0/19。
- [x] **C 视觉与设备红队**（独立子代理）：1440/1280/1024/768/390 × 明暗 × zh/en 截图；sg AI 组件原样（无 paint 覆盖）、对比度、无溢出、无混语；before/after UNCOVERED=0。
  - 证据：`openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-<slice>/report.html`（C 轴段）+ shots/
  - 状态：C 轴 round 1 FAIL（P1-D-01 768 裁剪）→ `dd34ff33a` 布局修复 + 失败先行几何测试 + 重采 → round-2 delta MERGE（像素扫描 edgeBrightRows=0、transcriptTextMaxRight ≤ 744、native 768 margin 62 px）；UNCOVERED=0，`visionLimitation` 保留。
- [x] **P0/P1 清零**；P2 已进 backlog 并标注去向
  - 状态：P0 0 · P1 0 after round-1 fix + delta confirm on `e156c9eaa`; P2: `P2-D-01` fixed in the recaptured bundle (block 9b content-in-card assertions); 2 P1 (P1-D-01/P1-D-02) closed in `dd34ff33a`/`e156c9eaa`; 剩余 P3 5 项记录于 review-handoff §3（非阻塞）。
- [x] 缺陷分级表已回填（P0/P1/P2 数量、修复提交、豁免理由）
  - 状态：P0 0 · P1 2 round-1 (P1-D-01 768 clip, P1-D-02 logs/recompute) both fixed in `dd34ff33a`/`e156c9eaa` and delta-confirmed MERGE (P0 0 · P1 0 · P2 0 · P3 5) · P2 1 (`P2-D-01`) fixed in the recaptured bundle; defect table rows and fix commits in `evidence/2026-12-25-d-final/review-handoff.md` §3 + §5.
