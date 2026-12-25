# Design: keel-ai-elements-adoption (#604)

Baseline: `origin/main` `4b2d5efcbac55d3f223a8a9382497a5ab54caca8`; pinned sg
`sg-v2.2.0` (`731782b05e6abdec38ca6fd8d95dec727470655e`); NSH 0.10.1.
`file:line` anchors are against that baseline; Slice A refreshes them.

## 1. Inventory: sg AI kit surface (what is actually there)

`web/src/ui/solid-glass.ts:26` does `export * from
"../../../third_party/nsh-solid-glass/src/sg/index"`; `src/sg/index.ts:45-46`
re-exports `./kit/ai` and `./kit/solid-ai`. `INTEGRATION.md:614-635` lists the
set; verified exports and props:

### `src/sg/kit/ai.tsx` (Patterns and base, 3406 lines)

| Family | Exports (line) | Key props / behaviour | Limits |
| --- | --- | --- | --- |
| Message | `MessageGroup` (387), `Message` (398), `MessageAvatar` (432), `MessageContent` (481), `MessageHeader` (512), `MessageFooter` (551) | align start/end, avatar `icon`/`name`/`src`/`footer` lift, header `name`/`detail`/`icon`/ghost, footer ghost; `MessageScroller` context not used | props are data-shaped; `MessageGroup`/`Message`/`MessageContent` take `testID` (`MessageContentProps` :472-477), `MessageHeader`/`MessageFooter` do not (wrap with View testID if tests need; `MessageFooterProps` :541-547, `MessageHeaderProps` :499-508) |
| Bubble | `BubbleGroup` (215), `Bubble` (315), `BubbleContent` (351), `BubbleReactions` (244) | variants default/secondary/muted/tinted/accent/outline/ghost/destructive, 19.6 radius | reactions need reaction data (none in Keel) |
| Scroller | `MessageScroller` (596), `MessageScrollerViewport` (631), `MessageScrollerContent` (692), `MessageScrollerItem` (707), `MessageScrollerButton` (724) | follows end; `atEnd` threshold 32; jump-to-latest button; viewport is a plain `Scroll`; `MessageScrollerContent` gap 24 | **no virtualization/List/recycling, no `maintainVisibleContentPosition`, no per-session offset restore, no page keys**; every child mounts |
| Attachment | `Attachment` (780), `AttachmentMedia` (832), `AttachmentContent` (880), `AttachmentTitle` (898), `AttachmentDescription` (917), `AttachmentActions` (936), `AttachmentAction` (964), `AttachmentTrigger` (977), `AttachmentGroup` (994) | statuses idle/uploading/processing/done/error; sizes default/sm/xs; orientation horizontal/vertical; remove/trigger actions | `AttachmentMedia` props include `variant: "image"` doc ("lets an Image child fill") but **renders no children** (`ai.tsx:842-868`) |
| InputGroup | `InputGroup` (1035), `InputGroupInput` (1077), `InputGroupTextarea` (1106), `InputGroupAddon` (1204), `InputGroupButton` (1236), `InputGroupText` (1252) | stacked composer frame / inline form frame; textarea `onSubmit`, `maxHeight` 180; input `maxHeight` | plain `nsh/base` input/textarea — no RichEditor, no paste/HTML, no command/completion hooks |
| CodeBlock | `CodeBlock` (1283), `CodeBlockHeader` (1315), `CodeBlockTitle` (1336), `CodeBlockActions` (1350), `CodeBlockCopyButton` (1363), `CodeBlockLine` (1428), `CodeBlockContent` (1476), `CodeBlockFooter` (1513) | code + language + copy action; used by `Tool` | — |
| Trace | `Trace` (1645), `TraceLine` (1606), `TraceIcon` (121), `TraceTitle` (137), `TraceDescription` (142), `TraceCollapsible` (1577), `TraceCollapsibleTrigger` (1547), `TraceCollapsibleContent` (1588) | `title`/`description`/`status`/`icon`/`statusText`/`open`/`defaultOpen`/`onOpenChange`/`accessibilityLabel`/`testID`; the status word is caller-supplied via `statusText` (`TraceProps` :1629-1642 has **no** `statusLabels`; only `Tool` :1908-1926 has `statusLabels`; `TraceLine` renders no word when `statusText` is absent); `quietSurface` muted fill | body mounted only while open; testID lands on the trigger `TraceLine` |
| Marker | `Marker` (1710), `MarkerIcon` (1770), `MarkerContent` (1779) | legacy divider/pill with `label`/`icon`/`tone`; upstream variants `default`/`separator`/`border` | — |
| Reasoning | `Reasoning` (1841) | `streaming`, `duration` (ms) + `durationLabel` (preferred override), `title`, `streamingLabel`, `streamingDescription`, `streamingStatusLabel`, `thoughtForLabel`, `open`/`defaultOpen`/`onOpenChange`, `testID`, `accessibilityLabel`; auto-opens while streaming, closes after if user did not toggle; body border-left plain disclosure; string child rendered 13/21.125 muted | body has no paragraph when JSX child given; `accessibilityLabel` defaults to summary |
| Tool | `Tool` (1929) | `title`, `status` running/done/error/denied, `description`, `input`/`output` (CodeBlock, 180/240 max height), `inputLabel`/`outputLabel`/`copyLabel`/`copiedLabel`, `language`, `open`/`defaultOpen`/`onOpenChange`, `children` after input/output, `statusLabels`, `testID`, `accessibilityLabel` | renders input then output then children (no custom order or result-only child placement); no built-in "waiting" text |
| ChainOfThought | `ChainOfThought` (2002), `PlanStep`/`Plan` (2042-2058), `TaskItem`/`Task` (2090-2106), `QueueItem`/`Queue` (2134-2150) | step statuses, progress labels, titles | data not in Keel projection |
| Sources | `Sources` (2218), `InlineCitation` (2275), `Source` | title/url/snippet cards, citation press | data not in Keel projection |
| Context | `Context` (2358), `ContextUsage` | `used`/`total`/`label`/`usageLabel`/`breakdown` | used tokens not in projection |
| Confirmation | `Confirmation` (2433), `ConfirmationStatus` | `title`, `description`, `status` pending/approved/denied, `approveLabel`, `denyLabel`, `approvedLabel`, `deniedLabel`, `onApprove`, `onDeny` | single approve/deny; no deadline, pause, free-text, sensitive, batch, skip, recommendation, terminal timeout/cancel/answered receipt |
| ModelSelector | `ModelSelector` (2508), `ModelOption` | model + effort popup; `value`/`onChange`/`efforts`/`effort`/`onEffortChange`/`locale labels`/`compact` | no slots for session/tenant comparison, reset, provider logo/facts, confirm |
| Checkpoint | `Checkpoint` (2663) | ready/restored/pending, restore action | no chat data |
| Suggestion | `Suggestion` (2708), `SuggestionOption` | wrap row of pills, `onSelect`, `value`, `title` | 11 pt pills, no per-option `testID`, no touch size prop |
| StackTrace | `StackTrace` (2779), `StackFrame` | frames | no chat data |
| Subagent | `Subagent` (2853), `SubagentStep` | name/description/status/steps | `SubagentView` lives in run/collab rail |
| Terminal | `Terminal` (2910), `TerminalLine` | title/status/cwd/lines | no chat data |
| TestResults | `TestResults` (3023), `TestCase` | results + summary | no chat data |
| FileTree | `FileTree` (3230), `ChangedFile` | changed files | no chat data |
| PromptInput | `PromptInput` (3288) | plain textarea + attachments + send/stop + modelSlot/footer/header + testIDs (`prompt-send`/`prompt-stop`) | no RichEditor, queue/guide, commands, completion, attachments picker, draft |
| Chat | `Chat` (3388) | `MessageScroller` + optional composer/header + jump button | bundles non-virtualized scroller |

