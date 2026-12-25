# Slice C upstream request drafts (#604 C.2 / C.3)

Drafts only: the parent/owner opens any upstream issue in `jixoai/nsh-solid-glass`
(or the Keel data layer) and links these bodies. Nothing here was filed by the
Slice C lane. Baseline: pinned sg `sg-v2.4.2` (`8a4b6b5`), Keel `3716ee453`.

**Status of the five C.2 asks at the pin:**

- **Resolved in `sg-v2.4.2` — no upstream issue needed** (`43fae2a`
  "AI-elements consumer asks — Suggestion rows, image media children,
  header/footer testIDs", an ancestor of the pin):
  - `Suggestion` now has `layout: "pills" | "rows"`, `rowMinHeight` (default
    44) and per-option `testID` (`ai.tsx:2815-2935`); Slice B consumes them
    (`messages.tsx:2418-2426`).
  - `AttachmentMedia` now renders `children` when `variant="image"`
    (`ai.tsx:822-884`); Slice B still keeps the 280×158 thumbnail block outside
    the 40 pt square (`attachment-row.tsx:266-271`) — the square is too small for
    the preview; a non-square media variant remains optional.
  - `MessageHeader`/`MessageFooter` take `testID` (`ai.tsx:502-512, 546-575`).
- **Still open upstream** (below): virtualized `MessageScroller`/List adapter;
  decision-card protocol extensions or a new `DecisionCard`; `ModelSelector`
  slots for the session-vs-tenant picker; plus data-layer requests (context
  usage, sources/citations, transcript data fields).

---

## 1. Virtualized `MessageScroller` / List adapter (upstream: `jixoai/nsh-solid-glass`)

**Title:** `MessageScroller*` needs a virtualized body (accept a `List` or `renderItem`) — Keel cannot mount it for 1,000-message transcripts

**Body:**

> Consumer: Keel (`jixoai/keel`), issue #604 Slice A/C; pinned `sg-v2.4.2`
> (`8a4b6b5`).
>
> **Problem.** `MessageScrollerViewport` (`src/sg/kit/ai.tsx:638-690`) is a bare
> `Scroll` that mounts every child. `Chat` (`ai.tsx:3580-3594`) wraps it. Keel's
> transcript is `nsh`'s virtualized `List` (`web/src/screens/conversation.tsx:659-695`,
> `estimatedItemSize`, `maintainVisibleContentPosition`, per-session scroll
> restore, keyboard Home/End/PageUp/PageDown) and pins a bounded mounted window
> for a 1,000-message session: 30/30/27/24/21 mounted rows at
> 1440/1280/1024/768/390, `<= 64` (`conversation.mounts.test.tsx:69-77`;
> `openspec/specs/client-shell/spec.md` 长会话与性能). Mounting all 1,000 rows
> fails the count budget and the opening work budget
> (`conversation.mounts.test.tsx:45-64`).
>
> **API proposal (either form):**
>
> ```tsx
> // A. body adapter
> <MessageScroller testID="conversation-list" onAtEndChange={(atEnd) => ...}>
>   {({ atEnd }) => <List each={rows} ...>{renderRow}</List>}
>   <MessageScrollerButton label="回到底部" onPress={jumpToLatest} />
> </MessageScroller>
>
> // B. renderItem over the same hooks
> <MessageScroller items={rows} keyExtractor={...} estimatedItemSize={160}
>   renderItem={(row) => <MessageScrollerItem>{...}</MessageScrollerItem>} />
> ```
>
> **What Keel needs preserved:** follow-at-end while at bottom; paused follow
> when the reader scrolls up; a jump control that works over a virtualized
> offset; `onScroll`/`offset`/`contentSize` facts (for the top veil and
> per-session restore); `maintainVisibleContentPosition` semantics.
>
> **Why not adopt partially:** the scroller's value is its viewport/end
> tracking; mounting `MessageScroller` around a `List` is not possible because
> the context's `setViewport` expects a `ScrollRef` (`ai.tsx:603-626`) and
> `MessageScrollerViewport` mounts the children (`:673-690`).
>
> **Evidence.** `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/evidence/2026-12-24-c/`
> (10,000-message/stress state not captured in Slice C; Slice A README documents
> the window 30/30/27/24/21 at 5 viewports); `design.md` §3.1; `proposal.md` §3.

