# Spec delta: solid-glass-round2-adoption (keel-sg-round2-adoption)

## Purpose

Define the adoption contract for the Solid Glass surfaces landed by #643
(pin `sg-v2.9.1`): which surface may replace a Keel-owned protocol surface, on
what evidence, with which host-side wiring and which gaps remain an upstream
ask. This is a design-only delta: it ADDs requirements; product slices S1-S5
land in later PRs and archive this capability only after they land.

## ADDED Requirements

### Requirement: DecisionCard adoption is gated on the protocol delta

Keel MUST adopt `DecisionCard` (`src/sg/kit/decision.tsx:445`) for
`ApprovalCard`/`BatchQuestionRow` only after slices S1-S3 deliver a no-paint
host adapter that keeps every existing approval selector, copy and geometry
contract or records an Owner residual. Until then `ApprovalCard` MUST stay the
behavioural contract.

#### Scenario: as-is swap is refused

- **WHEN** a PR replaces `ApprovalCard` with `DecisionCard` without the S1 adapter and delta table
- **THEN** the change's design contract is violated: the 6-file approval suite (28 declarations, 95 `expect(`, 82 `id:approval-*` selectors) would fail on the root/prefix testID split (`decision.tsx:455`), missing `-row`/`-marker`/`-deadline`/`-answered-*`/`-timed-out`/`-cancelled` ids and the terminal body copy

#### Scenario: host-owned state stays host-owned

- **GIVEN** the S1 adapter maps `DecisionView` (`packages/chat-surface/src/types.ts:146-189`)
- **WHEN** the host renders `DecisionCard`
- **THEN** status, deadline, paused/pausedAt, answers, submitting, conflict, readOnly and receipt come from the server projection; `onSelectOption`/`onSubmit`/`onSkip`/`onAdjustDeadline` report actions and never invent an answer, receipt field or transition

#### Scenario: typing-pause refusal and unmount gaps are recorded

- **GIVEN** `onAdjustDeadline` returns `void` (`decision.tsx:336`) and unmount resume ignores `adjusting` (`decision.tsx:706-712`)
- **WHEN** a pause write is refused by the server or a card unmounts mid-adjust
- **THEN** the slice either works around it without a false "paused" claim (server state stays authoritative) or records the residual upstream ask; the existing refusal-retry and unmount-self-heal tests stay green

#### Scenario: capability gates and locale stay host-owned

- **WHEN** skip, batch or deadline controls render
- **THEN** `can("decision.skip")`, `can("decision.batchClarify")` and the deadline capability gate them; every visible string comes from the `approval.*` locale keys via `labels`, with no sg English default in a zh/en surface

### Requirement: ModelSelector is kept until a dialog composition exists

The session model picker MUST keep `SessionModelPicker`/`SessionModelChip`
(`web/src/screens/model-picker.tsx:145,450`) as a `Dialog` while
`ModelSelector` (`src/sg/kit/ai.tsx:2780-3028`) remains a 268 pt popover with a
hardcoded trigger, flat model list and global effort row. No slice MAY swap the
picker for `ModelSelector` before upstream ships a dialog composition.

#### Scenario: slots do not make the popup a picker dialog

- **GIVEN** slots `{header,empty,note,footer}` and `renderOption` exist (`ai.tsx:2708-2750`)
- **WHEN** a slice considers mounting `ModelSelector` for the session picker
- **THEN** provider groups, per-model reasoning radio, the session-vs-tenant comparison, reset footer, registry note/empty and surface-switch confirm card inside a modal Dialog are still not expressible; the picker stays and the dialog-composition ask is recorded

### Requirement: MessageScroller List body is probed before product switch

The transcript MUST keep its `List` (`web/src/screens/conversation.tsx:659-695`)
until a probe measures the 1,000-message mounted-row window and the host seams
for restore, keyboard paging/focus and jump are available. Mounting
`MessageScroller` with `items`/`renderItem` (`ai.tsx:608-656,783-806`) is a
harness probe only.

#### Scenario: ListRef and initial offset remain host gaps

- **GIVEN** `MessageScrollerList` holds the `ListRef` internally (`ai.tsx:803`) and `initialScrollAtEnd` is unconditional (`ai.tsx:791`)
- **WHEN** the host needs per-session offset restore, embed `initialScroll`, Home/End/PageUp/PageDown or the dock jump
- **THEN** the probe records the gap; no product slice switches the transcript until a ref/initial-offset seam exists

#### Scenario: follow and facts remain covered

- **GIVEN** `items` are supplied
- **WHEN** the reader scrolls away, a row grows or the reader returns to the end
- **THEN** `onScroll(facts)` reports offsetY/viewportHeight/contentHeight, `onAtEndChange` reports follow state, and `MessageScrollerButton` jumps via `ListRef.scrollToEnd`; the probe maps those facts to Keel's `ScrollState` and veil/overflow signals

### Requirement: AIChatCommandView and GlassShortcutInput are not adopted

`AIChatCommandView`/`aiChatCommandSlice` and `GlassShortcutInput`/`ShortcutInput`
MUST stay unmounted until a real call site exists. Keel's command surfaces and
read-only shortcut section keep their current implementations.

#### Scenario: no call site means no adoption

- **WHEN** a slice proposes adopting `AIChatCommandView` or `GlassShortcutInput`
- **THEN** it first names a Keel surface that needs the sg controller or a shortcut recorder; the command palette, Composer `/` menu, command ledger row and read-only shortcut list (`settings.tsx:7133-7163`) remain unchanged

### Requirement: Round-2 design change is additive and does not archive

This change MUST only write under `openspec/changes/keel-sg-round2-adoption/`.
It MUST NOT change product code, tests, locale, theme, nsh pin or the sg
gitlink, and MUST NOT archive itself or merge.

#### Scenario: strict validation and unaffected gates

- **WHEN** the design change is validated
- **THEN** `openspec validate keel-sg-round2-adoption --strict` reports valid; `node site/scripts/check-citations.mjs` stays `CITATIONS OK (1508)` (site docs only, `site/scripts/check-citations.mjs:55-60`); `node scripts/web-tests-shards.mjs --check` is unaffected; `git diff --check` is clean

#### Scenario: evidence anchors are verified against the baseline

- **WHEN** a `file:line` anchor is cited in `design.md`
- **THEN** it points at the stated line at `f5c366731987ddf5c71611a0f7d9e5074ad7d32d` (Keel files) or `0f81a895f291e80035dde23b0dcf1e4405307335` (sg submodule)
