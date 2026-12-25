# Tasks: keel-sg-round2-adoption (#604 round 2)

> Design-only change (issue #604 round 2; baseline `origin/main`
> `f5c366731987ddf5c71611a0f7d9e5074ad7d32d`; pinned sg `sg-v2.9.1`). A task is
> checked only when its evidence exists in the tree and the gates named on it
> ran. Unchecked tasks are not implemented and MUST NOT be claimed in a PR,
> status report or demo. Slices are independent PRs; each carries its
> changed-file coverage manifest and its own evidence directory under
> `openspec/changes/keel-sg-round2-adoption/evidence/<date>-<slice>/`.
> **No product code exists in this change. Do not archive until every slice
> lands and `openspec validate --strict` is green.**

## 0. Planning and evaluation (this change)

- [ ] 0.1 Verify upstream `sg-v2.9.1` surface against the asked items:
      `decision.tsx:445` (`DecisionCard`, types `:126-372`), `ai.tsx:2708-3028`
      (`ModelSelector` slots), `ai.tsx:584-808` (`MessageScroller` List body),
      `views/ai-chat/command-view.tsx:131` (`AIChatCommandView`),
      `controls.tsx:338` (`GlassShortcutInput`) and `kit/base.tsx:2099`
      (`ShortcutInput`); confirm barrel exports `src/sg/index.ts:48,45` and
      smoke pin `web/src/ui/solid-glass.smoke.test.tsx:250-254`.
      Evidence: `design.md` §1.
- [ ] 0.2 Record Keel baseline facts with verified `file:line`:
      `messages.tsx:1432-2311` (BatchQuestionRow + ApprovalCard),
      `conversation.tsx:76-118,161-282,454-538,659-714` (transcript),
      `model-picker.tsx:59-134,145-277,290-445,450-632`,
      `settings.tsx:7131-7163`,
      `command-palette.tsx:1-38`, `composer-commands.tsx:88,349`,
      `composer.tsx:840-871`, `command-invocation.tsx:78`,
      `packages/chat-surface/src/types.ts:117-189`,
      `store.ts:5110-5225,5301-5307`.
      Evidence: `design.md` §2-§6.
- [ ] 0.3 Recount the approval invariant at `f5c366731`: 6 files / 28
      declarations / 95 `expect(` / 82 `id:approval-*` selector occurrences /
      19 distinct selector literals; plus `approval-model-ai-elements.tui.test.tsx`
      4/41/25; all `approval-` test files 15 / 170 tokens / 146 selectors / 33
      distinct. Evidence: `design.md` §2.1 last row, §7.2.
- [ ] 0.4 Record per-surface verdicts (A adopt in slices S1-S3; B keep now +
      dialog ask; C keep now + ListRef/initial-offset ask; D not adopted; E not
      adopted) and the three upstream draft asks in `design.md` §7.4.
      Evidence: `design.md` §2.2, §3, §4, §5, §6, §7.
- [ ] 0.5 Validate: `openspec validate keel-sg-round2-adoption --strict` =
      valid; `node site/scripts/check-citations.mjs` = `CITATIONS OK (1508)`;
      `node scripts/web-tests-shards.mjs --check` unaffected; `git diff --check`
      clean. Evidence: PR body validation section.

## 1. S1 — DecisionCard probe harness + mapping adapter (no product switch)

- [ ] 1.1 Add a harness that mounts `DecisionCard` from
      `web/src/ui/solid-glass.ts` (one door) with a pure adapter mapping
      `DecisionView` (`packages/chat-surface/src/types.ts:146-189`) to
      `DecisionCardProps`: `status`, `deadline`, `paused`/`pausedAt`,
      `adjusting`/`canAdjust`, `questions`/`answers` → `DecisionAnswerRecord`,
      `options`, `allowFreeText`, `sensitive`, `skipAllowed`/`canSkip`,
      `readOnly`/`readOnlyReason`, `conflict`, `submitting`, `receipt`,
      `activeOptionId`, and `labels` from the 57 `approval.*` locale keys
      (`web/locales/zh-CN.json:2074-2121,2291-2293,2322,2351-2352,2925-2927`).
      No Keel paint overrides (`scripts/sg-no-style-override.mjs` clean for
      the new file).
