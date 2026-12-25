# Design: keel-sg-round2-adoption (#604 round 2)

Status: **design-only evaluation**. No task in `tasks.md` is checked; adoption
lands in later slice PRs with their own evidence. Baseline: `origin/main`
`f5c366731987ddf5c71611a0f7d9e5074ad7d32d`; pinned sg `sg-v2.9.1`
(`0f81a895f291e80035dde23b0dcf1e4405307335`, submodule
`third_party/nsh-solid-glass`); nsh 0.11.0. All `file:line` anchors below were
verified against that baseline (`third_party/nsh-solid-glass/...` refers to the
pinned submodule at `0f81a895`).

## 1. Verified upstream surface at `sg-v2.9.1`

| Surface | Where (sg source) | What it adds | Upstream release |
| --- | --- | --- | --- |
| `DecisionCard` | `third_party/nsh-solid-glass/src/sg/kit/decision.tsx:445`; types `:126-372`; barrel `src/sg/index.ts:48` | Host-owned protocol card: status `open|answered|timeout|cancelled` (`:126`), deadline clock, pause/resume + typing-pause self-heal, sensitive mask/reveal, free text, 56 pt option rows (`:81-82,765-817`), batch questions + controlled answers, skip gating, read-only/conflict/submitting, answered receipt, labels map (`:185-232`) | `sg-v2.9.0` |
| `ModelSelector` slots | `third_party/nsh-solid-glass/src/sg/kit/ai.tsx:2708-2753` (types), `:2780-3028` (component) | `open`/`onOpenChange`, `slots` `{header,empty,note,footer}`, `renderOption`, `ModelSelectorOptionState`; still a `Popover` with a fixed 268 pt popup (`:2914`) and a hardcoded 26 pt trigger (`:2882-2912`) | `sg-v2.6.0` |
| `MessageScroller` List body | `third_party/nsh-solid-glass/src/sg/kit/ai.tsx:584-808` | When `items` + `renderItem` are passed the body is an `nsh` recycling `List` (`:783-806`): `initialScrollAtEnd`, `alignment="bottom"`, `maintainVisibleContentPosition`, `keyExtractor`, `estimatedItemSize` (default 96), `contentStyle` (default `{gap:24}`), `header`/`footer`/`empty`; facts `onAtEndChange`, `onScroll(MessageScrollerScrollFacts)` `{offsetY,viewportHeight,contentHeight}` (`:588-592`), `onViewableItemsChange`, `onLoadMore*` | `sg-v2.8.0` |
| `AIChatCommandView` | `src/sg/views/ai-chat/command-view.tsx:131`, slice `:107-118` (`COMMAND_RESULT_LIMIT=4` `:99`), barrel `src/sg/views/ai-chat/index.ts:9` | Second view over sg's own `AIChatController`: one-line command field, bounded latest-exchange result pane (≤4), slots, `AIChatRenderers` minus `renderModelPicker`; never pages history, never mounts the virtualized List | `sg-v2.7.0` |
| `GlassShortcutInput` / `ShortcutInput` | `src/sg/controls.tsx:338-382`; alias `src/sg/kit/base.tsx:2099` | Shortcut recorder glass field: focus records next key with modifiers, Escape stops, Backspace clears, `onChange("ctrl+shift+t"|"")`, placeholder, disabled, a11y label; 36 pt field | `sg-v2.5.0` |

All five are additive on the pin; Keel already re-exports the sg barrel through
the one door (`web/src/ui/solid-glass.ts:27`), and the smoke test pins their
exports (`web/src/ui/solid-glass.smoke.test.tsx:250-254`). No Keel screen calls
any of them yet.

The archived Slice C evaluation
(`openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/slice-c-evaluation.md`
§1–§4, `upstream-requests.md` §1–§3) recorded the three asks; `upstream-requests.md`
§5 was answered earlier by `AttachmentMedia`/`MessageHeader`/`MessageFooter`
(sg-v2.4.2), and §1/§2/§3 are what sg-v2.8.0 / sg-v2.9.0 / sg-v2.6.0 answer.
This evaluation maps the new sg props against Keel's current protocol surface
and existing tests at `f5c366731`.

## 2. A — `ApprovalCard` / `BatchQuestionRow` vs `DecisionCard`

Keel's card is `ApprovalCard` (`web/src/screens/messages.tsx:1566-2311`) and
`BatchQuestionRow` (`web/src/screens/messages.tsx:1432-1564`), wired by
`RowCell` (`web/src/screens/conversation.tsx:203-274`) and the store
(`web/src/data/store.ts:5110-5225`). Projection: `DecisionView`
(`packages/chat-surface/src/types.ts:146-189`), `DecisionQuestionView`
(`:124-130`), `DecisionOptionView` (`:117-121`), `DecisionAnswerView`
(`:133-143`).

### 2.1 Protocol mapping (Keel requirement → DecisionCard prop → verdict)

