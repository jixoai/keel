# Proposal: keel-ai-elements-adoption

> Owner request 2026-12-23, issue [#604](https://github.com/jixoai/keel/issues/604):
> 「ChatView 有正确对接 NSH-Solid-Glass 的 AI-Elements 吗？我怎么感觉体验很一般？」
> — migrate ChatView onto the pinned sg AI Elements (`src/sg/kit/ai.tsx`,
> `src/sg/kit/solid-ai.tsx`) with no Keel style overrides. Baseline
> `origin/main` `4b2d5efc`; pinned sg `sg-v2.2.0`
> (`731782b05e6abdec38ca6fd8d95dec727470655e`).
>
> **Design-only. This change implements no product code and changes no sg pin or
> theme.** The contract is written as ADDED requirements in
> `specs/client-shell/spec.md` (validated `--strict`); slices implement them and
> archive moves them into `openspec/specs` only after delivery. Related OPEN
> issue [#38](https://github.com/jixoai/keel/issues/38) is superseded by this
> change and is closed with a disposition comment at the final slice (see §6),
> not implemented twice.

## Why

Keel's chat surface is a self-drawn implementation despite the vendored layer
already shipping an AI kit. `web/src/ui/solid-glass.ts:20-24` states it plainly:
the barrel reaches `src/sg/kit/ai.tsx` and `src/sg/kit/solid-ai.tsx`, but
"the AI/effects symbols are not mounted". Every chat component is Keel's own:

- `web/src/screens/conversation.tsx` (839 lines): `LlmConversation` (:387),
  `ConversationColumn` (:586), `conversation-viewport` (:608), a virtualized
  `List` (`:651-707`, `estimatedItemSize={160}`, `alignment="bottom"`,
  `maintainVisibleContentPosition`, per-session scroll intent, keyboard
  Home/End/PageUp/PageDown), `ComposerDock` (:709-755), `EmptyConversation`
  (:646), `GuideWaitingRow`, `CommandInvocationRow`, surface dispatch (:770).
- `web/src/screens/messages.tsx` (2540 lines): `UserInputRow` (:150),
  `ReasoningBlock` (:260), `AssistantText` (:325), `ToolRow` (:386),
  `ToolFamilyGroup` (:482), `ToolGroup` (:520), `WorkActivityRail` (:570),
  `RunSummaryRow` (:592), `RetryPress` (:646), `InlineError` (:666),
  `TurnErrorBanner` (:698), `OfflineBanner` (:788), `CompactionRow` (:834),
  `AssistantHeader` (:857), `CopyPress` (:931), `ActionLine` (:971),
  `ExternalEventRow` (:1010), `ExternalRunRow` (:1055), `TurnRow` (:1085),
  `BatchQuestionRow` (:1409), `ApprovalCard` (:1543), `GuideWaitingRow`
  (:2293), `QueuePanel` (:2336), `EmptyConversation` (:2389).
- `web/src/screens/message-markdown.tsx` (117 lines): `MessageResponse` (:65)
  wraps `nsh/base` `TextView` (:76) with `chatMarkdown` normalization, copy
  action, streaming caret and external-link handling.
- `web/src/screens/composer.tsx` (1151 lines): `Composer` (:258) over kit
  `ComposerSurface` (:881), web `RichEditor` / other-host `Input` (:889, :921),
  attachment chips, queue card (`QueueCard` :171), queue/guide `Tabs`
  (`composer-mode` :1047), attach/stop/send controls (:1025, :1083, :1105-1134),
  command form/menu and `$` completion menu.
- `web/src/screens/attachment-row.tsx` (454 lines): `AttachmentRow` (:88) with
  thumbnail lifecycle, file-access permission face, plugin preview, delivery
  fact, download action and per-state testIDs.
- The AI kit itself exports 150+ symbols from `ai.tsx` and `solid-ai.tsx`
  (`INTEGRATION.md:614-635`): `MessageScroller*`, `Message*`, `Bubble*`,
  `Attachment*`, `CodeBlock*`, `Trace*`, `Marker*`, `Reasoning`, `Tool`,
  `ChainOfThought`, `Plan`, `Task`, `Queue`, `Sources`, `InlineCitation`,
  `Context`, `Confirmation`, `ModelSelector`, `Checkpoint`, `Suggestion`,
  `StackTrace`, `Subagent`, `Terminal`, `TestResults`, `FileTree`,
  `PromptInput`, `Chat`, plus `Composer`, `ComposerFooter`,
  `ComposerFooterEnd`, `ComposerPick`, `StatusGlyph`, `RollingNumber`,
  `TurnStatus`, `StepGroup`, `StepList`, `StepRow`, `OutputBlock`, `AskCard`,
  `ContextRing`, `TaskNotice`, `DotLoader`, `Tag`, `DiffStats`, `DiffView`,
  `AgentPanel`, `PanelRow`, `Questionnaire*` (`ai.tsx` :215-3388,
  `solid-ai.tsx` :115-1692). All copy is prop-driven for localization
  (`INTEGRATION.md:634`).

Issue #38 ("对话面板 AI Elements 后续组件") is still OPEN and lists Tool
cards, Sources, Actions, auto-scroll and markdown P2s. #26 closed with only
markdown replication; #528's S3 batches migrated only base/generic components.

This proposal maps every chat surface to the sg AI kit and classifies each as
**adapt** (migrate now, as-is), **gap** (sg lacks a Keel capability → upstream
request or explicit exemption), or **keep** (business/plugin/contract surface
that sg does not replace). It splits the work into four behaviour slices with
evidence, and records the dependency on #601 and merge order against #602/#603.

## What Changes

### 1. Slice A — transcript rows, reasoning, tool work, dividers

- **Message rows (adapt):** `UserInputRow` and the assistant row/header use sg
  `Message` / `MessageGroup` / `MessageContent` / `MessageHeader` /
  `MessageFooter` / `MessageAvatar`, with the user bubble as sg
  `BubbleGroup` / `Bubble` / `BubbleContent` (`ai.tsx:215,315,351,387-583`).
  `AssistantHeader` (`messages.tsx:857`) → `MessageHeader` + `MessageAvatar`
  (`icon="sparkles"`, since sg maps `spark`→`sparkles`,
  `third_party/nsh-solid-glass/src/sg/lucide.ts:12`). Copy/time action line
  (`CopyPress`/`ActionLine`) → `MessageFooter` with existing kit Button and
  the #601 timestamp. No Keel paint on sg components (layout-only wrappers).
- **Reasoning (adapt):** `ReasoningBlock` (`messages.tsx:260`) → sg
  `Reasoning` (`ai.tsx:1841`, props `:1795-1840`): `title` carries the
  localized streaming/settled label, `streaming` + `streamingDescription`
  map the live line, `durationLabel`/`duration` map the settled duration,
  `open`/`onOpenChange` keep Keel's per-segment fold map, `accessibilityLabel`
  keeps `conversation.thinking.a11y`, `testID` keeps
  `reasoning-${turnId}-${segmentId}`; the body stays `MessageResponse
  compact`. No `duration` seconds double-format when `durationLabel` is given.
- **Tool work (adapt):** `ToolRow` → sg `Tool` (`ai.tsx:1929`, props
  `:1908-1926`): `title`, `status` (`running`/`done`/`error` from `toolTone`;
  ChatView has no `denied` tool state), `description` (`formatArgs` +
  duration), `input`/`output` (`argumentBody` / `resultText`),
  `inputLabel`/`outputLabel` from `conversation.tool.args`/`.result`,
  `statusLabels` for running/done/failed requires **new** zh-CN/en locale keys
  (existing `conversation.tool.*` has no status words and no `denied`), and
  `PluginToolRendererSlot` + `McpAppSlot` + waiting text in `children`
  (`Tool` renders input, output, then children; the result-first/args-second
  order becomes input/output — recorded as an accepted visual delta).
  `ToolGroup`/`ToolFamilyGroup` → sg `Trace` (`ai.tsx:1645`) for the
  collapsible group/family lines (`title` = `summarizeCalls(calls)` /
  `familyLabel`, `description` = `familyDetail`/count, `icon` =
  `FAMILY_ICON`, `status` from failed/running) with sg `Tool` rows or
  `StepGroup`/`StepList`/`StepRow` (`solid-ai.tsx:861,826,775`) for the call
  rows. `tool-families.ts` stays the one grouping table; `Tool` children keep
  plugin/MCP/OAR surfaces. Plugin tool renderers that open by default
  (`hasPluginToolRenderer`) keep that fallback via `defaultOpen`/`open`.
- **Dividers (adapt):** `CompactionRow` and the guide divider use sg `Marker`
  (legacy divider/pill form, `ai.tsx:1710`) with the existing localized labels.
- **Keep (exemptions):** `MessageResponse` stays `nsh/base` `TextView`: sg
  `TextView` (`editors.tsx:433,527`) is an editor-family glass panel surface,
  while `openspec/specs/chat-markdown/spec.md` pins parsing/code-byte
  semantics to `nsh/base` `TextView`; a panel surface would also nest a card
  in the answer column. Transcript scroll container stays Keel's virtualized
  `List` (see §3); `TurnErrorBanner`/`OfflineBanner`/`InlineError` stay kit
  sg-backed Alert/Badge/Button compositions; `RunSummaryRow` stays the
  ledger summary row; `ExternalRunRow`/`PluginMessagePartSlot`/
  `PluginToolRendererSlot`/`McpAppSlot` stay plugin/MCP business slots;
  `CommandInvocationRow` stays the command row.
- **Running indicator (adapt after #601):** the bottom working/loading line
  and spinner owned by #601 are rendered with sg `StatusGlyph` / `DotLoader` /
  `TurnStatus` / `RollingNumber` (`solid-ai.tsx:516,1123,655,560`) without
  changing #601's timestamp/visibility logic: Keel passes a localized
  `label` and omits `since` so sg's English `formatDuration(seconds)`
  (`solid-ai.tsx:593`) does not mix languages (`conversation-i18n.tui.test.tsx`
  pins zh/en chrome).

### 2. Slice B — composer controls, attachments, welcome suggestions

- **Composer (partial adapt):** composer chrome stays Keel's `ComposerSurface`
  because web MUST use `RichEditor` (`openspec/specs/client-shell/spec.md:183-200`)
  and sg `Composer`/`PromptInput` (`solid-ai.tsx:115`, `ai.tsx:3288`) are
  plain `nsh/base` text inputs with no RichEditor, queue/guide, command,
  completion, paste or draft-restore slots. Adopt sg `ComposerFooter` /
  `ComposerFooterEnd` (`solid-ai.tsx:213,236`) for the composer toolbar row
  layout (the buttons inside remain kit/sg), and sg `Tag`
  (`solid-ai.tsx:1182`) for pending attachment chips (icon, `onRemove`,
  localized `removeLabel`; `progress`/`error` available for upload states).
  `composer-input`/`composer-send`/`composer-stop`/`composer-mode`/
  `composer-attach`/`composer-surface` testIDs stay on the existing controls.
- **Welcome suggestions (adapt):** `EmptyConversation`'s three suggestion
  rows (`messages.tsx:2389`, `conversation-welcome-suggestion-N`) → sg
  `Suggestion` (`ai.tsx:2708`) with `onSelect` prefilling the composer. Gap:
  sg renders pills (~26-28 pt) in a wrap row; Keel's welcome rows are 56 pt
  touch rows (`conversation-welcome.layout.test.tsx:37-43`) and the
  44 pt mobile touch floor applies. Resolve by a layout-only wrapper at the
  request site (no sg style override) or an upstream `Suggestion` touch/size
  request; tests and evidence record which.
- **Keep (exemptions):** `QueueCard` (`composer.tsx:171`) and
  `GuideWaitingRow` (`messages.tsx:2293`) stay Keel queue/guide composites:
  sg `Queue` (`ai.tsx:2150`) requires a per-item `status` the projection does
  not provide and has no immediate/frozen/editing/attachment slots or
  per-item actions; `QueuePanel` (`messages.tsx:2336`) has no product caller
  and is either removed or recorded as dead code in this slice.
- **Attachments (adapt):** `AttachmentRow` (`attachment-row.tsx:88`) →
  sg `Attachment` / `AttachmentContent` / `AttachmentTitle` /
  `AttachmentDescription` / `AttachmentActions` / `AttachmentAction` /
  `AttachmentTrigger` / `AttachmentGroup` (`ai.tsx:780-1005`): keep the
  projection lifecycle and testIDs (`attachment-<id>`, `attachment-state-*`,
  `attachment-thumb-pending/failed`, `attachment-delivery`,
  `attachment-terminal-face`), map project states to sg states
  (`loading`→`uploading`/`processing`, forbidden/error→`error`, ready→`done`),
  keep `PluginAttachmentPreview` and download action as children/actions.
  Gap: sg `AttachmentMedia` documents "lets an `Image` child fill the square"
  but renders no `children` (`ai.tsx:815-870`), so the image thumbnail stays a
  Keel `Image`/`Skeleton` block beside `AttachmentContent` (upstream request).

### 3. Gaps and explicit exemptions (no invented capability)

| Keel surface | sg candidate | Disposition and reason |
| --- | --- | --- |
| `conversation.tsx` virtualized `List`, scroll intent/restore, `maintainVisibleContentPosition`, keyboard Home/End/PageUp/PageDown, top collar | `MessageScroller*`, `Chat` | **Gap / exemption.** `MessageScrollerViewport` (`ai.tsx:631`) is a plain `Scroll` mounting every child — no virtualization/recycling, no `List`, no `maintainVisibleContentPosition`, no per-session restore; 1000-message sessions are pinned by `conversation.mounts.test.tsx:19-72` and `conversation.tui.test.tsx:64-101` (mounted window ≤64 rows, count budget) and `client-shell` spec "长会话与性能". Upstream request: List-backed/hooks scroller. Keel keeps `List`. |
| `ApprovalCard` (`messages.tsx:1543`), `BatchQuestionRow` (:1409) | `Confirmation` (`ai.tsx:2433`), `AskCard` (`solid-ai.tsx:911`), `Questionnaire*` (`solid-ai.tsx:1447-1692`) | **Gap / exemption + upstream request.** Keel needs server-deadline countdown, pause/resume + typing pause self-heal, sensitive mask/reveal, multi-question independent locking with remaining count, skip/recommended/descriptions/readonly/conflict/timeout/cancelled/answered receipt and per-option testIDs; sg has title/status/approve-deny or question/string-options only. Slice C documents the exact upstream ask; the card stays Keel-owned and keeps using sg-backed kit Button/Badge/Input/Alert. `Questionnaire*` (wizard model) is evaluated for batch rows and recorded as not matching independent locking unless upstream adds it. |
| `SessionModelChip` / `SessionModelPicker` (`model-picker.tsx:145,450`) | `ModelSelector` (`ai.tsx:2508`) | **Gap / exemption.** Picker dialog shows session vs tenant default (read-only), reset, provider logos/facts, surface-switch confirm, registry note/empty/error states; `ModelSelector` is a model+effort popup with no slots for those. Upstream request; keep picker (it already uses kit/sg popover/button). |
| Context window usage | `Context` (`ai.tsx:2358`), `ContextRing` (`solid-ai.tsx:978`) | **Gap.** `contextWindow` exists on `ModelView.properties` (`web/src/data/wire.ts:411`, `contract.ts:492`) but `ConversationView` has no authoritative "used context tokens"; `runSummary.tokensIn/out` are per-run and session-status-pane only sums them. Do not invent `used`; record a backend/projection request (`contextUsage: {used, window}`) and mount `ContextRing`/`Context` in a follow-up when the fact exists. |
| Sources / citations | `Sources` (`ai.tsx:2218`), `InlineCitation` (`ai.tsx:2275`) | **Gap.** Projection has no structured sources/citations (only Markdown links in assistant text); record upstream/data request; not mounted. |
| Plan / Task / Checkpoint / StackTrace / TestResults / FileTree / Terminal / Subagent / TaskNotice / DiffStats / DiffView | `ai.tsx:2002-3230`, `solid-ai.tsx:1087-1300` | **Gap / exemption (no data in ChatView).** `TurnView`/`WorkSegment`/`ToolCallView` carry text/args/result/error/timings; no plan/task item list, checkpoint entries, stack frames, test-result rows, changed-file tree, terminal block, subagent steps, background notice events, or structured patch. Domain UIs (plugin tool renderers, runtime/run page, collaboration rail) own those views; `SubagentView` is in the run/collab rail not the transcript. Revisit when projection fields exist. |
| Message reactions | `BubbleReactions` (`ai.tsx:244`) | **Gap.** No reaction data; not mounted. |
| Agent side panels | `AgentPanel`, `PanelRow` (`solid-ai.tsx:1367,1417`) | **Exempt.** Session status is `SessionStatusPane`, not a chat panel; no chat-side agent panel data. |
| `PromptInput` / `Chat` / `Composer` rich path | `ai.tsx:3288,3388`, `solid-ai.tsx:115` | **Rejected/exempt.** Plain-textarea composer lacks RichEditor (web contract), queue/guide, commands, `$` completion, attachments picker/upload, draft restore; `Chat` bundles the non-virtualized scroller. |
| `MessageResponse` markdown | sg `TextView` (`editors.tsx:433`), `CodeBlock` | **Exempt for body; adopt `CodeBlock` through `Tool`.** `chat-markdown` spec pins `nsh/base TextView` parsing; sg `TextView` adds a glass panel surface and is editor-family. Tool input/output adopt sg `Tool`'s built-in `CodeBlock` (`ai.tsx:1283-1510`). |
| OAR external run card, plugin tool renderer/message part, MCP app slot | none | **Keep (business/plugin slots).** Rendered inside sg `Tool`/row children; `ExternalRunRow` keeps its plugin contribution and text fallback. |
| Command invocation rows, command form/menu, completion menu, freeze banner/queue/dialog | none | **Keep (business composites or kit/sg-backed).** |

### 4. Dependencies and ordering

- **#601 (timestamp/loading) is not duplicated.** #601 owns payload timestamps,
  `startedAt/endedAt` sanity in `packages/chat-surface`, the bottom working
  spinner, and `formatElapsed`. #604 Slice A only replaces the presentation
  pieces #601 leaves (glyph/loader/status components) and must not edit #601's
  logic or tests' timestamp expectations.
- **#602 (floatingCanvas) owns the shell/card.** #604 runs after #602 so chat
  screenshots, width geometry and tests are evidence on the final card width;
  #602 owns the route-root surface change in `conversation.tsx:558`
  (overlap recorded) and the card inset assertions.
- **#603 (header buttons) is independent** and precedes #602's native
  acceptance; #604 does not touch shell chrome.
- **Recommended order: #603 → #601 → #602 → #604.** The alternative
  #601 → #602 → #603 → #604 is acceptable if #603 has no cross-cutting edits;
  #604 MUST NOT land before #601 and #602 unless the affected tests/evidence
  are rebased and re-shot.

### 5. Evidence, locale and gates

Every slice ships script-generated before/after evidence bound to its real
diff (`s3-evidence-template --check`, `UNCOVERED=0`,
`sourceDirtyAtCapture=[]`), matrix light/dark × locale zh/en × viewports
1440/1280/1024/768/390 across states: empty/welcome, running/streaming,
thinking, tool (group folded/open, family, running/done/failed; ChatView has no `denied`, plugin/MCP child),
approval (open/paused/sensitive/batch/answered/timeout/readonly),
settled/run summary, error/offline, attachments. TUI + web tests
(`nsh test --target tui`, `nsh test --target web`, `nsh check`), kit gates
(`solid-glass-imports`, `kit-disposition` unchanged, `sg-no-style-override`,
`gen-registry --check`, `pages-coverage --check`, `preview-boundary`,
`web-tests-shards --check`, `lint-solid-glass`), `check-citations` (1506),
`git diff --check`; independent A/B/C review; P0/P1 zero; Owner as-is rule
cited. `kit-disposition` is unaffected: AI kit symbols come from the pinned sg
submodule through `web/src/ui/solid-glass.ts`, not from the 47 modules in
`web/src/ui/kit/components`, so no kit manifest/disposition row changes.

### 6. Issue #38 disposition (avoid duplication)

Issue #38 lists: Tool cards (running/done/failed), Sources/citations, Message
Actions (copy/retry/time/state), conversation auto-scroll/up-scroll pause,
markdown P2s (`<pre>` hard breaks, CRLF, nested fences), macOS native
evidence. Disposition at this change's final slice:

- Tool cards → closed by Slice A (sg `Tool` + `Trace`/`StepGroup`).
- Message actions → closed by Slice A (#601 time/state + `MessageFooter`).
- auto-scroll/up-scroll pause → already delivered in main's `List` scroll
  intent (`conversation.tsx:651-707`); `MessageScroller` adoption stays a gap
  (see §3); close #38's item by pointing to the existing implementation and
  the upstream request.
- markdown P2s → already delivered by `keel-chat-markdown-streaming`
  (`openspec/specs/chat-markdown/spec.md`); verify and link.
- Sources → remains a data gap (§3); record in #38 comment as moved to the
  data/upstream request, not duplicated here.
- macOS native evidence → Slice D native run or documented residual.

Close #38 when Slice A/D land with a comment linking #604 and this disposition;
#38 MUST NOT be implemented in parallel.

## Impact

- Product code (design only; slices): `web/src/screens/conversation.tsx`,
  `messages.tsx`, `message-markdown.tsx` (only if markdown wrapper docs/tests
  change; renderer stays `nsh/base TextView`), `composer.tsx`,
  `attachment-row.tsx` (Slice B), `web/src/ui/solid-glass.ts` (comment:
  AI symbols now mounted; no export change), affected tests/harnesses and
  evidence scripts. Possibly `session-freeze.tsx`/`command-invocation.tsx`
  only if their rows compose sg AI components.
- No change to `packages/chat-surface` protocol, store, SSE, approvals, queue
  semantics, session freeze, plugin slots/MCP app, `web/nsh.json`,
  `web/theme.solid-glass.json`, `third_party/nsh-solid-glass` pin,
  `openspec/specs` (delta lands with Slice A).
- Test selector migration is expected where sg changes structures (e.g.
  `Collapsible` testID semantics, `Suggestion` per-item testIDs,
  `composer-queue*`). Every moved selector is listed in the slice PR with
  before/after tests; no test is silently deleted.

## Non-goals

- No backend/projection fields, no new API, no store/state-ownership change.
- No virtualization re-implementation; no fork of sg AI components; no Keel
  style overrides on sg AI components (`style`/`class` paint) — layout-only
  wrappers at call sites only.
- No rewrite of the Markdown renderer, RichEditor composer, approval protocol,
  queue/guide delivery, MCP app/plugin renderer/OAR slots, freeze flow.
- No #601 timestamp/loading fix duplication; no #602 shell work here; no #603
  header fix.
- No model-picker redesign, no context-usage metric invention, no
  sources/citations feature, no session panel.