- [ ] 1.2 Render every protocol state in the harness (open, paused,
      typing-paused, sensitive masked/revealed, batch partial, skipped,
      readOnly, conflict, submitting, timeout, cancelled, answered with/
      without receipt facts) and record a delta table: DecisionCard testIDs
      (derived from `prefix = testID ?? "decision-card"`, `decision.tsx:455`)
      vs the 33 distinct `approval-*` selectors; copy differences (paused +
      remaining two pills, static sensitive hint, terminal body absent);
      geometry differences (13 pt prompt, chevron marker, receipt block).
- [ ] 1.3 Record host-side behaviours that remain unchanged or need wiring:
      terminal keymap + cursor index + Enter (`messages.tsx:1660-1708,1835-1841`),
      root wrapper id, answered chip, `maxLength` 2000, plain/sensitive
      placeholders, `canBatch` gate.
- [ ] 1.4 Keep `web/src/screens/messages.tsx` untouched; run the existing
      approval suite unchanged and record green.
- [ ] 1.5 Evidence: `evidence/<date>-s1/report.{json,html}`, coverage
      manifest `UNCOVERED=0`, script-generated.

## 2. S2 — Single-question switch behind a no-paint host wrapper

- [ ] 2.1 Add the no-paint host wrapper + prefix seam so root is
      `approval-card` while children carry `approval-*`; either an upstream
      `rootTestID`/`prefix` exists or the wrapper supplies the missing ids
      as layout/a11y attributes (no repaint of sg internals).
- [ ] 2.2 Map single-question states to `DecisionCard`: deadline badge text
      (`已暂停 · 剩余 m:ss` / `剩余 m:ss` / `Expired` fallback), `onExpire`
      → store timeout, pause/resume control as `deadlineControl` slot with
      label+hint, typing-pause via `pauseOnTyping` + `onAdjustDeadline`
      (record the `void` return gap and its workaround/blocker).
- [ ] 2.3 Terminal body sentence (`approval-timed-out` "已超时，选项不再可用。",
      `approval-cancelled` "审批已取消。") and English single-line parity kept
      (host wrapper or Owner residual).
- [ ] 2.4 Answered chip: keep the shrink-to-fit chip and 390/1280 geometry
      (`approval-answered-layout.test.tsx:51-107`) via host wrapper, or record
      an Owner residual and migrate that test explicitly.
- [ ] 2.5 Question typography: record 20 pt (`conversation.tui.test.tsx:251`)
      vs DecisionCard 13 pt (`decision.tsx:1194`) as an Owner residual if the
      visual delta is accepted, else keep and add the upstream ask.
- [ ] 2.6 Migrate the approval suite selectors explicitly (or alias them) and
      keep all 28 declarations / 95 `expect` green; add cases for adjust
      refusal (no `pausedByTyping` clear on refused write) and unmount while
      `adjusting` is true.
- [ ] 2.7 Evidence: `evidence/<date>-s2/` with before/after shots at
      1440/1280/1024/768/390 × light/dark, `UNCOVERED=0`.

## 3. S3 — Batch mode + terminal cursor keymap + cleanup

- [ ] 3.1 Map batch `questions[]` + controlled `answers` (option/text/skip
      with `label` display summary) and `remaining` (`labels.remaining`),
      including the harness "single" scenario (`questions:[q1]` →
      single-mode props) and the `canBatch` capability gate.
- [ ] 3.2 Map skip gating (`skipAllowed` card + per-question, `canSkip`,
      `onSkip`), per-question free text (`-input-<qid>`, `-submit-<qid>`)
      and per-question skip (`-skip-<qid>`).
- [ ] 3.3 Wire terminal keymap: host owns up/down/left/right/enter
      (`messages.tsx:1835-1841`) and computes cursor from recommendation →
      first; pass `activeOptionId`; handle `onActiveOptionChange` to survive
      row unmount/settle (`decision.tsx:489-501`); resolve the marker delta
      (`›` glyph + `approval-option-marker-<id>` vs `-cursor` chevron icon).
- [ ] 3.4 Cross-session unmount resume keeps its own `sessionId` and respects
      in-flight adjust (record as gap if still not expressible after S2).
- [ ] 3.5 Delete old single/batch markup in `messages.tsx`; remove dual render
      paths; keep kit-backed primitives only in host layout.
- [ ] 3.6 Full approval suite green after explicit selector migration; English
      walk (`conversation-i18n.tui.test.tsx:69-83,114-137`) green; native chat
      evidence (`native-chat.test.tsx:245-260`) refreshed.
- [ ] 3.7 Evidence: `evidence/<date>-s3/` with full matrix, `UNCOVERED=0`.