---

## 2. `Confirmation` / decision-card protocol extensions or a new `DecisionCard` (upstream: `jixoai/nsh-solid-glass`)

**Title:** Decision card protocol: deadline/pause/typing-pause/sensitive/batch/skip/readonly/conflict/answered-receipt props on `Confirmation` (or a new `DecisionCard`)

**Body:**

> Consumer: Keel (`jixoai/keel`), issue #604 Slice C; pinned `sg-v2.4.2`.
>
> **Problem.** Keel's approval card carries a server-owned protocol that
> `Confirmation` (`src/sg/kit/ai.tsx:2442-2505`), `AskCard`
> (`src/sg/kit/solid-ai.tsx:1016-1061`) and the `Questionnaire*` wizard
> (`solid-ai.tsx:1563-1813`) cannot express. Full file:line comparison is in
> `keel/slice-c-evaluation.md` §1; the missing props are:
>
> - **deadline/pause:** `deadline`, `remaining` (formatted by caller or
>   `deadlineLabel`), `paused`, `pausedAt`, `onAdjustDeadline(mode:
>   "pause"|"resume")`, `adjusting`, `canAdjust`; a pause/resume control slot
>   (`messages.tsx:1964-1987`, `1911-1934`).
> - **typing-pause self-heal:** card needs to pause on first input change, resume
>   on blur, on app background and on unmount, with a retry when an adjust write
>   is in flight (`messages.tsx:1633-1640, 1691-1715, 1728-1760, 1761-1768`).
>   This is lifecycle behaviour, not only props — propose the card accept
>   `onTypingPause`/`onLeaveResume` hooks or an internal `pauseOnTyping` flag
>   with caller-supplied `adjust(mode)`.
> - **free text + sensitive:** `allowFreeText`, `sensitive`, masked input with
>   reveal toggle (`approval-sensitive-toggle`, show/hide labels and hint copy),
>   draft cleared when settled (`messages.tsx:2048-2088, 1626-1632`).
> - **options:** `options[] {optionId, label, description?, recommended?,
>   disabled?}` as 56 pt action rows (one press sends; no persistent radio),
>   `testID` factory, recommended badge, cursor marker `›`
>   (`messages.tsx:2097-2189`).
> - **batch:** `questions[] {questionId, prompt, options, allowFreeText?,
>   skipAllowed?}`, `answers{questionId}`, per-question durable answer/skip
>   lock (locked row shows the answer; other questions stay answerable),
>   `remaining` count badge, per-question free text + skip + submit, per-question
>   testIDs (`messages.tsx:1407-1539, 1901-1909, 2033-2046`). The wizard
>   `Questionnaire*` Previous/Next model does not match independent locking.
> - **skip gating:** `skipAllowed`, `canSkip` (server capability
>   `decision.skip`, `decision.batchClarify`).
> - **states:** `readOnly` + reason copy (`approval-readonly`), `conflict`
>   inline refusal message, `submitting` busy face, `status` extended beyond
>   `pending|approved|denied` to `open|answered|timeout|cancelled`, and an
>   **answered receipt** block: answer summary text, `answeredBy`,
>   `answeredAt`, irreversible note (never invented locally;
>   `messages.tsx:2240-2281, 1821-1838`).
> - **a11y/localization:** every state's copy caller-supplied (sg defaults are
>   English); keyboard cursor arrow/enter with `onKey` semantics over the
>   options in the terminal host (`messages.tsx:1660-1683, 1810-1816`).
> - **testIDs:** per-option/per-question id factories; `Confirmation` only
>   derives `${testID}-approve|-deny|-status` (`ai.tsx:2492-2498`).
>
> **API proposal.** Either extend `Confirmation` with an optional
> `protocol`/slots API (e.g. `header`, `body`, `options`, `actions`, `receipt`,
> `footer` slots + controlled `status` and the state props above), or add a
> new `DecisionCard` component that owns this protocol and renders with the
> same quiet-surface/glass tokens and the existing kit `Button`/`Input`/`Badge`
> primitives. `AskCard` remains the lightweight record/one-shot ask.
>
> **Why Keel keeps its card until then.** Keel's 6 approval test files pin 28
> test declarations / 95 `expect(` calls / 82 `id:approval-*` selector refs
> (132 `approval-*` tokens across 12 test files, 25 distinct selectors);
> replacing the card today would drop the protocol states above and break
> those tests. Keel's card already composes sg-backed kit
> `Button`/`Input`/`Badge`/`Card`, so no `sg` paint override is involved.
>
> **Evidence.** `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/slice-c-evaluation.md`
> §§1.1–1.2; Slice C evidence bundle (`evidence/2026-12-24-c`) approval state
> matrix: open, paused, typing-paused, sensitive masked/revealed, batch
> partial, skipped, timeout, cancelled, readonly, conflict, submitting,
> answered receipt × light/dark × zh/en × 5 viewports.