| Requirement (Keel `file:line`) | DecisionCard capability (sg `file:line`) | Verdict |
| --- | --- | --- |
| Root shell + a11y name: `approval-card` root, label `approval.a11y` (`messages.tsx:1896-1904`, locale `web/locales/zh-CN.json:2074`) | Root `View` `testID={props.testID}`, `role="group"`, `accessibilityLabel={props.accessibilityLabel ?? props.title}` (`decision.tsx:1070-1077`); state title `-title` (`:1080-1085`) | **Covered with delta**: single `testID` is both root id and child prefix (`prefix = props.testID ?? "decision-card"`, `:455`). Keel needs root `approval-card` AND children `approval-*`; with `testID="approval-card"` children become `approval-card-title`, etc.; with `testID="approval"` the root is not `approval-card`. No `rootTestID`/`prefix` split — real gap for the selector suite |
| Server deadline countdown + paused freeze: `remaining` m:ss, `approval-deadline` (`messages.tsx:1612-1628,1936-1959`) | `deadline` epoch ms, `paused`/`pausedAt`, one 100 ms clock, paused freezes at `deadline - pausedAt`, resume continues, `onExpire` once per deadline, reduced motion still counts, `readOnly` stops clock (`decision.tsx:530-618`); `-time-left` `role="timer"` (`:1086-1095`), `-paused` pill (`:1097-1102`); `deadlineLabel(seconds)` (`:340-341`) | **Covered with delta**: `m:ss` is expressible via `deadlineLabel`; but Keel renders ONE badge text `已暂停 · 剩余 m:ss` / `剩余 m:ss` (locale `:2081-2082`, tests regex `/^已暂停 · 剩余 \d+:\d{2}$/`, `web/src/screens/approval-prompt.tui.test.tsx:19,168,180,195,210,264`). DecisionCard renders two separate pills (paused label + time-left) and no `%%{remaining}` placeholder in `labels.paused`; testID is `-time-left`, not `approval-deadline`. Host cannot merge them; a test/copy delta or upstream ask |
| Pause/resume control: `approval-deadline-pause/-resume` with label + hint (`messages.tsx:1989-2012`), disabled while `adjusting`/locked | Built-in `IconButton` `-pause`/`-resume` (`decision.tsx:985-997`), disabled while `adjusting`/busy, loading=adjusting; alternate `deadlineControl` slot (`:342-343`, `:1131-1133`) | **Covered with delta**: built-in is icon-only (Keel renders label + hint line); `deadlineControl` slot lets host render Keel's Button+hint, and Keel's `toast`-style hint copy (`approval.pauseHint`/`resumeHint`) is host-side. TestID matches only if prefix=`approval` (conflicts with root, above) |
| Typing-pause self-heal: pause on first input change, resume on blur / background / unmount / submit/skip; explicit pause never self-resumes; deferred resume retry while adjusting (`messages.tsx:1658-1794,1740-1789`; tests `approval-prompt.tui.test.tsx:171-265`, `approval-visibility.test.tsx:8-30`) | `pauseOnTyping` + `onAdjustDeadline` (`decision.tsx:24-42,344-348,620-712`): first change pauses once, blur/background/submit/skip/unmount resume only when card owns the pause, pending write defers while `adjusting` and retries when `adjusting` turns false, settle forgets pause, readOnly stops clock | **Partially covered — two real gaps**: (1) `onAdjustDeadline` returns `void` (`:336`); the card sets `ownedPause=true` before calling (`:643-644`) and cannot learn that a write was refused (409/404/timeout). Keel's `adjust` resolves `Promise<boolean>` and only clears `pausedByTyping` on acceptance, so a refused pause is retried/resumed (`messages.tsx:1716-1736,1815-1832`; store refusal `store.ts:5110-5224`). (2) Unmount resume is sent immediately even while an `adjusting` pause write is in flight (`:706-712`; documented limit `:37-39`). Keel's unmount cleanup waits/polls until the in-flight write settles before resuming its own session (`messages.tsx:1761-1785`, `typingResumeRetry` `:1419-1427`; test `approval-prompt.tui.test.tsx:231-265`). Host cannot express either without upstream (`onAdjustDeadline` returning `Promise<boolean>`, or an accepted/refused callback + unmount defer) |
| Sensitive masked input + reveal: `approval-prompt-input` masked when `sensitive && !revealed`, `approval-sensitive-toggle` show/hide with changing hint, reset on settle (`messages.tsx:1654-1657,1797-1801,2073-2105`; tests `approval-prompt.tui.test.tsx:93-143`) | `sensitive`, `Input masked`, eye/eye-off trailing `IconButton` `-sensitive-toggle` (`-sensitive-toggle-<qid>` batch), static hint line `-sensitive-hint`, labels `showSensitive/hideSensitive/sensitiveHint`, draft/reveal cleared on settle (`decision.tsx:378-427,462-528,831-856`) | **Covered with delta**: testIDs differ (`approval-prompt-input` vs `-input`; `approval-sensitive-toggle` vs `-sensitive-toggle`); hint is single static string (Keel swaps masked/revealed copy, locale `:2097-2098`); `maxLength={2000}` (`messages.tsx:2085`) and separate plain/sensitive placeholders (`:2082`) are not forwarded (sg `Input` supports `maxLength`, `base.tsx:1457`, but `DecisionCard` does not pass it) |
| `allowFreeText=false` hides input; `allowFreeText` per card/question | `allowFreeText` card default + per-question override (`decision.tsx:145-146,276-278,744-745,953,1201`) | **Covered** (test `approval-prompt.tui.test.tsx:52-73` scenarios map) |
| Options: label/description/recommended/disabled, 56 pt action rows, one-press answer, `approval-option-<id>-row` + `-option-<id>`, marker, recommended badge (`messages.tsx:2097-2214`) | `DecisionOption {optionId,label,description?,recommended?,disabled?}` (`:129-137`), `minHeight: 56` rows (`:81-82,787-788`), badge `-recommended` (`:812-814`), cursor icon `-cursor` (`:801-805`), row testID `${prefix}-option-<id>` single / `${prefix}-option-<qid>-<oid>` batch (`:770-771`) | **Covered with delta**: no `-row` wrapper element/testID (layout test reads both `-row` and `-option` and checks both ≥56 and equal height, `web/src/screens/approval-layout.test.tsx:33-51`; native test reads `-row` ids, `web/src/screens/native-chat.test.tsx:246-249`); marker is a `chevron-right` icon in `-cursor`, not the `›` text + `approval-option-marker-<id>` id (`messages.tsx:2173-2180`; tests `conversation.tui.test.tsx:278-279`, `slice5-tui.evidence.test.tsx:148-154`); question typography is 13 pt (`decision.tsx:1194`) vs Keel 20 pt pinned by `conversation.tui.test.tsx:251`; recommended row is a badge on the normal row, not the primary-filled row (`messages.tsx:2138-2210`) |
| Batch: `questions[]` independent locks, locked answer display, per-question free text/skip/submit, `remaining` badge, `approval-batch` wrapper (`messages.tsx:1429-1564,1901-1909,2058-2071`) | `questions[]`, controlled `answers` `{kind:"option"|"text"|"skip", optionId?, text?, label?}` (`:140-172`), per-question locked row `-answer-<qid>` + `-answer-<qid>-tag` (`:888-929`), `-question-<qid>` (`:931-960`), `-input-<qid>`/`-submit-<qid>`/`-skip-<qid>` (`:833-835,866,876`), heading `-remaining` computed from unanswered questions (`:976,1103-1113`) | **Covered with adapter deltas**: batch mode is `questions !== undefined` (`:453`) while Keel's `batch()` is `questions.length > 1` (`messages.tsx:1629`); the harness "single" scenario sends `questions:[q1]` and expects single ids `approval-skip`/`prompt` (`approval-batch.tui.test.tsx:39-49`) → host adapter maps len≤1 to single mode; no `approval-batch` wrapper id; `remaining` is counted locally while Keel renders `DecisionView.remaining` and labels `共 %{total} 题 · 剩余 %{remaining} 题` (`locale :2079`, test `approval-model-ai-elements.tui.test.tsx:90`) — host closes over `questions.length` in `labels.remaining(count)` to render `共 N 题 · 剩余 M 题`; Keel gates the batch block on capability `canBatch` (`conversation.tsx:217`, `messages.tsx:2058`) — `DecisionCard` has no `canBatch`; host omits `questions` or uses single mode (expressible host-side) |
| Skip gating: `skipAllowed` && `canSkip` && handler; per-question `skipAllowed` (`messages.tsx:1543-1559,2217-2230`; capability `conversation.tsx:216`) | `canSkip` (default true, `false` hides every skip and ignores `onSkip`, `:306-308,450,859`), `skipAllowed` card + per-question, `onSkip(questionId)` (`:360-361,739-743`) | **Covered**, except skip button is hidden in read-only/busy (`actionsRow` only under `interactive()`, `:954-957,1202`) whereas Keel renders it disabled (`messages.tsx:2224`) — minor delta; tests do not assert skip presence in readOnly (`approval-batch.tui.test.tsx:62-72`) |
| Read-only face with reason: `approval-readonly` title+body (`messages.tsx:2024-2047`, locale `:2113-2114`) | `readOnly` + `readOnlyReason`; notice `-readonly` with `lock` icon + `labels.readOnly` + `-readonly-reason` (`:292-297,1142-1156`); options stay rendered and disabled (`:772,1191-1206,950-952`) | **Covered with delta**: testIDs `-readonly`/`-readonly-reason` vs `approval-readonly` (single node); two Keel strings map to `labels.readOnly` + `readOnlyReason`; options remain visible and disabled as Keel tests require (`approval-batch.tui.test.tsx:70-71`, `conversation-i18n.tui.test.tsx:127`) |
| Conflict inline refusal: `approval-conflict` (`messages.tsx:2013-2020`; store sentences `store.ts:5110-5124`, hard-coded zh) | `conflict?: string \| null`, inline `role="alert"` `-conflict` (`:298-299,1158-1183`) | **Covered with delta**: id is `-conflict`; Keel's copy is store-owned zh (pre-existing residual noted in Slice C §5); host passes the store string |
| Submitting: `approval-submitting` spinner + label, controls locked (`messages.tsx:1709-1710,2237-2242`; test `approval-batch.tui.test.tsx:51-60`) | `submitting` → busy face `-submitting` `role="status"`, `interactive()` false disables rows/input/actions (`decision.tsx:300-301,448,457,772,1125-1130`) | **Covered with delta**: id `-submitting` |
| Timeout/cancelled terminals: title + body (`approval-timed-out` "已超时，选项不再可用。", `approval-cancelled` "审批已取消。") (`messages.tsx:1865-1872,2246-2256`; locale `:2110-2111`; tests `conversation.tui.test.tsx:161-178`, `approval-batch.tui.test.tsx:74-80`, `conversation-i18n.tui.test.tsx:114-121`) | `status: "timeout" | "cancelled"` (`:126`) → header `-status` pill with `labels.timedOut/cancelled` (`:963-975,1114-1124`); single-question body hidden when status ≠ open (`:1191`) | **Not expressible as-is**: DecisionCard has no body sentence/slot; Keel renders title AND body (English test requires both `"Timed out; the options are no longer available."` and `"Timed out"`, `conversation-i18n.tui.test.tsx:118-119`), and testIDs `approval-timed-out`/`approval-cancelled` do not exist. Host can put body in `labels.cancelled/timedOut` but then English/zh tests need copy/structure changes and the title/body hierarchy is lost. Gap |
| Answered receipt: chip `approval-answered` + `approval-answered-status` (`answerSummary · 已记录你的选择`) + `approval-answered-note` (actor/time/irreversible); 390 wrap / 1280 compact layout guards (`messages.tsx:1631-1650,1843-1863,2265-2306`; `approval-answered-receipt.test.tsx:14-29`; `approval-answered-layout.test.tsx:51-107`; `approval-model-ai-elements.tui.test.tsx:113-127`) | `receipt` `{answerSummary?,answeredBy?,answeredAt?,irreversibleNote?}` shown only when status answered (`:176-181,302-303,999-1062,1208`); block `-receipt` + `-receipt-answer/-by/-at/-irreversible`; labels.receipt/answer/answeredBy/answeredAt | **Covered with delta / layout risk**: DecisionCard renders a labelled receipt block inside the card, not Keel's shrink-to-fit chip; the 390/1280 layout test (`approval-answered-layout.test.tsx:51-107`, 31 `expect`) asserts one text leaf `${answer} · 已记录你的选择` height >20 at 390 and ≤20 at 1280 and chip width < viewport−40. Host can put the full status string in `answerSummary` and the actor/time/irreversible in `irreversibleNote`, but the tests' `id:approval-answered`/`-status`/`-note` selectors and chip geometry do not hold. S3 must either keep a thin host chip outside DecisionCard for answered status or record an Owner residual + test migration |
| Keyboard cursor model: terminal up/down/left/right move cursor, Enter answers cursor else recommendation else first, `›` marker, hint text (`messages.tsx:1660-1708,1835-1841,2173-2180,2231-2235,2313-2315`; tests `conversation.tui.test.tsx:268-284`, `slice5-tui.evidence.test.tsx:136-154`) | `activeOptionId`, `onActiveOptionChange(optionId, questionId)`, cursor highlight + `-cursor` icon; **no keymap binding, no auto-focus, no auto-select** (`decision.tsx:16-22,310-316,439-443,751-786,801-805`) | **Gap in the card; expressible host-side with wiring**: host keeps the `keymap` bindings (terminal idiom, `notEditing`), computes the cursor index (recommendation default, modulo), passes `activeOptionId`, handles Enter via `onSelectOption`; the visible marker is a chevron icon, not the `›` glyph — the two evidence tests assert the `›` text and `approval-option-marker-<id>` (`slice5-tui.evidence.test.tsx:149-154`, `conversation.tui.test.tsx:278-279`), so those selectors/copy must change (or a host marker overlay) |
| Localized zh/en copy: 57 `approval.*` keys each locale (`web/locales/zh-CN.json:2074-2121,2291-2293,2322,2351-2352,2925-2927`, same lines in `en.json`); English walk `conversation-i18n.tui.test.tsx:69-83,114-137` | `labels: Partial<DecisionCardLabels>` with 23 keys (English defaults `:234-258`); every visible state copy is overridable except the gaps above (paused+remaining merge, terminal body) | **Mostly covered**: all labels are props with no i18n import; risk line (`approval.risk`) maps to `description` (muted vs warning tone — visual delta); two missing copy slots: merged paused/remaining formatter and terminal body |
| Protocol test invariant (`f5c366731`): 6 approval test files — `approval-answered-layout`, `approval-answered-receipt`, `approval-batch.tui`, `approval-layout`, `approval-prompt.tui`, `approval-visibility` — **28 test declarations, 95 `expect(`, 82 `id:approval-*` selector occurrences, 19 distinct selector literals** in those 6; the Slice C pin test (`approval-model-ai-elements.tui.test.tsx`) adds **4 declarations, 41 `expect(`, 25 `id:approval-*` occurrences**. Across all **15 tracked test files mentioning `approval-`: 170 tokens, 146 `id:approval-*` occurrences, 33 distinct selector literals** (includes `approval-sensitive-harness`). The 7 approval test files (6-file suite + pin test) hold **25 distinct literal `id:approval-*` selectors**; against DecisionCard derived ids with child prefix `approval` (`decision.tsx:455`), **8 match** (`approval-answer-q1` ↔ `-answer-<qid>`; `approval-conflict` ↔ `-conflict`; `approval-option-${optionId}` → `approval-option-approve` ↔ `-option-<oid>`; `approval-option-approve`; `approval-readonly` ↔ `-readonly`; `approval-sensitive-toggle` ↔ `-sensitive-toggle`; `approval-skip` ↔ `-skip`; `approval-submitting` ↔ `-submitting`), **17 do not** (list in Verdict column) | Derived DecisionCard testIDs: `-title`, `-time-left`, `-paused`, `-remaining`, `-status`, `-submitting`, `-description`, `-readonly`, `-readonly-reason`, `-conflict`, `-pause`/`-resume`, `-prompt`, `-option-<id>`(+`-cursor`,`-recommended`), `-question-<qid>` (group id), `-option-<qid>-<oid>`, `-input[-<qid>]`, `-sensitive-toggle[-<qid>]`, `-sensitive-hint[-<qid>]`, `-submit[-<qid>]`, `-skip[-<qid>]`, `-answer-<qid>`(+`-tag`), `-receipt`(+`-answer/-by/-at/-irreversible`) (`decision.tsx:770-771,802,813,833-835,866,876,903,922,938,1010-1055,1081-1160,1194`) | **As-is adoption cannot keep the suite green complete**: with child prefix `approval`, **8 of the 25 distinct selectors match** and **17 do not** — non-matching: `approval-card` (root id is consumed by the prefix; only available as `${testID}` with a different child prefix), `approval-answered`, `approval-answered-note`, `approval-answered-status` (receipt ids are `-receipt`/`-receipt-answer`), `approval-batch` (no wrapper id), `approval-cancelled` (`-status` only), `approval-deadline-pause`, `approval-deadline-resume` (ids are `-pause`/`-resume`), `approval-option-${optionId}-row` (no row wrapper), `approval-prompt-input` (`-input`), `approval-prompt-submit` (`-submit`), `approval-question-q1-option-prod`, `approval-question-q1-skip`, `approval-question-q2-option-eu`, `approval-question-q2-skip` (batch option is `-option-<qid>-<oid>`, skip is `-skip-<qid>`), `approval-sensitive-harness` (harness root), `approval-timed-out` (`-status` only) |