### `src/sg/kit/solid-ai.tsx` (Upstream-parity components, 1694 lines)

| Component | Line | Notes |
| --- | --- | --- |
| `Composer`, `ComposerFooter`, `ComposerFooterEnd`, `ComposerPick` | 115, 213, 236, 265 | glass composer pane, plain multiline input, send/stop mark, footer row; `ComposerPick` 24 pt popover trigger |
| `StatusGlyph`, `STATUS_FIGURES`, `Activity`, `Figure` | 516, 489 | Canvas dots for thinking/searching/running/writing/compacting; reduced-motion static |
| `RollingNumber` | 560 | 350 ms count animation |
| `formatDuration(seconds)` / `useElapsed(since)` | 593, 600 | **English** `8s`/`1m 15s`; seconds-based; locale-neutral only if hidden |
| `TurnStatus` | 655 | glyph + optional label + elapsed (hidden until ≥1 s) + tokens (`RollingNumber` + `tokensLabel`) + optional trailing + optional `children` disclosure (`defaultOpen`); testID, `since` epoch ms |
| `StepGroup`, `StepList`, `StepRow`, `OutputBlock` | 861, 826, 775, 751 | steps with `status` running/done/error, `detail`/`detailLabel`, `output`, `error`, `patch` (auto `DiffView`/`DiffStats`), default labels `Input`/`Output`/`Error` overridable via `labels`; summary builders `ranLabel`/`runningLabel`; `StepRow` has no `testID` on inner lines but root `testID` |
| `AskCard` | 911 | question + string options; no `onAnswer` = record |
| `ContextRing`, `compactTokens`, `ContextPart` | 978, 956 | ring + popover breakdown; requires `used`/`window` |
| `TaskNotice` | 1087 | notices with `completed`/`failed`/`stopped` + note |
| `DotLoader` | 1123 | three dots; reduced motion static |
| `Tag` | 1182 | 28 pt chip with icon/progress/error/armed/onRemove/removeLabel; text or children |
| `patchStats`, `DiffStats`, `DiffView` | 1278, 1289, 1300 | unified patch parser/rendering |
| `AgentPanel`, `PanelRow` | 1367, 1417 | panel + rows |
| `Questionnaire*` | 1447-1692 | wizard: progress/item/title/description/choices/choice(radio/checkbox, shortcut)/input/error/actions/previous/skip/next/submit; choices min 44 pt; buttons 32 pt |

