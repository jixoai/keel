# Slice C evaluation — approval card, model picker, context/sources and gaps

Change `keel-ai-elements-adoption` (#604, Slice C, tasks C.1–C.4). Baseline
`origin/main` `3716ee453` (2026-12-25); pinned sg `sg-v2.4.2`
(`8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`, submodule
`third_party/nsh-solid-glass`); NSH 0.11.0. This note is the Slice C deliverable
C.1 (chosen over appending to `design.md` §3, which carries a one-line pointer
here); the upstream drafts are in `upstream-requests.md` (C.2), the data-gap
decisions below are C.3, and the safe-sub-piece decision is C.4.

**Decision in one paragraph.** Nothing in the pinned sg AI kit replaces a Keel
protocol surface in this slice: `Confirmation`, `AskCard`, `Questionnaire*` and
`ModelSelector` lack the deadline/pause/typing-pause/sensitive/batch-locked/
conflict/timeout/cancelled/answered-receipt/receipt-facts protocol and the
session-vs-tenant/reset/confirm/facts picker; `Context`/`ContextRing` and
`Sources`/`InlineCitation` have no authoritative projection data; the remaining
data-driven components have no transcript projection fields. Approval card, model
picker and status pane stay Keel-owned and unchanged (they already compose
sg-backed kit `Button`/`Input`/`Badge`/`Card`/`Dialog`/`RadioGroup`/`ScrollArea`
primitives), all existing protocol tests stay green, and every missing
prop/slot is recorded as an upstream ask.

## 1. Approval protocol vs sg decision components

Keel's card is `ApprovalCard` (`web/src/screens/messages.tsx:1541-2286`) plus
`BatchQuestionRow` (`:1407-1539`), driven by `Conversation` (`RowCell`,
`web/src/screens/conversation.tsx:203-218`) and the store
(`web/src/data/store.ts:5078-5127`). The projection/contract is
`DecisionView` (`packages/chat-surface/src/types.ts:146-189`).

### 1.1 Keel protocol states and where each lives

| State / capability | Keel evidence (file:line) | Pinned sg candidate | Verdict |
| --- | --- | --- | --- |
| Open question + card shell + a11y name | `messages.tsx:1871-1875` (`approval-card`, `approval.a11y`), title `:1840-1847`, icon/tone `:1852-1856`, risk line `:1950-1963` | `Confirmation` title/description/status (`ai.tsx:2444-2458`, query `:2472-2477`); `AskCard` question/eyebrow (`solid-ai.tsx:1016-1022`, `:1030-1032`) | **No match.** `Confirmation` is a single approve/deny `role=alert` panel; `AskCard` is question + string-option pills, 28 pt buttons (`solid-ai.tsx:1045`), opacity .5 when no `onAnswer` (`:1050`) |
| Server deadline countdown | `conversation.tsx:150-157` (`decisionTimeoutOf`), `messages.tsx:1586-1603` (`paused`/`expired`/`remaining`), badge `:1911-1934` with paused/expired a11y labels | none | **Missing prop**: `Confirmation` has no `deadline`/`remaining`/countdown or `pausedAt`; no `onExpire` |
| Pause / resume control | `messages.tsx:1964-1987` (`approval-deadline-pause`/`-resume`, hint, disabled while adjusting/settling); store write `store.ts:5136-5190`; capability gate `conversation.tsx:215` (`canAdjust`) | none | **Missing props**: `deadline`, `paused`, `onAdjustDeadline`, `adjusting`, `canAdjust` (and a control slot; `Confirmation` renders only approve/deny buttons `ai.tsx:2490-2495`) |
| Typing-pause self-heal | `messages.tsx:1633-1640` (`pausedByTyping`/`resumeWhenIdle`), `:1691-1715` (`resumeTypingPause`/`resumeOnLeave`/retry effect), `:1728-1730` (lifecycle background), `:1736-1760` (unmount cleanup + `typingResumeRetry` `:1393-1402`), `:1761-1768` (`pauseForTyping`), input `onBlur` `:2056` | none | **Missing behavior/props**: sg has no background/blur/unmount lifecycle handling, no pause-on-typing, no resume-retry; not expressible as props alone |
| Sensitive masked input + reveal | `messages.tsx:1626-1632` (`sensitive`/`revealed`), masked `Input` `:2050-2061`, toggle `:2062-2080` (`approval-sensitive-toggle`, localized show/hide/hint), reset on settle `:1772-1776`; masking rule from `DecisionView.sensitive` (`types.ts:163-166`) | none (`Confirmation` has no input; `AskCard` has no input; `QuestionnaireInput` `solid-ai.tsx:1710-1748` has `value`/`onChange`/`placeholder` only — no `masked`, no `onSubmit`, no reveal control; its field is a plain 44 pt `BaseTextInput` `:1733`) | **Missing props**: `sensitive`, `masked`, reveal toggle/labels, and the masked/revealed hint copy |
| allowFreeText toggle | `messages.tsx:2048-2088`, `allowFreeText` `:1641`; no input when false (tested in `approval-prompt.tui.test.tsx` "allowFreeText=false …") | `QuestionnaireInput` exists but always available; `AskCard` only string options | **Missing prop**: `allowFreeText` (whether a free-text field is offered at all) |
| Options with label/description/recommended | `messages.tsx:2097-2189`: option row wrapper `:2103-2112` (`approval-option-<id>-row`, 56 pt `rowHeight.decision`), kit `Button` `:2113-2186` (`approval-option-<id>`, accessible name = label, recommended primary `variant`, `selected` cursor, `disabled={locked()}`), descriptions `:2167-2177`, `推荐` badge `:2179-2185`, cursor marker `:2148-2155` | `Confirmation` approve/deny buttons only (`ai.tsx:2492-2493`); `AskCard` wraps `options: string[]` in a pill row (`solid-ai.tsx:1033-1057`), no description/recommended/disabled/selected per option; `QuestionnaireChoice` (`solid-ai.tsx:1617-1692`) has `checked`/`type: radio|checkbox`/`disabled`/`shortcut`/`onPress` but `role="radio"|"checkbox"` (`:1641`) and per-choice card style | **Missing props on all**: `options[].description`, `options[].recommended`, `options[].disabled`, per-option `testID`, action-button semantics (no persistent checked radio; server status is the only truth — `messages.tsx:2099-2101`). `QuestionnaireChoice` can't be used without changing the a11y role and the 56 pt row contract (`approval-layout.test.tsx:33-51`) |
| Batch questions: independent locking, remaining count | `messages.tsx:1407-1539` (`BatchQuestionRow`: locked row `:1424-1426` by `answers[questionId] !== undefined`, answer chip `:1455-1473` (`approval-answer-<qid>`), options `:1476-1495` (`approval-question-<qid>-option-<oid>`), free-text `:1496-1517`, per-question skip `:1518-1534` (`approval-question-<qid>-skip`)); remaining badge `:1901-1909`; batch block `:2033-2046`; `remaining` from `DecisionView.remaining` (`types.ts:157-158`) | `Questionnaire*` is a **wizard** (`Questionnaire`/`Progress`/`Item`/`Choices`/`Choice`/`Input`/`Error`/`Actions`/`Previous`/`Skip`/`Next`/`Submit`, `solid-ai.tsx:1563-1813`) with a `Question 2 of 5` progress line (`:1572-1578`), previous/next navigation, and `submit` per whole wizard; no per-question lock/answer state | **Missing (wizard does not match)**: independent per-question `answered`/`skipped` lock + durable answer display, `remaining` count, `questions[]` driving model, `skipAllowed` per question; a wizard model would change the interaction (Previous/Next) and break `approval-batch.tui.test.tsx` |
| Skip gating | single `approval-skip` `messages.tsx:2192-2205`, batch `:1518-1534`; gated by `decision.skipAllowed` and `canSkip()` (`conversation.tsx:216`, capability `decision.skip`) | `QuestionnaireSkip` (`solid-ai.tsx:1803`) always present in Actions; `AskCard` none | **Missing props**: `skipAllowed`, `canSkip`, skip label gating; no capability or permission prop |
| Readonly / permission face | `messages.tsx:1999-2022` (`approval-readonly` card with reason), readOnly from `conversation.tsx:210` (`chatViewReadOnly() || frozen`) | `Confirmation` has no readOnly/reason; `QuestionnaireChoice` accepts `disabled` per choice but no card-level reason face | **Missing prop**: `readOnly` + reason/title/body copy (a disabled option list is explicitly not enough, `messages.tsx:1996-1998`) |
| Conflict refusal | `messages.tsx:1988-1995` (`approval-conflict` inline refusal); store sets it on 409/404/frozen/other (`store.ts:5110-5124`), deadline refusals `store.ts:5152-5213`; `conversation.tsx:214` | none | **Missing prop**: `conflict` message slot |
| Submitting | `messages.tsx:2212-2217` (`approval-submitting` + `Spinner`, `approval.submitting`), `submitting` map in `conversation.tsx:239,264-269` | `Confirmation` decides synchronously (`ai.tsx:2464-2470`), no busy/submitting state; `Questionnaire` no busy | **Missing prop**: `submitting`/`busy` state (and disabling controls while set) |
| Timeout terminal | `messages.tsx:2228-2231` (`approval-timed-out`, `已超时，选项不再可用。`), `status: "timeout"` (`types.ts:174`), title `:1845-1846` | `ConfirmationStatus` is only `pending|approved|denied` (`ai.tsx:2442`); `AskCard` no status | **Missing prop/status**: `timeout` (and no countdown to reach it) |
| Cancelled terminal | `messages.tsx:2221-2224` (`approval-cancelled`, `审批已取消。`), `DecisionView.status: "cancelled"` | `ConfirmationStatus` has no `cancelled` (`ai.tsx:2442`) | **Missing status**: `cancelled` |
| Answered receipt: answer summary + answeredBy/answeredAt | `messages.tsx:2240-2281` (`approval-answered`, `approval-answered-status` `:2260`, `approval-answered-note` `:2275`), `answerSummary` `:1606-1625`, receipt `answeredActor`/`answeredAtValue`/`answeredReceipt` `:1821-1838`; facts from `DecisionAnswerView.answeredBy/at` (`types.ts:133-145`) and `answeredAt` (`types.ts:187-188`); locale keys zh/en `approval.answer.actorAt|actor|at|irreversible` (`locales/*.json:2925-2927, 2352`); layout guard `approval-answered-layout.test.tsx` | `AskCard` without `onAnswer` is a record of the question only (`solid-ai.tsx:1025-1026`): it renders question + dimmed 28 pt option pills (`:1040-1050`), **no** answer body, status, actor, timestamp or irreversible note; `Confirmation` decided face prints only `approvedLabel`/`deniedLabel` (`ai.tsx:2496-2503`) | **Missing props on AskCard**: `answer`, `answerStatus`/`skipped`, `answeredBy`, `answeredAt`, `note`, `variant`/state; wrapping AskCard would drop the receipt facts and the 56 pt/44 touch receipt layout — not a safe swap (C.4) |
| Terminal cursor keys + `›` marker | `messages.tsx:1660-1683` (`cursor`, `answerIndex`, `moveCursor`, `answerCursor`), keymap binds `:1810-1816`, marker `:2148-2155` (`approval-option-marker-<id>`), Enter-picks-recommended `:1667-1673`, keyboard hint `:2206-2210`; pinned by `conversation.tui.test.tsx:268-284` and `slice5-tui.evidence.test.tsx:136-156` | none (`QuestionnaireChoice.shortcut` `:1622` is a keycap display, not key handling; `ModelSelector` keymap is only for its own popup) | **Missing prop/behavior**: keyboard cursor model (arrow/enter), cursor marker, hint text slot |
| Per-option/per-question testIDs + stable `approval-*` ids | 26 distinct `approval-*` ids in the card: `approval-card`, `-state-title`, `-deadline`, `-question`, `-risk`, `-deadline-pause/resume`, `-conflict`, `-readonly`, `-batch`, `-prompt-input`, `-sensitive-toggle`, `-prompt-submit`, `-option-<id>-row`, `-option-<id>`, `-option-marker-<id>`, `-skip`, `-submitting`, `-cancelled`, `-timed-out`, `-answered`, `-answered-status`, `-answered-note`, `-question-<qid>`, `-answer-<qid>`, `-question-<qid>-option-<oid>`, `-question-<qid>-input`, `-question-<qid>-submit`, `-question-<qid>-skip` (`messages.tsx:1443,1457,1480,1499,1509,1520,1872-2275`) | `Confirmation` only derives `${testID}-approve|-deny|-status` (`ai.tsx:2492-2498`); `AskCard` root `testID` only (`solid-ai.tsx:1030`); `Questionnaire*` parts take `testID` if the caller provides them | **Missing props**: per-option/per-question `testID` factories; callers could pass testIDs to Questionnaire parts, but actions dynamically generated from `options[]`/`questions[]` would need a `testID` callback |
| Localized chrome | zh/en keys `approval.*` (`locales/zh-CN.json:2074-2121, 2291-2352, 2925-2927`; `locales/en.json` same lines); `conversation-i18n.tui.test.tsx:69-134` | sg defaults are English strings (`"Deny"`, `"Approve"`, `"Needs your decision"` `ai.tsx:2492-2493`, `solid-ai.tsx:1031`) with no locale import; most are overridable via props, but `Confirmation` has no description/confirm slot for server-refusal chrome | **Missing**: provider copy for all protocol states (or a slots API); not adoptable as-is without overriding every string |
| Protocol tests (invariant) | 6 approval test files: 28 test declarations, 95 `expect(` calls, 82 `id:approval-*` selector occurrences; across all 12 tracked test files that mention `approval-`: 132 `approval-*` tokens, 110 `id:approval-*` selector occurrences, 25 distinct selector literals | — | Any replacement must keep all of them and is not possible without the props above; see C.4 counts |

### 1.2 Every missing prop/slot on the sg decision components

`Confirmation` (`ai.tsx:2444-2458`; body `:2461-2505`) has
`title`, `description`, `status`/`defaultStatus` (only
`pending|approved|denied`), `approveLabel`, `denyLabel`, `approvedLabel`,
`deniedLabel`, `onApprove`, `onDeny`, `onStatusChange`, `testID`, `style`.
Missing for Keel: `deadline`/`remaining`/`expired`, `paused`/`pausedAt`,
`onAdjustDeadline`/`adjusting`/`canAdjust` (or a pause/resume control slot),
`allowFreeText`, `sensitive` + masked input/reveal toggle + hints, `options[]
{label, description, recommended, disabled}` with per-option testIDs and
action-button semantics, `questions[]` batch model with per-question
answers/skip/remaining/locking, `skipAllowed`/`canSkip`, `readOnly` + reason
copy, `conflict` slot, `submitting`, `timeout`/`cancelled` states, `answer` +
`answeredBy`/`answeredAt` receipt, keyboard cursor state/behaviour (arrow/enter,
marker, hint), terminal-cursor and batch testID factories, and a slot for
typing-pause self-heal lifecycle (blur/background/unmount resume retry).

`AskCard` (`solid-ai.tsx:1016-1022`, body `:1027-1061`) has `question`,
`options?: string[]` (flat strings only), `onAnswer?`, `eyebrow?`, `style`,
`testID`. Missing: all of the above except question/eyebrow and a disabled
record face (`onAnswer` absent); it has no answer body/status/actor/time/note
and no option descriptions/recommended/disabled/testIDs.

`Questionnaire*` (`solid-ai.tsx:1563-1813`) has a wizard shell (`Progress`,
`Item`, `Title`, `Description`, `Choices`, `Choice`, `ChoiceDescription`,
`Input`, `Error`, `Actions`, `Previous`, `Skip`, `Next`, `Submit`). `Choice`
(`:1617-1630`) supports `checked`, `type: radio|checkbox`, `shortcut`,
`accessibilityLabel`, `onPress`, `disabled`, `style`, `testID`. `Input`
(`:1710-1717`) supports `value`, `onChange`, `placeholder`,
`accessibilityLabel`, `style`, `testID`. Missing: per-question durable
answer/lock model, batch remaining count, per-question skip gating, deadline/
pause/resume, sensitive masked field + reveal + hints (`QuestionnaireInput`
has no `masked`/`onSubmit`), `readOnly` reason face, conflict/submitting/
timeout/cancelled states, answered receipt facts, keyboard cursor model, and
`skipAllowed`/`canSkip` capability gating; the wizard's Previous/Next and
`Question x of y` progress (`solid-ai.tsx:1572-1578`) also contradict the
independent-lock contract. The `Questionnaire*` parts are fine as *presentation
primitives* but cannot host the card's protocol without changing its
interaction and tests.

## 2. ModelSelector vs SessionModelPicker

Keel picker: `SessionModelChip` (`web/src/screens/model-picker.tsx:145-180`),
`PickerModelRow` (`:182-277`), `PickerGroups` (`:290-445`), and
`SessionModelPicker` (`:450-632`), opened by `openModelPicker` (`:65-76`) and
`selectModel`/`confirmSurfaceSwitch` (`:101-135`). It is a Dialog with a
scrollable model list, not a popup.

What the picker shows that `ModelSelector` (`ai.tsx:2512-2764`) cannot express:

| Picker need | Keel evidence | sg `ModelSelector` capability | Missing prop/slot |
| --- | --- | --- | --- |
| Session choice vs tenant default (read-only), "未选择 · 使用租户默认", read-only badge, tenant note, wire identity | `model-picker.tsx:488-549` (`modelPicker.current`, `currentEmpty`, `tenantDefault`, `readOnly`, `tenantNote`, `selectionLabel`) | popup only lists `models: ModelOption[]` + efforts (`ai.tsx:2521-2535`), single `value`; no concept of a second read-only selection or free text | `header`/`footer` slots or `comparison`/`note` slot; currently no slot at all (`ai.tsx:2663-2761` renders only model section + effort section) |
| Reset action in dialog footer | `model-picker.tsx:470-484` (footer Button `disabled={!session()}`) | none (no footer/action slot) | `footer` slot or `onReset` prop |
| Provider logo + readable provider group headings + wire id detail | `model-picker.tsx:215-219` `ProviderLogo`, `:417-442` group header with `ProviderLogo`, name, optional wire id | `ModelOption.icon?: IconName` (`ai.tsx:2517`) only draws a lucide icon (`:2709`), no custom component, no group headers | `renderOption`/`iconNode` + group/section slot |
| Facts line (context window, input formats, tools, reasoning levels, surface) | `model-picker.tsx:238-240` `modelFacts(...) · surfaceFact(...)` | `ModelOption.detail?: string` (`ai.tsx:2515`) is a single 10 pt line; no second line/badge slots | richer `renderOption` (Keel needs 4 line kinds: title, facts, price+free badge, reasoning control) |
| Price summary + free badge | `model-picker.tsx:244-260` (`outputPriceSummary`, `Badge variant="success"`) | none | `renderOption` / trailing slot |
| Reasoning level radio group per row | `model-picker.tsx:261-274` (`RadioGroup` per model row) | efforts are a global single set for the whole popup (`ai.tsx:2724-2760`), not per model; `effortLabels` map only | per-option effort levels/radio, or `renderOption` |
| Current badge (`本会话使用中` / `租户默认`) and highlighted current row | `model-picker.tsx:197-237` (`isCurrent`, `picker-current-badge`) | only `chosen` check icon (`ai.tsx:2716-2718`); no badge slot | `renderOption` / `badge` slot |
| Surface-switch confirm (warning badge, reason, target, Cancel/Apply) | `model-picker.tsx:551-...` `surface-switch-confirm`, `confirmSurfaceSwitch` `:120-135` | none; `ModelSelector.choose` applies value immediately (`ai.tsx:2570-2575`) and closes; no confirm gate | controlled `open`, `onSelect` defer/confirm slot, `footer` actions |
| Registry note (unavailable/not-wired + technical detail disclosure) | `model-picker.tsx:325-384` (`model-registry-note`, redacted detail) | none | `note` slot/component |
| Empty state + action to settings; loading state | `model-picker.tsx:388-416` (`model-picker-empty`, `model-picker-empty-action`), loading row `:363-373` | none (popup shows an empty model section) | `empty` slot / `note` slot |
| Controlled open | `model-picker.tsx:59,65-76,454-469` (`pickerOpen` signal, route/active gate, `Dialog open/onOpenChange`) | internal `open = signal(false)` (`ai.tsx:2544`), Popover `onOpenChange` only sets internal state (`:2615-2623`); no `open`/`onOpenChange` props | `open`, `defaultOpen`, `onOpenChange` |
| Trigger is the header chip and opens a Dialog, not a 26 pt popup | `SessionModelChip` `model-picker.tsx:145-180`; `Button`/`IconButton` with `brain` icon | trigger hardcoded 26 pt (`ai.tsx:2643`) with `current?.icon` and title, `compact` maxWidth only (`:2652`) | `trigger` slot / `triggerLabel`; not needed if a Dialog composition is offered |

Conclusion (C.3): **keep the picker now; revisit when `ModelSelector` gains
controlled open + header/footer/note slots + a row renderer (or a new
`PickerDialog` composition)**. It already uses kit/sg `Dialog`, `Button`,
`Badge`, `Card`, `RadioGroup`, `ScrollArea`, `Separator`, `ProviderLogo`.

## 3. Context, Sources and data-driven components (no invented facts)

### 3.1 Context usage

- Available facts today: `ModelView.properties.contextWindow` is on the wire
  (`web/src/data/contract.ts:491-498`, parsed in `web/src/data/wire.ts:403-411`
  and shown in model facts `wire.ts:409-421`) and in the catalog
  (`web/src/data/model-catalog.ts:24,131,...`); `RunSummary.tokensIn/tokensOut`
  (`packages/chat-surface/src/types.ts:89-99`) are **per-run** totals from
  `run.finished` (`web/src/data/wire.ts:48-60,177-195`); the status pane only
  **sums** them across runs (`web/src/screens/session-status-pane.tsx:120-135`,
  fact rendered `:482-490`). `ConversationView` (`types.ts:271-283`) carries no
  `contextUsage`/used-context field; compaction's `tokensBefore` is an event
  payload detail (`web/src/data/fixture.ts:3519,3602`; compaction payload in
  `internal/compaction/compact.go:188`) and not in the conversation projection.
  The server does have an estimator, `EstimateContextTokens` /
  `ContextUsageEstimate` (`internal/compaction/tokens.go:254-313`), used for
  compaction — it is not exposed by the conversation projection.
- Decision: **do not mount `Context` (`ai.tsx:2375-2436`) or `ContextRing`
  (`solid-ai.tsx:1080-1184`) and do not compute a client-side "used" value from
  `tokensIn/out` (those are cumulative run usage, not window occupancy)**. The
  status pane's `输入 2.2k · 输出 268` is truthful per-run usage, not a fake
  context ratio. Evidence asserts no ContextRing/Context control is mounted
  (C.5 matrix `context-absent`, and the new TUI test case).
- Data request (recorded in `upstream-requests.md` / evidence report): expose
  `contextUsage: { used, window, breakdown? }` on `ConversationView` (or a
  per-run `contextTokens` on `RunSummary` derived from
  `EstimateContextTokens` with `window` = the effective model's
  `properties.contextWindow`); then mount `ContextRing` (composer) and `Context`
  (status pane) with real numbers. `window` alone is not enough; `used` must be
  server-authoritative.

### 3.2 Sources / citations

- There are no structured sources/citations fields in the projection:
  `packages/chat-surface/src/types.ts` has only `WorkSegment`, `ToolCallView`,
  `TurnView`, `RunSummary`, `DecisionView`, `QueueItemView`,
  `ConversationView`; backend grep finds skills/plugin resources only, no
  message-level `sources[]`/`citations[]`. Assistant text is a Markdown string
  (`TurnView.assistantOutput`), links are plain Markdown.
- Decision: **do not mount `Sources` (`ai.tsx:2222-2288`) or `InlineCitation`
  (`ai.tsx:2290-...`)**; record the data request: structured
  `sources[]`/`citations[]` per assistant message (`{id,title,url?,snippet?}` +
  spans/anchor positions for inline citations), then mount them.

### 3.3 Data-driven sg components

No transcript projection field exists for: plan/task items (`Plan`/`Task`),
checkpoints (`Checkpoint`), stack frames (`StackTrace`), test results
(`TestResults`), changed-file trees (`FileTree`), terminal blocks (`Terminal`),
subagent steps (`Subagent` — lives in the run/collab rail
`SubagentView`, `web/src/data/contract.ts`), background task notices
(`TaskNotice` — no notice event mapping in `TurnView.postTurnEvents`, which is
`{kind, seq, note?}` only, `types.ts:101-116`), and structured diffs. `Plan`,
`Task`, `Checkpoint`, `StackTrace`, `TestResults`, `FileTree`, `Terminal`,
`Subagent`, `TaskNotice`, `DiffStats`/`DiffView` stay unmounted; domain UIs own
their views.

`StepRow` diff evaluation (task C.3): sg `Step.patch?: string`
(`solid-ai.tsx:827-839`), `StepRow` renders `DiffView`/`DiffStats` when `patch`
is set (`:886-935`), `DiffStats` `:1405-1412`, `DiffView` `:1416-...,`
`patchStats` `:1394-1402`. Keel's `ToolCallView` (`types.ts:70-78`) has
`toolCallId`, `name`, `args`, `result`, `error`, `startedAt`, `finishedAt` — **no
`patch` field**; `tool.result` payload (`web/src/data/wire.ts:38-46`) carries
`content[].text`/`details` and `isError`, no structured patch. Decision: Tool
rows stay sg `Tool`; if `ToolCallView` later gains a structured `patch`
(server/plugin contract), a patch tool call can map to `StepRow` with localized
`labels` and keeps `Tool` for input/output. Record as a follow-up, not mounted
today.

## 4. Safe sub-piece evaluation (task C.4) — keep unchanged

Candidates evaluated against the full approval protocol suite:

1. **Option rows/buttons on sg-backed kit components — already true, no change
   needed.** Both the single-option row (`messages.tsx:2113-2186`), the
   batch-question option/skip/submit buttons (`messages.tsx:1479-1533`), the
   skip button (`:2193-2204`) and the sensitive toggle (`:2064-2072`) are kit
   `Button`, and `web/src/ui/kit/components/button.tsx:42` imports `Button as
   GlassButton` from `solid-glass` (the one door). No new sg AI component is
   involved; nothing to adopt.
2. **`AskCard` for the record-only answered receipt — rejected.** `AskCard`
   (`solid-ai.tsx:1027-1061`) renders question + `options: string[]` as dimmed
   28 pt pills when `onAnswer` is absent; it has no answer body, no
   `answeredBy`/`answeredAt`/irreversible note, root-only `testID` (the receipt
   tests address `approval-answered`, `approval-answered-status`,
   `approval-answered-note` — `approval-answered-receipt.test.tsx:14-29`,
   `approval-answered-layout.test.tsx:60-103`), and its default eyebrow is
   English `"Needs your decision"` (mixed language in zh). Using it would mean
   deleting/rewriting receipt facts and layout guards — a component swap, not a
   safe sub-piece.
3. **`QuestionnaireChoice`/`QuestionnaireInput` for option rows or free text —
   rejected.** `QuestionnaireChoice` is `role="radio"|"checkbox"`
   (`solid-ai.tsx:1641`) and a 44 pt card with a persistent checked indicator
   (`:1649-1662`), while Keel options are one-shot action buttons (a press sends
   the answer; server status is the only truth — `messages.tsx:2099-2101`),
   must be 56 pt tall and inside the viewport (`approval-layout.test.tsx:33-51`)
   and must keep `approval-option-<id>` as `Button` roles/names (tests press
   them and read `aria-label` = option label). `QuestionnaireInput`
   (`solid-ai.tsx:1710-1748`) lacks `masked` and `onSubmit`, so the sensitive
   free-text control cannot move to it.
4. **`Confirmation` — rejected** for the missing protocol listed in §1.2 (no
   state machine beyond approve/deny; `ai.tsx:2442` statuses are only
   `pending|approved|denied`).

**Result: keep ApprovalCard, BatchQuestionRow, SessionModelPicker and
SessionStatusPane unchanged; no selector moved, no test edited, no sg AI
component newly mounted.** Verified counts at base `3716ee453`:

- 6 approval test files (`approval-answered-layout`, `approval-answered-receipt`,
  `approval-batch.tui`, `approval-layout`, `approval-prompt.tui`,
  `approval-visibility`): 28 test declarations, 95 `expect(` calls, 82
  `id:approval-*` selector occurrences. Focused TUI run: 24 passed, 0 failed,
  4 skipped (the two pixel-layout cases ×2 self-skip on the terminal grid);
  headless run of the pixel/fifecycle files: see evidence report (`tui`/
  `headless` log binding).
- All tracked test files that mention `approval-`: 12 files, **132**
  `approval-*` tokens, **110** `id:approval-*` selector occurrences, **25**
  distinct selector literals (23 concrete including the
  `approval-sensitive-harness` root, plus 2 templated option ids that expand
  to concrete ids). The task text's "~129 approval selector assertions" is
  not exactly reproducible at this base; the nearest measurement is 132
  `approval-*` tokens / 110 `id:approval-*` references / 25 distinct literals
  (recorded honestly rather than rounded).
- All 25 distinct selectors remain addressable in the captured states: the
  Slice C TUI test (`approval-model-ai-elements.tui.test.tsx`, 4/4 PASS) pins
  the keep-unchanged decision, and the evidence matrix asserts every one of
  the 25 selector literals is present across the captured states (C.5).

No product code, no locale, no sg pin/theme/`nsh.json` change. The Slice C test
additions are test-only: `approval-conversation.harness.tsx` gains `cancelled`
and `conflict` (real 409) scenarios; `approval-model-ai-elements.tui.test.tsx`
is new and pins: (1) the approval protocol card (open/typing-pause/pause-resume/
batch lock/skip/timeout/cancelled/readonly/conflict) and that no sg
`Confirmation`/`AskCard` chrome replaces it; (2) the answered receipt facts and
that it is not an `AskCard` record; (3) the model picker's session/tenant/reset/
empty/error/surface-switch states and that no sg `ModelSelector` popup
(`role=menuitem`) is mounted; (4) no `ContextRing`/`Context` is mounted and the
status pane shows only the summed run usage. `scripts/web-tests-shards.json`
declares the new test in shard c (209 files: a=68, b=69, c=72; `--check` PASS).

## 5. Residuals / observations (honest, not fixed here)

- **Pre-existing mixed-language conflict copy (not introduced by Slice C).**
  The store's decision-conflict sentences are hard-coded Chinese strings
  (`web/src/data/store.ts:5114,5117,5120,5122,5152,5157-5213`) and are not
  locale keys; in an English interface the `approval-conflict` line still shows
  Chinese. This predates Slice C and the locale spec explicitly deferred the
  approval card; Slice C keeps behavior unchanged and records it as a residual
  (the en conflict screen's chrome is English; the inline refusal sentence is
  Chinese in both locales). No new locale keys or product change in this slice.
- **`approval.empty.title/body` locale keys are unused** (`locales/*.json:2115-2116`
  exist; no source references them in `web/src`). Pre-existing; not touched.
- **sg `Confirmation`/`AskCard`/`Questionnaire*` defaults are English** with no
  i18n import; all copy is prop-driven (true for `Confirmation` labels/
  `AskCard` eyebrow/`Questionnaire` parts, but the protocol states have no
  props to localize at all).
- **`AttachmentMedia` and `Suggestion` asks from earlier slices are shipped in
  the pin**: `sg-v2.4.2` includes commit `43fae2a` (AI-elements consumer asks:
  `Suggestion` `layout="rows"`/`rowMinHeight`/per-item `testID`,
  `AttachmentMedia` `variant="image"` children, `MessageHeader`/`MessageFooter`
  `testID`; `ai.tsx:822-884, 2815-2935`, `solid-ai.tsx:502-511, 546-553`), so
  those two C.2 drafts are recorded as resolved upstream; the residual
  `AttachmentMedia` ask is a non-square preview box (Keel keeps its 280×158
  thumbnail block outside the 40 pt square — `attachment-row.tsx:266-271`).
- **Vision limitation**: the capture environment's vision model receives only a
  text description of screenshots (no pixels); Slice C evidence claims
  DOM/text/geometry/luminance facts, not a visual PASS. Shots live in the
  bundle for human/vision review.
- Native macOS evidence is not captured here (Slice D owns it).