### 2.2 Verdict A — adopt in slices (S1–S3) with host-side wiring; keep `ApprovalCard` now

`DecisionCard` is a real protocol card and answers the shape of the §2 ask:
host-owned state, report-only actions, deadline clock, typing-pause self-heal,
sensitive reveal, batch locks, skip gating, read-only/conflict/submitting,
terminal statuses and receipt fields. It is **not** a drop-in replacement for
`ApprovalCard` at `f5c366731` because of four verified, non-paint gaps:

1. **TestID namespace split** — one `testID` is both root and prefix
   (`decision.tsx:455`); Keel needs root `approval-card` and `approval-*`
   children, plus `-row`, `-marker`, `-deadline`, `-state-title`,
   `-prompt-input`, `-prompt-submit`, `-answered-*`, `-timed-out`, `-cancelled`.
   S1 would add a Keel adapter/wrapper or upstream would add `prefix` +
   per-option/per-question testID factories (`DecisionOption.testID?`).
2. **Deadline/typing-pause result semantics** — `onAdjustDeadline` returns void
   and unmount-resume does not wait for `adjusting` (`decision.tsx:336,643-644,706-712`),
   while Keel's refusal-retry and unmount-poll behaviour is pinned by tests
   (`approval-prompt.tui.test.tsx:213-277`, `approval-visibility.test.tsx:8-30`)
   and the server store (`store.ts:5141-5225`). Host can make writes idempotent
   and suppress resume if the server says not paused, but the card's own
   `ownedPause` bookkeeping cannot observe a refusal.