---

## 3. `ModelSelector` slots for session-vs-tenant picker (upstream: `jixoai/nsh-solid-glass`)

**Title:** `ModelSelector`: header/footer/note slots, per-row renderer, controlled open, provider icon node

**Body:**

> Consumer: Keel (`jixoai/keel`), issue #604 Slice C; pinned `sg-v2.4.2`.
>
> **Problem.** Keel's session model picker (`web/src/screens/model-picker.tsx`)
> is a Dialog showing: session choice vs tenant default (read-only badge, wire
> id, tenant note) `:488-549`; reset-to-tenant action `:470-484`; provider
> logo + grouped provider headings `:215-219, 417-442`; per-model facts line
> and price/free badge `:238-260`; per-model reasoning level `RadioGroup`
> `:261-274`; current badge (`本会话使用中`/`租户默认`) `:230-236`;
> surface-switch confirmation card `:551-600`; registry note with detail `:325-384`;
> empty + settings action `:388-416`; loading row `:380-385`; controlled open
> `:59, 65-76, 454-469`.
>
> `ModelSelector` (`src/sg/kit/ai.tsx:2512-2764`) has `models: {id,title,detail?,
> icon?: IconName,disabled?}[]`, a single `value`/`onChange`, a global
> `efforts`/`effort` set, `compact`, `testID`; open state is internal
> (`open = signal(false)` `:2544`, Popover `onOpenChange` `:2615-2623`); it
> renders only a model section + one effort section (`:2663-2761`), a 26 pt
> trigger (`:2639-2658`), and applies+closes immediately on choose (`:2570-2575`).
>
> **API proposal.**
>
> ```tsx
> <ModelSelector
>   open={open()} onOpenChange={setOpen}        // controlled
>   models={[...]}                              // optional grouping
>   renderOption={(m, state) => JSX}            // custom row: logo, facts, price, badge, reasoning
>   slots={{ header, footer, note, empty }}     // session-vs-tenant block, reset, registry note, empty
>   triggerSlot={...}                           // header chip with its own Button + iconOnly form
>   onSelect={(id) => ...}                      // defer/confirm; do not auto-apply when caller handles it
> />
> ```
>
> `ModelOption.icon` could also accept a `JSX.Element` (provider logo) and
> `detail` could be a slot; and `onSelect` returning `false`/void should leave
> opening to the caller's controlled state.
>
> **Why Keel keeps the picker.** No slots today; adopting without them drops
> session/tenant comparison, reset, facts, provider logos, confirm, registry
> note and empty/error states, and breaks `conversation.tui.test.tsx` /
> `native-header.test.tsx` / `app-shell-s2a.tui.test.tsx` picker assertions.
> Revisit when slots/controlled open exist.
>
> **Evidence.** `slice-c-evaluation.md` §2; Slice C evidence matrix model
> picker states: default (tenant in force), session-selected, reset to
> tenant, empty, registry error, surface-switch confirm × light/dark × zh/en ×
> 5 viewports.