`ai.test.tsx` (257 lines) and `solid-ai.test.tsx` (122 lines) drive fixtures
`ai.fixture.tsx` (459 lines) and `solid-ai.fixture.tsx`; every component has a
live gallery test (transcript follow/jump, composer send/stop/attachments,
reasoning auto-open, tool statuses, confirmation, model selector, code copy,
sources/citation, plan/task/queue/context, checkpoint/suggestion,
stacktrace/subagent/terminal/test-results, file tree, raw scroller; composer,
status glyph/turn status/rolling, steps/diff/output, ask card/context ring,
task notice/loader/tag, agent panel/attachment, questionnaire). Tests assert
the rendered app, not styles — the same approach Keel's evidence uses.

## 2. Inventory: Keel chat surface and component map

| Keel surface (file:line) | sg target | Class | Notes / Keel-only capability |
| --- | --- | --- | --- |
| `UserInputRow` (messages.tsx:150) | `Message align="end"` + `MessageContent` + `BubbleGroup`/`Bubble align="end"`/`BubbleContent`; `MessageFooter` for copy/time | **adapt** | attachments stay `AttachmentRow` (Slice B) above the bubble; guide/downgraded Badges stay kit/sg; `TextView` for user text stays (rich text); per-input copy/time in footer; guide badge + `input.consumed/pending/inert` state |
| `AssistantHeader` (messages.tsx:857) | `MessageHeader` (name "Keel", detail `#ordinal`) + `MessageAvatar icon="sparkles"` | **adapt** | `spark`→`sparkles` icon map; ordinal `#N` in detail |
| Assistant text row + `AssistantText` (messages.tsx:325) / `MessageResponse` (message-markdown.tsx:65) | `MessageContent` row; markdown body stays `nsh/base TextView` via `MessageResponse` | **adapt row / keep body** | `chat-markdown` spec pins parser; sg `TextView` is a glass panel editor family; streaming caret/pulse stays |
| `ReasoningBlock` (messages.tsx:260) | `Reasoning` (ai.tsx:1841) | **adapt** | per-segment un/mount keys, `expandedThinking` map → controlled `open`/`onOpenChange`; `testID=reasoning-<turn>-<segment>`; `title` localizes streaming/settled labels; `durationLabel` ("思考 · 持续了 N 秒") when settled; streaming description = lastLine; `conversation.thinking.a11y`; compact `MessageResponse` body |
| `ToolRow` (messages.tsx:386) | `Tool` (ai.tsx:1929) | **adapt** | `title=call.name`; status from `toolTone` (running/done/failed; ChatView has no `denied` state); `description=formatArgs(...) + duration`; `input=argumentBody(args)`; `output=resultText()` (MCP indexed text first, result fallback); `inputLabel=t("conversation.tool.args")`/`outputLabel=t("conversation.tool.result")`; `statusLabels` for running/done/failed needs **new** zh-CN/en keys (existing `conversation.tool.*` has no status words and no `denied`; no mixed-language default); children: `PluginToolRendererSlot` + `McpAppSlot` + waiting text (`conversation.tool.waiting`); defaultOpen when `hasPluginToolRenderer`; `testID=tool-...`; result-first→input/output order accepted delta |
| `ToolFamilyGroup` (messages.tsx:482) | `Trace` (ai.tsx:1645) wrapping `Tool` rows (or `StepGroup`) | **adapt** | `title=familyLabel`, `description=familyDetail/count`, `icon=FAMILY_ICON`, `status` from failed/running, default open when plugin renderer; `testID`/`accessibilityLabel` localized; family grouping stays `tool-families.ts` |
| `ToolGroup` (messages.tsx:520) | `Trace` (or `StepGroup` when every call is a plain step) with `Tool`/`StepRow` children | **adapt** | default collapsed remains pinned by tests (`conversation.tui.test.tsx:137-159`, `App.tui.test.tsx:778`); `summarizeCalls` stays the summary builder; `activity-group-<segment>` testID; waiting/preparing text in body; plugin-rendered opens by default |
| `WorkActivityRail` (messages.tsx:570) | `Reasoning`/`Tool`/`Trace` provide own body borders; rail is a Keel decoration | **adapt (drop or keep layout-only)** | sg Reasoning has left border; Trace quietSurface is a pane; decide visual in Slice A evidence: drop Keel rail (sg components carry their own visual) or keep layout-only spacing — no sg restyle |
| `RunSummaryRow` (messages.tsx:592) | kit Badge/Dot + text (sg-backed); optionally `TaskNotice` for notices? | **keep** | Ledger facts: state, duration, tokens in/out, model display name (wire id only in accessible name), stop-reason note; `TaskNotice` needs notice objects with statuses (gap: no event mapping; record) |
| `CompactionRow` (messages.tsx:834) | `Marker` (legacy divider form) | **adapt** | `label=t("conversation.compacted")`, `icon="clock"`, note below as body/Text; keep test expectations |
| guide divider (messages.tsx:1283) | `Marker` (legacy) | **adapt** | `label=t("conversation.segment.guideDivider")` |
| `CopyPress` / `ActionLine` (messages.tsx:931, 971) | `MessageFooter` + kit Button; time from #601 | **adapt** | reveal-on-hover fallback (pointer vs touch/terminal), copied label, time `#601`; `MessageFooter` has no testID prop — wrap with View testID if tests need |
| `TurnErrorBanner` (messages.tsx:698), `OfflineBanner` (:788), `InlineError` (:666) | kit Alert/Card/Badge/Button (sg-backed) | **keep** | sg has no alert/error banner component; kit Alert is sg `Alert`; keep retry/detail fold behavior; `Collapsible` trigger a11y tests (`Turn failed >> details`) updated where kit Collapsible changed |
| `RetryPress` (messages.tsx:646) | kit Button (sg-backed) | **keep** | — |
| `ExternalRunRow`/`ExternalEventRow` (messages.tsx:1055, 1010) | inside `Tool`/row children | **keep** | plugin contribution + text fallback; `oar-run.harness.tsx` |
| `QueuePanel` (messages.tsx:2336) | sg `Queue` evaluated | **keep/remove** | no product caller; sg `Queue` has `status` per item not in `QueueItemView`, no remove/actions; Slice B decides remove-dead or keep |
| `GuideWaitingRow` (messages.tsx:2293) | `AskCard`/`Suggestion`? | **keep** | tail-of-stream queued guide with stopping/waiting state; no matching data model in sg |
| `EmptyConversation` (messages.tsx:2389) | `Suggestion` (ai.tsx:2708) for rows; title/description kit | **adapt** | welcome rows 56 pt touch floor vs sg pills; per-row `conversation-welcome-suggestion-N` testID has no sg prop — wrapper `View` testID or upstream `testID` factory; `onSelect` prefills; suggestions only prefill |
| `ApprovalCard` (messages.tsx:1543), `BatchQuestionRow` (:1409) | `Confirmation`/`AskCard`/`Questionnaire*` evaluated | **keep + upstream request** | Keel-only: deadline countdown, pause/resume + typing-pause self-heal/blur/unmount retry, sensitive mask/reveal, batch independent locking, remaining, skip/recommended/descriptions, readonly/conflict/timeout/cancelled/answered receipt, per-option testIDs; exact ask in Slice C |
| `Composer` (composer.tsx:258) | `ComposerFooter`/`ComposerFooterEnd`, `Tag` | **partial adapt** | chrome stays `ComposerSurface` + `RichEditor`/`Input`; footer row via sg ComposerFooter(End); `composer-queue`, `composer-queue-item-N`, `composer-queue-count` stay; mode `Tabs`/attach/stop/send remain kit (sg-backed); `QueueCard` stays Keel |
| attachment chips (composer.tsx:813-833) | `Tag` (solid-ai.tsx:1182) | **adapt** | pending `PendingAttachment[]` (name/mime/size/preview/file) → Tag children text, `icon="image"`, `onRemove` + localized `removeLabel`; keep `composer.attachmentA11y`; no progress until upload (local add) |
| command/completion menus (composer-commands.tsx:77,336; composer-completion.tsx:154) | none | **keep** | business menus (kit/sg popover-backed) |
| `AttachmentRow` (attachment-row.tsx:88) | `Attachment` family (ai.tsx:780-1005) | **adapt** | state map (loading→processing?; keep explicit skeleton/Alert children); `AttachmentMedia` cannot host Image (no children) → keep Keel Image block in a row beside content, or upstream request; keep all `attachment-*` testIDs; download action → `AttachmentAction` or kit Button; `PluginAttachmentPreview` stays; terminal face stays; `AttachmentGroup` for the strip if used |
| `conversation-viewport` / `List` (conversation.tsx:608, 651-707) | `MessageScroller*`/`Chat` | **keep (gap)** | virtualization, scroll intent/offset restore, `maintainVisibleContentPosition`, home/end/page, top collar, `conversation-list` selectors; upstream request for a virtualized scroller or List adapter |
| `ConversationTopCollar` (conversation.tsx:359) | none | **keep** | gradient veil tied to List scroll; not an sg component |
| `ConversationColumn`/`ComposerDock` (kit layout) | none | **keep** | column geometry blocks; composer dock also carries `backToBottom` button; `MessageScrollerButton` evaluated for jump-to-latest where virtualized scroll permits (needs List callback → possible custom button using sg Button) |
| `CommandInvocationRow` (command-invocation.tsx:42) | none | **keep** | command ledger row |
| `FrozenBanner`/`FrozenQueue` (session-freeze.tsx:109,146) | none | **keep** | read-only lock UI; kit Card/Badge/Button (sg-backed) |
| surface dispatch (conversation.tsx:770-839) | none | **keep** | image/realtime/speech/unsupported surfaces |
| `SessionModelChip` / `SessionModelPicker` (model-picker.tsx:145,450) | `ModelSelector` evaluated | **keep + upstream request** | session vs tenant, reset, facts, provider logo, surface-switch confirm, notes; `ModelSelector` insufficient |
| `SessionStatusPane` facts (session-status-pane.tsx:368) | `Context`/`ContextRing` evaluated | **gap** | `contextWindow` exists (`wire.ts:411`), used context tokens do not; no invention |
| running indicator (messages.tsx:1118-1126, 1340-1345 + #601 bottom line) | `StatusGlyph`/`DotLoader`/`TurnStatus`/`RollingNumber` | **adapt presentation after #601** | #601 owns visibility/timestamps; sg `TurnStatus` label localized, `since` omitted (elapsed English formatter) or `formatDuration` not used; reduced motion supported |

Counts: **adapt** 17 surfaces (rows, reasoning, tool rows/groups/families,
markers, action footer/line, welcome suggestions, composer footer + chips,
attachment row), **keep** 18 (approval card, markdown body, virtualized list,
top collar, banners, run summary, queue/guide, commands/completion, freeze,
plugin/MCP/OAR slots, command row, surfaces, status pane, model picker),
**gap/upstream** 8 (virtualized scroller, ApprovalCard protocol card,
ModelSelector slots, context usage, Sources/citations, data-driven
plan/task/checkpoint/stack/test/file/terminal/subagent/notice/diff, reactions,
attachment media image).

### Selector migration (must be explicit in each PR)

Tests reference: `id:conversation-list`, `id:conversation-viewport`,
`id:composer-dock`, `id:composer-input`, `id:composer-send`,
`id:composer-stop`, `id:composer-mode`, `id:composer-mode-guide`,
`id:composer-queue`, `id:composer-queue-item-N`, `id:composer-attach`,
`id:composer-surface`, `id:approval-*` (26 ids), `id:reasoning-<turn>-<seg>`,
`id:activity-group-<seg>`, `id:conversation-welcome`,
`id:conversation-welcome-suggestion-N`, `id:turn-error-banner`,
`id:turn-error-detail`, `id:conversation-offline`,
`id:session-frozen-banner`, `id:frozen-queue`, `id:attachment-*`.
Slice A/B keep every selector above with the same id on the new component
root or a layout-only wrapper; where sg has no testID prop
(`MessageHeader`/`MessageFooter`, `Suggestion` items, `Attachment` children),
the call site wraps with `<View testID=...>` (layout-only) and records it.
`Reasoning`/`Tool`/`Trace` take `testID`; reassign to the rendered node if
sg's testID lands on the trigger (documented in `Trace`: testID on the line;
tests address by label when pressing).