3. **Terminal/receipt structure and typography** — no terminal body sentence
   slot, labelled receipt block vs Keel's answered chip (390/1280 layout guard),
   13 pt prompt vs 20 pt (`conversation.tui.test.tsx:251`), icon marker vs `›`.
4. **Copy structure** — paused+remaining is two pills vs one string; sensitive
   hint is one static line; `maxLength`/per-mode placeholder not forwarded.

Therefore: **default keep `ApprovalCard`/`BatchQuestionRow` unchanged until S1
lands a no-paint adapter harness plus S2/S3 evidence and Owner signs the visual
deltas; if Owner does not accept the deltas, keep and file the residual ask.**
Slices:

- **S1 (probe, no product switch)**: mount `DecisionCard` in a dedicated
  harness under `approval-decision-card.harness.tsx` with a mapping adapter
  (DecisionView → DecisionCardProps); prove deadline/pause/batch/sensitive/
  terminal states and record exact selector/copy deltas; add
  `rail`/`radar` tests only (no `web/src/screens/messages.tsx` change).
- **S2 (single-question switch behind adapter)**: replace the single-question
  path of `ApprovalCard` with the adapter + a thin host wrapper for the root
  prefix, terminal body sentence and answered chip; migrate/alias selectors and
  the 20 pt prompt typography (Owner residual if visual delta accepted); keep
  `BatchQuestionRow` or map to `questions[]`.