## 4. S4 — Model picker probe (blocked on upstream dialog composition)

- [ ] 4.1 Record the 268 pt popover (`ai.tsx:2914`), hardcoded 26 pt trigger
      (`:2882-2912`), flat `models` list (no provider groups) and global
      effort row (`:2987-3023`) as the reasons the session picker is kept.
- [ ] 4.2 If upstream ships a dialog composition / trigger / group / per-row
      effort seams: build a probe harness mapping `PickerModelRow`/`PickerGroups`
      needs (session vs tenant header, reset footer, loading, registry note,
      empty + settings action, per-model reasoning radio, current badge,
      surface-switch confirm card) and preserve `session-model-picker`,
      `session-model-chip`, `picker-*`, `model-registry-note`,
      `model-picker-empty` ids.
- [ ] 4.3 Keep picker tests green (`conversation.tui.test.tsx:317-346,477-528`,
      `conversation-i18n.tui.test.tsx:85-100`,
      `approval-model-ai-elements.tui.test.tsx:129-184`,
      `app-shell-s2a.tui.test.tsx:265,283,326`, `native-header.test.tsx:74-78`,
      `native-floating.test.tsx:248-251`).
- [ ] 4.4 Evidence: only if a probe PR exists.

## 5. S5 — MessageScroller virtualized List body probe harness

- [ ] 5.1 Mount `MessageScroller` with `items`/`renderItem`/`keyExtractor`/
      `estimatedItemSize={160}`/`contentStyle` in a dedicated harness around
      `RowCell` (not the product path yet); document the internal `ListRef`
      (`ai.tsx:803`) and `testID + "-list"` (`:784`) behaviour.
- [ ] 5.2 Measure the 1,000-message mounted-row window (expect ≤64; capture
      the 5 viewports) and compare to Keel `List` counts 30/30/27/24/21
      (evidence `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/2026-12-24-a/README.md:95-97`).
- [ ] 5.3 Probe follow/pause + `onScroll` facts driving veil/overflow, jump
      label `回到底部`; record gaps for per-session restore, embed
      `initialScroll`, keyboard Home/End/PageUp/PageDown/focus entry, dock
      jump location and terminal `scrollbar={false}`.
- [ ] 5.4 Keep the product `List` unchanged; do not switch until the ListRef/
      initial-offset seam exists upstream.

## 6. S6 — Upstream follow-up asks (drafts only; not filed here)

- [ ] 6.1 DecisionCard ask: root/prefix testID split + per-option/per-question
      testID factories; `onAdjustDeadline` result and unmount defer while
      adjusting; terminal body slot; merged paused/remaining label; `maxLength`
      and per-mode placeholder; skip/readOnly parity.
- [ ] 6.2 ModelSelector ask: dialog composition (or trigger/renderGroup/
      renderRowEffort/width seams).
- [ ] 6.3 MessageScroller ask: expose `ListRef`/`scrollToOffset`/
      `initialOffset`; keep caller testID on the List; forward `focusable`/
      `focusStyle`/`accessibilityHint`/`scrollbar`.
- [ ] 6.4 Parent/Owner files issues in `jixoai/nsh-solid-glass`; link back in
      this change. Evidence: issue URLs appended to `design.md` §7.4.

## 7. S7 — Close-out

- [ ] 7.1 All slices above delivered and evidence committed; no open P0/P1.
- [ ] 7.2 `openspec validate keel-sg-round2-adoption --strict` valid;
      `site` citations gate unchanged (openspec docs not scanned:
      `site/scripts/check-citations.mjs:55-60`).
- [ ] 7.3 Archive only after all slices land (this change archives its delta
      spec `solid-glass-round2-adoption` into `openspec/specs`); not in this
      PR.

## 审查门禁（交付前必须全勾；缺一不得声称「完成」）

- [ ] **A 设计诚实性**：每条 verdict 有 sg 与 Keel 双端 `file:line` 证据；
      as-is 不可行处不宣称可采纳；未验证的窗口计数/复制细节显式标注。
- [ ] **B 不变量**：approval 6 文件 28/95/82 计数、picker 测试、transcript
      测试在 `f5c366731` 上未改；本 change 仅写
      `openspec/changes/keel-sg-round2-adoption/`。
- [ ] **C 合规**：`openspec validate --strict` valid、`git diff --check` 干净、
      未改 submodule gitlink/theme/nsh pin、未归档、未合并、PR 只含 `Refs #604`。
- [ ] **P0/P1 清零**；P2 已记录去向。