## 3. Gaps, exemptions and upstream asks (detailed)

1. **Virtualized scroller.** `MessageScrollerViewport` mounts every child
   (`ai.tsx:631-690`). Keel pins 1,000-message bounded item counts and
   interaction (`conversation.mounts.test.tsx:19-72`,
   `conversation.tui.test.tsx:64-101`, `openspec/specs/client-shell/spec.md:89-97`).
   Upstream ask: `MessageScroller*` accepting a `List`/virtualized body or a
   `renderItem` API; until then Keel keeps `List`, and `Chat`/`MessageScroller`
   are not mounted (no partial adoption that breaks long sessions).
2. **Approval card protocol.** Needed: title/description/status + deadline
   countdown, pause/resume + pausedAt, typing-pause self-heal/blur/unmount,
   sensitive masked input + reveal, allowFreeText toggle, options with
   descriptions/recommended/disabled, batch questions with independent
   answered/skipped locking + remaining count, skip gating, readonly state,
   conflict/submitting/timeout/cancelled/answered receipt (answeredBy/at),
   terminal cursor keys, testIDs. Proposed upstream API: `Confirmation`
   extensions (`deadline`/`paused`/`onAdjustDeadline`/`sensitive`/`batch`
   slots) or a new `DecisionCard`; Keel records this in Slice C as an
   upstream request and keeps the current card (sg-backed Button/Input/Alert).
   **Slice C evaluation:** the complete protocol-vs-component matrix, every
   missing prop/slot with `file:line` evidence, the ModelSelector/context/
   sources decisions and the keep-unchanged sub-piece evaluation are in
   [`slice-c-evaluation.md`](slice-c-evaluation.md); the upstream issue
   drafts are in [`upstream-requests.md`](upstream-requests.md).