- **S3 (batch + terminal + cleanup)**: move batch to `questions[]`/`answers`,
  host keymap → `activeOptionId`/`onActiveOptionSelect`, remove old markup, and
  update the 6 approval test files + pin test with script-generated evidence.

## 3. B — `SessionModelPicker` vs `ModelSelector` slots / `renderOption` / controlled open

Keel picker: `SessionModelChip` (`web/src/screens/model-picker.tsx:145-180`),
`PickerModelRow` (`:182-277`), `PickerGroups` (`:290-445`),
`SessionModelPicker` (`:450-632`), `openModelPicker` (`:65-74`), controlled
`pickerOpen` (`:59`), `selectModel` (`:101-118`), surface-switch confirm
(`:120-134,551-601`).

| Picker need (Keel `file:line`) | New `ModelSelector` capability (sg `ai.tsx`) | Verdict |
| --- | --- | --- |
| Controlled open driven by route/active session (`model-picker.tsx:59,65-74,454-469`) | `open?: boolean` + `onOpenChange?: (open) => void`, internal state only when both omitted; `setOpen` clears roving/focus on close (`:2742-2744,2783-2784,2815-2822,2837-2841`) | **Covered** |
| Content slots: header (session-vs-tenant comparison, wire id, tenant note), empty + settings action, registry note with disclosure, footer reset (`model-picker.tsx:470-484,486-550,325-384,388-416`) | `slots: {header?, empty?, note?, footer?}` (`:2708-2718,2789-2793`), order header → model section → note → effort → footer (`:2924-2986,3024`); empty replaces rows only when `models.length === 0` (`:2927-2928`) | **Mostly covered**, but sits inside a 268 pt popup (`:2914`) with 10.5/11.5 pt type, not a `Dialog`; header/footer slots have no width/scroll-own surface |
| Provider logo + grouped provider headings + wire-id line (`model-picker.tsx:215-219,417-442`) | No provider-group model: `models: ModelOption[]` is flat (`:2697-2704,2730-2731`); `renderOption` draws per-row content only (`:2750,2971-2976`) | **Gap**: no group/section slot between rows; a heading could only be smuggled into an option row (wrong: row is `role="menuitem"` pressable) |
| Facts line, price summary, free badge (`model-picker.tsx:238-260`) | `ModelOption.detail` single 10 pt line (`:2699-2700,2763-2765`); `renderOption` custom content inside the row (`:2750`) | **Expressible via `renderOption`** for content, but row width 268 and fixed selected text style may clash |
| Per-model reasoning level `RadioGroup` (`model-picker.tsx:261-274`) | Global `efforts`/`effort` row for the whole popup (`:2734-2736,2987-3023`), not per model; `renderOption` could draw radios but they sit inside the pressable `role="menuitem"` row (`:2940-2958`), so pressing a radio also triggers `choose` (`:2958,2823-2828`) | **Gap**: fixed global effort row; no per-row heading/radio seam without press collision |
| Current badge (`本会话使用中` / `租户默认`) and highlighted current row (`model-picker.tsx:187-236`) | `renderOption` state `{selected(), active(), disabled}` (`:2724-2728,2934-2938`); row gets selected styling when `chosen() || active()` (`:2967`) | **Expressible via `renderOption`** |
| Surface-switch confirm (deferred apply, Cancel/Apply card, new session) (`model-picker.tsx:101-134,551-601`) | `choose` calls `props.onChange(candidate.id)` then `setOpen(false)` (`:2823-2828`); host may handle `onChange` as a deferral and ignore/refuse close via controlled `open`, but the popup itself has no confirm card position; a host `Dialog` over it is a composition hack | **Partial**: host can keep `open` true or close and open Keel's confirm card; no built-in confirm/`onSelect` defer flag. Keel's test expects `id:surface-switch-confirm` inside the open dialog (`approval-model-ai-elements.tui.test.tsx:174-183`, `conversation.tui.test.tsx:508-527`) |
| Trigger: header chip `Button`/`IconButton` with brain icon, label, tooltip, `iconOnly` (`model-picker.tsx:145-180`) | Trigger hardcoded: 26 pt `View role="button"`, `current?.icon ?? "sparkles"`, `current?.title`, optional effort, chevron, accessible name `props.label ?? "Model"` (`:2882-2912`); not replaceable (release body sg-v2.6.0 limits) | **Gap**: no trigger slot; mounting ModelSelector as the chip would lose Keel's `session-model-chip` id/label/tooltip/iconOnly form and add a popup (tests assert no `label:"Model"` / `role=menuitem` inside the picker dialog, `approval-model-ai-elements.tui.test.tsx:142-144`) |
| Loading, registry unavailable/not-wired note, empty → settings action (`model-picker.tsx:291-297,325-416`) | `note`/`empty` slots; no loading prop (host puts loading in `empty`/`header`) | **Expressible via slots** |
| Dialog container vs Popover (`model-picker.tsx:454-463`, `overlay.picker`) | `Popover` placement bottom align end, `popupStyle={{width: 268}}` (`:2874-2879,2914`) | **Gap**: container is a popup, not a modal Dialog; the picker's list is a `ScrollArea` inside the dialog (`:609-628`) |