---

## 4. Data request (Keel projection — not upstream sg): context usage

**Title (Keel issue):** `ConversationView`: expose authoritative `contextUsage {used, window}` (or per-run `contextTokens`) for `Context`/`ContextRing`

**Body:**

> `contextWindow` exists on `ModelView.properties.contextWindow`
> (`web/src/data/contract.ts:491-498`, `web/src/data/wire.ts:403-411`);
> `RunSummary.tokensIn/tokensOut` (`packages/chat-surface/src/types.ts:89-99`)
> are per-run totals and `session-status-pane.tsx:120-135` only sums them. No
> authoritative "used context tokens / window" exists on `ConversationView`
> (`types.ts:271-283`). The server estimator `EstimateContextTokens`
> (`internal/compaction/tokens.go:254-313`) is used for compaction only.
>
> Ask: add `contextUsage: { used: number; window: number; breakdown?: { key,
> label, tokens }[] }` to `ConversationView` (or `contextTokens` to
> `RunSummary` plus the effective model's `contextWindow`), computed
> server-side from the same estimate as compaction, and refreshed on each
> `run.finished`/compaction. Then mount `Context` (`ai.tsx:2375-2436`) in the
> status pane and `ContextRing` (`solid-ai.tsx:1080-1184`) in the composer.
> Until then Keel mounts neither and shows only the summed per-run usage fact.

---

## 5. Data request (Keel projection): structured sources/citations

**Title (Keel issue):** assistant message `sources[]` / `citations[]` for sg `Sources`/`InlineCitation`

**Body:**

> The conversation projection has no structured sources/citations
> (`packages/chat-surface/src/types.ts` `TurnView`/`WorkSegment`/`ToolCallView`
> only; `assistantOutput` is Markdown). Ask: per assistant message,
> `sources[] {id, title, url?, snippet?, icon?}` and `citations[] {sourceId,
> start, end}` (or block/span offsets) from the server/tool metadata, so Keel
> can mount `Sources` (`ai.tsx:2222-2288`) and `InlineCitation`
> (`ai.tsx:2290-2360`) with real data. Not mounted now.

---

## 6. Data request (Keel projection): data-driven components + `ToolCallView.patch`

**Title (Keel issue):** transcript projection fields for plan/task/checkpoint/stack/test/file/terminal/subagent/notices/diff

**Body:**

> No transcript projection field exists for `Plan`/`Task`/`Checkpoint`/
> `StackTrace`/`TestResults`/`FileTree`/`Terminal`/`Subagent`/`TaskNotice`/
> `DiffStats`/`DiffView` (sg lines: `ai.tsx:2002-3230`,
> `solid-ai.tsx:1087-1300`). `TurnView.postTurnEvents` is `{kind, seq, note?}`
> only (`types.ts:101-116`). `ToolCallView` (`types.ts:70-78`) has no `patch`;
> `tool.result` payload (`wire.ts:38-46`) carries `content`/`details`/`isError`
> only. Ask: structured fields per surface as features land. `StepRow`
> (`solid-ai.tsx:886-935`) already renders `DiffView`/`DiffStats` when
> `Step.patch` is set (`solid-ai.tsx:827-839, 1394-1452`), so the first
> candidate is a `patch` on `ToolCallView` (or a tool-result `details.patch`
> contract) → the patch tool call maps to `StepRow`, keeping `Tool` for
> input/output.

---

## 7. Optional follow-up ask: `AttachmentMedia` non-square media variant

`AttachmentMedia` (`ai.tsx:822-884`) is a square (`aspectRatio: 1`, 40 pt
default) and now accepts `children` for `variant="image"`, but Keel's
attachment preview block is 280×158 (`attachment-row.tsx:266-271`). Ask:
an aspect/size variant for a preview block (or leave it — Keel keeps its Keel
`Image`/`Skeleton` block outside `AttachmentMedia`).