3. **ModelSelector slots.** Session vs tenant read-only comparison, reset,
   facts (context/reasoning levels), provider logo, surface-switch confirm,
   registry note/empty/error — propose `slots: { header?, footer?, note? }`,
   `renderOption`, and controlled open; keep picker until then.
4. **Context usage.** Propose a projection/contract field
   `contextUsage: { used, window }` in `ConversationView` (or per-run
   `contextTokens` in `RunSummary`) from server usage; then mount
   `ContextRing` (composer) and `Context` (status) with truthful numbers.
   Not invented client-side.
5. **Sources/citations.** Propose structured `sources[]`/`citations[]` in the
   assistant message projection; mount `Sources`/`InlineCitation` then.
6. **Data-driven components** (Plan/Task/Checkpoint/StackTrace/TestResults/
   FileTree/Terminal/Subagent/TaskNotice/DiffStats/DiffView): no projection
   fields in the transcript; Slice A mounts `StepRow`/`StepList` for tool
   steps (which gives `DiffStats`/`DiffView` when a tool result carries a
   unified patch — a possible follow-up if `ToolCallView` gains `patch`).
   Others remain unmounted; revisit per feature.
7. **AttachmentMedia image.** `variant: "image"` documents an `Image` child
   but the component renders none (`ai.tsx:842-868`). Upstream ask: render
   `children` in `AttachmentMedia` (or an `image` prop). Until then the
   thumbnail stays a Keel `Image`/`Skeleton` block in the row; no sg style
   override.