**Verdict B — keep `SessionModelPicker`/`SessionModelChip` now; do not adopt
ModelSelector in round 2.** The slots/`renderOption`/controlled-open ask is
answered syntactically, but the component remains a 268 pt popover with a
hardcoded trigger and no group headings or per-row effort seam; fitting the
dialog's content would be a new picker composition, not an as-is adoption. One
upstream ask remains: a **`ModelPickerDialog`/`ModelSelector` dialog composition**
(or `trigger`/`renderGroup`/`renderRowEffort` + configurable popup width) that
can host session-vs-tenant header, provider groups, per-row facts/price/radio,
confirm card, registry note/empty and footer reset. S4 is a probe only if
upstream ships that composition.

## 4. C — Transcript `List` vs `MessageScroller` virtualized `List` body

Keel transcript: `List` at `web/src/screens/conversation.tsx:659-695` with
`estimatedItemSize={160}` (`:669`), `alignment="bottom"` (`:670`),
`maintainVisibleContentPosition={{autoscrollToBottomThreshold: 48}}` (`:671`),
`scrollbar` (`:672`), `contentStyle` padding (`:674`), `onScroll` saving intent
and offset per session (`:675-692`), `RowCell` rows (`:161-282`), host keyboard
Home/End/PageUp/PageDown (`:76-95,454-471,696-703`), per-session restore and
bounded pending restore (`:104-118,476-538`), `initialScroll` from embed host
(`:498-525`), top veil (`:360-388,708-714`), jump-to-latest via dock button
(`:454-462,733-740`), load-more? Keel has no load-more (snapshot full history).

| Requirement (Keel) | `MessageScroller` List body (sg `ai.tsx`) | Verdict |
| --- | --- | --- |
| Virtualized recycling, bounded mounted window (30/30/27/24/21 at 5 viewports, ≤64; `conversation.mounts.test.tsx:65-76`, `conversation.tui.test.tsx:64-100`) | `items` + `renderItem` drives `nsh` `List` (`:715-730,783-806`), recycling; upstream tests pin bounded mounted rows for 240 rows (`sg-v2.8.0` release body) | **Covered in principle**; no Keel measurement yet — S5 must capture the 1,000-message window at 5 viewports |
| `keyExtractor`, `estimatedItemSize`, `contentStyle`, `header`/`footer`/`empty` (`conversation.tsx:668-674`) | Props on `MessageScroller` (`:620-637`) forwarded to `List` (`:788-802`); defaults `estimatedItemSize 96`, `contentStyle {gap:24}` (`:790,794`) | **Covered**; Keel supplies `estimatedItemSize={160}` and `contentStyle={{paddingTop: space["2xl"], paddingBottom: space.md}}`, so defaults do not need to change |
| Follow-at-end while at bottom / paused when reader scrolls away (`conversation.tsx:454-462,687-691`, `store.scrollState/saveScrollState :5301-5307`) | `maintainVisibleContentPosition={{autoscrollToBottomThreshold: threshold()}}` (`:793`); `onScroll` List handler derives `atEnd = offsetY+viewportHeight >= contentHeight - threshold` (`:761-773`); `onAtEndChange` once on mount + changes (`:641-644,678-686`); `MessageScrollerButton` jump uses `ListRef.scrollToEnd` (`:704-709,916-937`) | **Covered**: host maps facts to `ScrollState {intent, offset}` and saves per active session (`store.ts:5301-5307`) |
| Scroll facts for veil + overflow (`conversation.tsx:360-388,690,708-714`; web test `conversation.web.test.tsx:202-212,258-317`) | `onScroll(facts)` with `{offsetY, viewportHeight, contentHeight}` (`:588-592,764-781`) | **Covered**: veil condition `overflowing && offset > 0` derives from facts; exact content height change events are reported (`:774-781`) |
| Per-session scroll restore incl. detached offset, `initialScroll` top/bottom/offset, bounded re-apply (`conversation.tsx:104-118,476-538,675-686`; test `conversation.tui.test.tsx:412-427`) | No `initialOffset`/`initialIndex` prop; `initialScrollAtEnd` always true (`:791`); internal `ListRef` is not exposed (`:803`) — `ScrollFacts` has no setter | **Gap**: cannot restore a detached offset or apply embed `initialScroll: {offset}`; can only read facts back. Needs upstream `ListRef`/`scrollToOffset`/`initialOffset` seam |
| Keyboard Home/End/PageUp/PageDown and focus entry (`conversation.tsx:76-95,454-471,633-649,696-703`; tests `conversation.tui.test.tsx:348-475`, `conversation.web.test.tsx:488-520`) | List body has no `focusable`/`focusStyle`/`accessibilityHint` (`:783-805`); `testID` on the List is `${testID}-list` while the outer `View` keeps `testID` (`:714,784`); no ListRef to call `focus()` | **Gap**: host keymap can compute the page offset only if it can call `scrollToOffset` on the List; without ref it cannot; `list?.focus()` entry (`conversation.tsx:642`) has no target. Also selectors `id:conversation-list` would hit the wrapper, not the scroller |
| `testID="conversation-list"`, `role=region`, a11y label/hint (`conversation.tsx:661-666`) | `MessageScroller` root `testID`, inner List `${testID}-list`, `role="region"`, `accessibilityLabel` default "Conversation" (`:714,784-787`) | **Delta**: selector split (`conversation-list` wrapper vs `conversation-list-list` List); role/label express-able (`accessibilityLabel`) |
| Jump-to-latest in dock `composer-back-to-bottom` (`conversation.tsx:737-738`, kit dock; tests `conversation.web.test.tsx:493-519`, `conversation.tui.test.tsx:389-473`) | `MessageScrollerButton` absolute inside scroller (`:916-937`), label/testID props; jump `ListRef.scrollToEnd` (`:704-708`) | **Partial**: label `回到底部` express-able but location/ID (`composer-back-to-bottom` in the dock) differ; host could keep a custom dock button only if it can call scrollToEnd — no ref → gap |
| Streaming follow/pause and live updates (`conversation.tsx:687-691`; `conversation.tui.test.tsx:429-474`) | `maintainVisibleContentPosition` + `onContentSizeChange` (`:774-781,793`); follow state from List geometry | **Covered in principle**; must re-measure in S5 |
| Scrollbar/clip geometry (`conversation.tsx:612-627,672`; `conversation.web.test.tsx:258-317`) | Outer `View` `flex:1,minHeight:0,position:relative` + inner List `style={{flex:1}}` (`:714,785`); no `scrollbar` prop | **Gap**: no `scrollbar={false}` on the terminal List (Keel passes it, `:672`), and no clip-box guarantee inside the sg wrapper beyond the parent clip box |