8. **Suggestion options touch size + per-item testID.** Welcome rows need
   56 pt/touch 44 and `conversation-welcome-suggestion-N`; sg pills have
   neither. Upstream ask: `size`/`itemTestID`; or call-site layout wrapper for
   touch size (layout-only) + wrapper testIDs. Decide in Slice B with evidence.
9. **Composer rich path.** `Composer`/`PromptInput`/`Chat` cannot host
   `RichEditor` (`client-shell` spec :183-200) nor queue/guide/command/`$`
   completion; adopt their footer/pick/tag pieces only. Record as exemption
   in the Slice B spec delta.
10. **Frozen/read-only, embed, TUI.** `KeelHarnessChatView` (`embed/chat-view.tsx:132`)
    mounts the same `Conversation`; `chatViewComposer` options control
    attachments/queue/guide/send/stop and `chatViewReadOnly` hides the
    composer — all preserved. TUI uses the same components with terminal
    fallbacks (no Image, plain Text rows, text buttons) — preserved.

## 4. Slices

**Slice A — transcript rows, reasoning, tool work, dividers, loading glyph**
(dependency: #601 landed; #602 landed for final geometry/evidence).
Files: `web/src/screens/messages.tsx`, `web/src/screens/conversation.tsx`
(row cell composition only), `web/src/ui/solid-glass.ts` comment,
tests/harnesses/evidence. Acceptance: rows reason/tool/group/family/divider
render sg components; all existing `conversation.tui/web` and
`message-markdown` tests (updated selectors listed) pass; 5 states covered
(running/streaming/thinking/tool/approval/settled/error/empty — approval stays
Keel for Slice C); TUI + web; no sg paint overrides; `sg-no-style-override`
does not scan screens (only kit components) — add a screen-level review check
in A/B/C and a possible gate extension recorded as a review item.

**Slice B — composer controls, attachment row, welcome suggestions**
(dependency: #601 for any loading hook; can run in parallel with A after
contracts fixed? recommended A then B to avoid composer file conflicts with
A only if A touches `composer.tsx` — A does not; B may start after A's
selector table is frozen). Files: `composer.tsx`, `attachment-row.tsx`,
`messages.tsx` (`EmptyConversation` only), tests/evidence. Acceptance: sg
`ComposerFooter`/`Tag`/`Attachment` family/`Suggestion` mounted; queue/guide,
commands, completion, rich editor, attachments upload/permission/errors,
welcome prefill unchanged; selectors kept; TUI + web.

**Slice C — approval card, model picker, context/sources/gaps evaluation**
(no component replacement unless an upstream capability lands; mostly a
decision/evidence slice + spec delta + upstream issue texts). Deliverables:
written evaluation of `Confirmation`/`AskCard`/`Questionnaire*` vs Keel
protocol (table in design §3), `ModelSelector` vs picker, `ContextRing`/`Context`
when data exists; upstream issue drafts for scroller, approval card,
ModelSelector slots, AttachmentMedia children, Suggestion testID/size; record
exemptions in spec delta; keep approval/model/status pane unchanged unless
a safe sub-piece (e.g. option row layout) can adopt sg markup with full
protocol test pass. Evidence: state matrix for approval (all states),
model picker, context absence honest state (no fake ring).

**Slice D — evidence, gates, native, #38 closure** (after A–C). Evidence
matrix + A/B/C review + native run (if possible) + #38 disposition comment +
#604 final PR/close. `s3-evidence-template --check` on each slice's head.

## 5. Evidence payload (all slices)

- Matrix: viewports 1440×900, 1280×900, 1024×900, 768×900 (Slice B evidence
  follows Slice A's 768×900 precedent for the same desktop height), 390×844; themes
  light/dark; locales zh-CN/en (at least zh for every row, en for chrome
  states); surfaces: workspace conversation (fixture sessions: `发布审批`,
  `并行工具检查`, `发布准备周报`, `1000 条消息（压测）` scroll top/bottom,
  `空会话` welcome), embedded `conversation-welcome.harness`,
  `message-markdown.harness` scenarios, approval harness states,
  `composer-queue-preview`, attachment harness states (loading/ready/
  forbidden/error/terminal), model picker states.
- States: empty/welcome, running (thinking + streaming partial), settled
  (run summary + action line + timestamp), tool (group folded/open, family
  folded/open, tool running/done/failed (ChatView never emits `denied`), plugin renderer + MCP app
  child, waiting), approval (open, paused, typing-paused, sensitive masked/
  revealed, batch partially answered, skipped, timeout, cancelled, readonly,
  conflict, answered receipt), error (turn error banner + inline error,
  offline), readonly/frozen, queue/guide (queue card, guide waiting row,
  mode tabs), attachments.
- Assertions non-vacuous: text present per state; component markers
  (sg testIDs or call-site testIDs) present; presses change state
  (reasoning open/close, tool open/close, group/family open, suggestion
  prefills, attachment remove, approval answer disabled/enabled, queue mode
  switch); light vs dark differs; zh vs en chrome differs (no mixed
  language); 1000-message window count still bounded; no horizontal overflow
  at 390; header/viewport/dock geometry unchanged (conversation.web tests).
- Tooling: `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/<date>-<slice>/`
  (`capture.mjs`, `coverage.json`, `report.json`, `report.html`, `shots/`),
  binding `base`/`codeCommit`, dirty empty, UNCOVERED=0, template `--check`.
- Gates per slice: `nsh check` (`web`, `web/kit`, apple), `nsh test --target
  tui`, `nsh test --target web` (conversation.web + geometry suites),
  `nsh test` for web/kit, `solid-glass-imports`, `kit-disposition`,
  `sg-no-style-override`, `gen-registry --check`, `pages-coverage --check`,
  `preview-boundary`, `web-tests-shards --check`, `lint-solid-glass`,
  `git diff --check`, `check-citations` (1506), `openspec validate
  keel-ai-elements-adoption --strict` after spec delta.

## 6. Conflicts and merge order

- `web/src/screens/conversation.tsx`: #601 (timestamps/loading in
  `messages.tsx` and maybe `conversation.tsx`), #602 (only route root surface
  `conversation.tsx:558` if that file is touched by #602's surface audit),
  #604 Slice A/B (rows, list wrapper, welcome). #601 must land first; #602's
  surface change to `conversation.tsx:558` conflicts only if #604 has started
  — recommended #602 before #604.
- `web/src/screens/messages.tsx`: #601 and #604 Slice A/B both touch heavily
  → #601 first, then #604 rebased on it; #602 does not touch.
- `web/src/screens/composer.tsx`: #604 Slice B only (and possibly #601 if the
  loading indicator line is in composer area; check #601's map).
- `web/src/screens/attachment-row.tsx`: #604 Slice B only.
- `web/src/screens/model-picker.tsx`, `session-status-pane.tsx`: #602 (right
  pane policy in workspace, not status-pane component) and #604 Slice C
  evaluation only; no rewrite.