**Verdict C — keep the `List`-based transcript now.** The new List body
answers the §1 ask in principle (recycling List + facts + jump), and the
coverage of follow, facts, viewability, load-more and bounded mounting is real,
but Keel's restore, keyboard paging/focus, dock jump target, selector split and
terminal `scrollbar` cannot be expressed because the `ListRef` is internal and
no initial-offset prop exists. S5 is a **probe PR only** (harness, not product)
that mounts the List body with Keel rows and measures the 1,000-message window
and gaps; real switch waits on an upstream `ListRef` exposure / `initialOffset`
/ `focusable`+`scrollbar` pass-through ask.

## 5. D — `AIChatCommandView` / `aiChatCommandSlice`

**Verdict: not adopted; no call site.** `AIChatCommandView` is a view over sg's
own headless `AIChatController` (`command-view.tsx:80-91,131-197`), with a
one-line command input (`:220-281`) and a bounded result pane showing at most
4 latest-exchange messages (`:99,107-118,290-340`), never paging history. Keel
has no `createAIChat`/`AIChatProvider`/`AIChatController` call site anywhere in
`web/src` (only the smoke export checks, `web/src/ui/solid-glass.smoke.test.tsx:235-254`).
Keel's command-shaped surfaces are:

- the global Mod+K command palette (`web/src/screens/command-palette.tsx:1-33,47-63,197-210`), already on sg `Command` + `Dialog` (`:27-38`);
- the Composer `/` command menu (`web/src/screens/composer-commands.tsx:88,349`; mounted at `web/src/screens/composer.tsx:865-871`) and argument form (`composer.tsx:840-864`);
- the command invocation ledger row (`web/src/screens/command-invocation.tsx:78-207`), a transcript row not a command input;
- the composer itself uses `RichEditor` on web / plain Input on terminal (`web/src/screens/composer.tsx:12-16,120-121`), not a single-line command field.

None of these uses the `AIChatController`; adopting `AIChatCommandView` would
mean replacing Keel's own controller/projection and losing commands, queue,
attachments, queue/guide, IME RichEditor and the transcript. Record as
upstream-only (no product ask).

## 6. E — `GlassShortcutInput` / `ShortcutInput`

**Verdict: not adopted; no call site.** Keel's settings shortcut section is a
read-only `Kbd` list — "当前版本的键位；这里只读展示，不做改键。"
(`web/src/screens/settings.tsx:7133-7163`, heading at `:7143`), mounted at
`:7696`. There is no keybinding editor, no user-configurable shortcut store and
no recorder in `web/src`. `GlassShortcutInput` is a recorder field
(`controls.tsx:328-382`; alias `base.tsx:2099`). Record as unused; adopt only
if a keybinding-editing change is proposed.

## 7. F — Compatibility, risk, slices and follow-up asks

### 7.1 Compatibility

- Additive sg pin only: no removed/renamed export; theme, tokens, nsh 0.11.0
  and the submodule gitlink (`0f81a895`) are unchanged by this change. This
  change touches only `openspec/changes/keel-sg-round2-adoption/`.
- As-is rule: any adoption must consume sg components from the one door
  (`web/src/ui/solid-glass.ts:27`) without Keel paint overrides
  (`openspec/changes/keel-sg-component-migration/specs/solid-glass-component-migration/spec.md:145-171`;
  guard `scripts/sg-no-style-override.mjs`). Host-only chrome (root wrapper
  testID, terminal body sentence, chip layout, dock jump) must be
  layout/a11y/data wrappers, not sg repaint.
- Capability gates: the approval card's skip/batch/deadline gates stay
  `can("decision.skip")` / `can("decision.batchClarify")` /
  `store.canAdjustDecisionDeadline()` (`conversation.tsx:215-217`), mapped to
  DecisionCard props host-side; no identity enum in components.

### 7.2 Tests at risk and tests required

Existing suites that pin the current behaviour (must stay green until the
slice that explicitly migrates them):

- Approval: `approval-answered-layout.test.tsx` (2 decl / 31 expect),
  `approval-answered-receipt.test.tsx` (2/5), `approval-batch.tui.test.tsx`
  (6/13), `approval-layout.test.tsx` (2/14), `approval-prompt.tui.test.tsx`
  (15/31), `approval-visibility.test.tsx` (1/1) — **28 / 95 / 82 selectors**;
  plus `approval-model-ai-elements.tui.test.tsx` (4/41/25),
  `conversation.tui.test.tsx:161-284,577-599`,
  `conversation-i18n.tui.test.tsx:69-83,114-137`,
  `slice5-tui.evidence.test.tsx:136-154`,
  `native-chat.test.tsx:245-260`, `composer-ai-elements.tui.test.tsx:67`,
  `embed/chat-view.tui.test.tsx`, `embed/board-view*.tui.test.tsx`
  (15 files / 170 tokens / 146 selector occurrences / 33 distinct).
- Picker: `conversation.tui.test.tsx:317-346,477-528`,
  `conversation-i18n.tui.test.tsx:85-100`,
  `approval-model-ai-elements.tui.test.tsx:129-184`,
  `app-shell-s2a.tui.test.tsx:265,283,326`,
  `native-header.test.tsx:74-78`, `native-floating.test.tsx:248-251`.
- Transcript: `conversation.mounts.test.tsx:65-79`,
  `conversation.tui.test.tsx:35-134,348-475`,
  `conversation.web.test.tsx:258-317,488-520`,
  `embed/chat-view.tui.test.tsx:186`, `embed/board-view.tui.test.tsx:249`,
  `slice5-tui.evidence.test.tsx:145`.

New tests required per slice (see `tasks.md`):

- S1: DecisionCard adapter harness test: every mapped state (open/paused/
  typing/sensitive/batch/readonly/conflict/submitting/timeout/cancelled/
  answered) with exact selector/copy delta table; pure adapter unit tests.
- S2: single-question switch: selector migration or alias proof, 20 pt question
  residual (or new contract), deadline merged badge formatter, `adjust` refusal
  path, unmount-while-adjusting path, answered chip geometry (390/1280),
  English walk.
- S3: batch `questions[]`/`answers` mapping, terminal keymap cursor with
  `activeOptionId`, marker decision, cross-session unmount resume; full 6-file
  approval suite green after its explicit selector migration; script-generated
  before/after evidence.
- S5: 1,000-message probe at 1440/1280/1024/768/390 with mounted-row counts,
  restore/keys/jump/veil gap report; only harness files.
- No test files for D/E (no call site).

### 7.3 Slices and acceptance criteria

| Slice | Scope | Acceptance criteria | Headroom / stop rule |
| --- | --- | --- | --- |
| S1 | DecisionCard probe harness + mapping adapter (`DecisionView` → `DecisionCardProps`), no product switch | Adapter covers all `DecisionView` fields (`types.ts:146-189`), maps `remaining`, `answers`→`DecisionAnswerRecord`, `status`, `labels` from `approval.*`; harness renders every state; delta table (testIDs, copy, geometry) recorded in report; `approval-model-ai-elements.tui.test.tsx` stays green (no product change) | Stop if adapter needs paint overrides or cannot map `sensitive`/batch answers |
| S2 | Single-question path switches to DecisionCard behind a no-paint host wrapper | Root `approval-card` id + child `approval-*` prefix seam works; deadline merged badge/m:ss; terminal body + `approval-timed-out`/`-cancelled` copy; answered chip geometry 390/1280 kept (host chip or Owner residual); adjust refusal + unmount-while-adjusting behaviour pinned by tests; 6 approval files green after explicit selector migration | Stop and keep if Owner rejects question/marker/answered-chip visual deltas or upstream lacks `onAdjustDeadline` result |
| S3 | Batch `questions[]`/`answers` + terminal cursor keymap via `activeOptionId` + old markup removal | Batch locks/remaining/skip/submit/per-question testIDs mapped; single-question-in-questions mapped to single mode; keymap cursor/Enter answer + marker/hint pinned; cross-session unmount resume keeps its own session; evidence report `UNCOVERED=0` | Stop if batch remaining must be server `DecisionView.remaining` and local count diverges (record ask) |
| S4 | Model picker probe (blocked) | Only if upstream ships a dialog composition: picker states (session/tenant, reset, empty, registry note, loading, surface-switch confirm, provider groups, per-row reasoning) rendered with `session-model-picker`/`picker-*` selectors preserved; all picker tests green | Currently blocked by popover/trigger/group/per-row-effort gaps; no task checked until upstream lands |
| S5 | MessageScroller List-body probe harness | 1,000-message mounted-row counts at 5 viewports measured against ≤64; facts (`onScroll`/`onAtEndChange`) drive veil/overflow/jump; gap report for restore/keys/focus/ref/dock; no product switch | Stop before product switch until ListRef/initial offset available; keep `List` |
| S6 | Upstream asks (if keep-now) | File upstream issues with verified evidence: (1) `DecisionCard`: testID prefix/root split + per-option/question testID factories, `onAdjustDeadline` result + unmount defer while adjusting, terminal body slot, merged paused/remaining label, `maxLength`/per-mode placeholders, `readOnly` skip parity; (2) `ModelSelector`: dialog composition / trigger / groups / per-row effort; (3) `MessageScroller`: expose `ListRef` (or `scrollToOffset`/`initialOffset`) + `testable` List id + `focusable`/`scrollbar` pass-through | No issue filed by this change; drafts live in `design.md` §7.4 |
| S7 | Docs/evidence close-out | Update `design.md` §9.9.7 if needed, archive only after all slices land and verify; no archive in this change | — |

### 7.4 Follow-up upstream asks (drafts only; not filed here)

1. **`DecisionCard` protocol/testID seams** — root vs prefix `testID`, per-option
   `DecisionOption.testID?`, per-question `DecisionQuestion.testID?`; `onAdjustDeadline`
   returning `Promise<boolean>` (or `onAdjustResult(accepted)`) and deferring the
   unmount resume while `adjusting` (Keel `approval-prompt.tui.test.tsx:213-265`
   and `store.ts:5141-5225`); optional terminal body copy slot
   (`timeoutBody`/`cancelledBody`) distinct from the header status word; a
   merged paused label formatter; `maxLength`/plain-vs-sensitive placeholder
   props.
2. **`ModelSelector` dialog composition** — a `Dialog`-based model picker (or
   `trigger`/`renderGroup`/`renderRowEffort`/width seams) for the session-vs-tenant
   picker (`model-picker.tsx:450-630`).
3. **`MessageScroller` List body host seams** — expose the internal `ListRef`
   (or `scrollToOffset`/`initialOffset`/`initialIndex` via a scroller API), keep
   the caller's `testID` on the List itself (no `-list` split), forward
   `focusable`/`focusStyle`/`accessibilityHint`/`scrollbar`, and optionally a
   `listRef` callback prop (`ai.tsx:783-806`).

These asks are recorded for the parent/Owner to file; none is filed by this
design-only change.