- `web/src/ui/solid-glass.ts`: #602 does not touch; #604 Slice A comment only
  (keep one-door).
- `web/kit/KitGallery.tsx`/`ComponentsPreview.tsx`: #602 only; #604 does not
  mount AI symbols in gallery (AI kit symbols are sg submodule, not the 47
  kit modules; `kit-disposition` unaffected).
- Recommended order: **#603 → #601 → #602 → #604**; fallback #601 → #602 →
  #603 → #604. #604 internal: A → B → C → D (B may overlap C; D last).

## 7. Open questions / residuals

1. Should Slice A drop `WorkActivityRail` (sg Reasoning has its own border,
   sg Tool/Trace are panes) or keep it as a layout-only wrapper? Decide by
   light/dark evidence against the "like a product" bar; no sg restyle.
2. `Tool` ordering (input/output/children) vs Keel's result-first reading:
   accept sg order or pass only `output` and render args in children (children
   render after output anyway) — evidence decides; do not fork `Tool`.
3. `Trace` testID on trigger vs testID on root: tests that press
   `id:reasoning-*`/`id:activity-group-*` must be updated to press by label or
   target the trigger; list every moved press in the PR.
4. Welcome rows touch height (56/44) vs sg `Suggestion` pills — wrapper vs
   upstream prop; Owner-visible change, record in evidence and PR.
5. Approval card adoption timeline depends on upstream accepting the protocol
   extensions; #604 Slice C must not claim sg `Confirmation`/`Questionnaire`
   covers Keel approval until a pinned tag ships it.
6. `list`/`Queue` removal: `QueuePanel` dead code — remove in Slice B if no
   caller/export test depends, else keep with a TODO.
7. Native evidence for chat components (macOS) may remain residual if no
   native target is available; TUI/web evidence is mandatory.
8. #38 closure: close at Slice D with the item disposition in §6 of the
   proposal, not earlier, so open items are traceable.
