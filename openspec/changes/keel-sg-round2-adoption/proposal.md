# Proposal: keel-sg-round2-adoption (#604 round 2)

> Baseline `origin/main` `f5c366731987ddf5c71611a0f7d9e5074ad7d32d` (includes
> #643 and #642); pinned sg `sg-v2.9.1`
> (`0f81a895f291e80035dde23b0dcf1e4405307335`), nsh 0.11.0. Tracks issue
> [#604](https://github.com/jixoai/keel/issues/604) round 2 (Refs #604).
>
> **Design-only. This change implements no product code, adds no schema or
> `internal/` change, changes no test and does not merge.** All implementation
> tasks in `tasks.md` are unchecked until a slice PR lands with its evidence.
> The contract is written as a delta spec under `specs/` (validated `--strict`);
> archive moves it into `openspec/specs` only after the slices are delivered.

## Why

The archived change `keel-ai-elements-adoption` (2026-12-25) closed Slice C with
a **keep-unchanged** verdict for the approval card, batch question row and
session model picker, and its `upstream-requests.md` drafted three asks (§1
virtualized `MessageScroller`, §2 decision-card protocol, §3 `ModelSelector`
slots). The `sg-v2.9.1` pin bump (#643, commits `sg-v2.4.3`–`sg-v2.9.1`) landed
upstream answers to all three plus two more surfaces:

- `sg-v2.9.0` — `DecisionCard`, a new 37th module
  (`third_party/nsh-solid-glass/src/sg/kit/decision.tsx:445`), exported from
  the barrel (`third_party/nsh-solid-glass/src/sg/index.ts:48`).
- `sg-v2.6.0` — `ModelSelector` gains controlled `open`/`onOpenChange`, `slots`
  (`header`/`empty`/`note`/`footer`) and `renderOption`
  (`third_party/nsh-solid-glass/src/sg/kit/ai.tsx:2708-2753`, body
  `:2780-3028`).
- `sg-v2.8.0` — `MessageScroller` gains a virtualized `nsh` `List` body when
  `items`/`renderItem` are supplied, plus `MessageScrollerScrollFacts`,
  `onAtEndChange`, `onScroll`, `onViewableItemsChange`, `onLoadMore*`
  (`third_party/nsh-solid-glass/src/sg/kit/ai.tsx:608-656`, List body
  `:783-806`).
- `sg-v2.7.0` — `AIChatCommandView` + `aiChatCommandSlice`
  (`third_party/nsh-solid-glass/src/sg/views/ai-chat/command-view.tsx:131`,
  `:107`; barrel `src/sg/views/ai-chat/index.ts:9`).
- `sg-v2.5.0` — `GlassShortcutInput` (`src/sg/controls.tsx:338`) and its
  `ShortcutInput` alias (`src/sg/kit/base.tsx:2099`).

The three AI surfaces are already reachable through Keel's one import door
(`web/src/ui/solid-glass.ts:27` `export *` from the sg barrel) and their
exports are smoke-pinned (`web/src/ui/solid-glass.smoke.test.tsx:250-254`), but
no Keel screen adopts them. Round 2 must decide, per surface and with honest
`file:line` evidence, whether the new sg capability now covers Keel's protocol
surface or whether real gaps remain.

## What Changes (per surface — decisions in `design.md`)

### A. `DecisionCard` vs `ApprovalCard` / `BatchQuestionRow`

**Verdict: adopt in slices with host-side wiring (S1–S3); keep the present
`ApprovalCard` as the behavioural contract until S1–S3 land.** `DecisionCard`
now covers most of the §2 protocol as props/behaviour: deadline clock with
pause/resume and expiry, typing-pause self-heal (`pauseOnTyping` +
`onAdjustDeadline`, module header `decision.tsx:24-42`), sensitive mask/reveal,
`allowFreeText`, 56 pt option rows with label/description/recommended/disabled,
batch `questions[]` + controlled `answers` with independent locks and
`remaining`, skip gating (`skipAllowed`/`canSkip`/`onSkip`), `readOnly` +
reason, `conflict`, `submitting`, `status` union
`open|answered|timeout|cancelled`, answered receipt fields, host keyboard
cursor hooks (`activeOptionId`, `onActiveOptionChange`), and a 23-key
`labels` map (`decision.tsx:185-232`). `readOnly` + `readOnlyReason` and
`conflict` ARE provided (`decision.tsx:292-299,1142-1156,1158-1183`) and
options/input stay visible but disabled under `readOnly` (`decision.tsx:292-294,772,950-952,1191-1206`),
which matches Keel's rule (test `approval-batch.tui.test.tsx:62-72`) — only
the ID/structure delta remains (see `design.md` §2.1). Real remaining gaps:
**one `testID` is both root and child prefix with no per-option/per-question
testID factory** (`decision.tsx:455,770-771`) — with child prefix `approval`,
only 8 of the 25 literal `id:approval-*` selectors match the derived IDs
(`approval-answer-q1`, `approval-conflict`, `approval-option-${optionId}` →
`approval-option-approve`, `approval-option-approve`, `approval-readonly`,
`approval-sensitive-toggle`, `approval-skip`, `approval-submitting`); the
other 17 (`approval-card` root vs child split, `approval-answered`,
`approval-answered-note`, `approval-answered-status`, `approval-batch`,
`approval-cancelled`, `approval-deadline-pause`, `approval-deadline-resume`,
`approval-option-${optionId}-row`, `approval-prompt-input`,
`approval-prompt-submit`, `approval-question-q1-option-prod`,
`approval-question-q1-skip`, `approval-question-q2-option-eu`,
`approval-question-q2-skip` [DecisionCard derives
`approval-option-<qid>-<oid>`, not `approval-question-<qid>-option-<oid>`],
`approval-sensitive-harness`, `approval-timed-out`) do not; **no keyboard cursor model in the card itself**
(it binds no arrow/Enter keys; `decision.tsx:16-22,439-443`, so Keel's terminal
keymap/cursor marker must be wired host-side — Keel's marker is the `›` glyph
at `approval-option-marker-<id>`, DecisionCard's is a chevron icon at
`<row>-cursor`); **no terminal body sentence slot** for
`approval-timed-out`/`approval-cancelled` ("已超时，选项不再可用。" /
"审批已取消。"); **answered receipt is a labelled block with `-receipt-*` ids,
not Keel's shrink-to-fit chip** (`approval-answered`/`-status`/`-note`, 390/1280
layout); **`onAdjustDeadline` returns `void` and unmount-resume ignores
`adjusting`** (`decision.tsx:336,706-712`), so Keel's refused-write retry and
unmount self-heal (`messages.tsx:1716-1785`, tests
`approval-prompt.tui.test.tsx:213-277`) cannot be confirmed by the card; plus
style/copy deltas (two pills vs one `已暂停 · 剩余 m:ss` badge; 13 pt prompt vs
20 pt; static sensitive hint; no `maxLength`). Adopting as-is now would break
the 6-file / 28 declaration / 95 `expect` / 82 selector approval suite unless
S1–S3 rewrite selectors or a thin adapter maps them.

### B. `SessionModelPicker` vs `ModelSelector` slots

**Verdict: keep the Dialog picker now; partially adopt in one slice (S4) only
for the list/scrollable body, or defer until one more upstream marker.** The
slots/`renderOption`/controlled-open gaps from §3 are closed, but ModelSelector
is a Popover (`ai.tsx:2874-2915`, 268 pt popup, 26 pt trigger
`:2882-2912`) while the session picker is a full `Dialog` with header facts,
footer reset, loading, registry note and surface-switch confirm card
(`model-picker.tsx:454-630`). The popup footprint cannot host the dialog's
provider-grouped list with per-model reasoning `RadioGroup` rows without
restructuring the picker's layout and 12-picker test selector assertions, so
S4 keeps `SessionModelPicker`/`SessionModelChip` unchanged and records the one
residual ask: a `Dialog`-based model-list composition (or `List` body + slots
in `Dialog`).

### C. Transcript `List` vs `MessageScroller` virtualized List body

**Verdict: keep the `List`-based transcript; the new List body is a real answer
for the pending §1 ask but not yet at parity for Keel's restore/veil/keyboard
requirements.** With `items`, MessageScroller renders an `nsh` recycling `List`
with `initialScrollAtEnd`, `alignment="bottom"`,
`maintainVisibleContentPosition`, `onScroll` facts (`MessageScrollerScrollFacts`
offsetY/viewportHeight/contentHeight), `onAtEndChange`, viewability tokens and
load-more hooks (`ai.tsx:643-655,783-806`). Not covered: the List `ref` is
internal to `MessageScrollerList` (`:803`) — no `ListRef` exposed to the host
(`scrollToOffset`/`scrollToEnd`/`focus` needed by
`conversation.tsx:454-471,679-686`); per-session restore (`store.scrollState`
/ pending-restore bounded re-apply, `conversation.tsx:476-538`), keyboard
Home/End/PageUp/PageDown (`conversation.tsx:76-95,696-703`), scrollbar/clip
styling and the top veil (`conversation.tsx:360-388`) remain host-owned. It is
**off by default** (only when `items` is passed) and has no per-row error
boundary once inside the recycled cell; dimension mismatch risk (gap 24 vs
Keel `paddingTop`/`paddingBottom`) is a host `contentStyle` prop. Slice S5 is a
probe PR that mounts `MessageScroller items=…` in a harness only and measures
the 1,000-message window and keyboard/restore gaps before deciding a real
switch.

### D. `AIChatCommandView` / `aiChatCommandSlice`

**Verdict: not adopted; no call site.** It is a second view over sg's own
`AIChatController` (`command-view.tsx:131-197`) showing the latest exchange
(≤4 messages, `:99,107-118`). Keel's command surfaces are the Mod+K palette
(`web/src/screens/command-palette.tsx:1-33`), the Composer `/` menu and
argument form (`web/src/screens/composer-commands.tsx:88,349`) and the command
ledger row (`web/src/screens/command-invocation.tsx:78`); none uses the sg
controller. Record as upstream-only.

### E. `GlassShortcutInput` / `ShortcutInput`

**Verdict: not adopted; no call site.** Keel's settings shortcut section is
read-only (`web/src/screens/settings.tsx:7131-7163`, "只读展示，不做改键" at
`:7143`). `GlassShortcutInput` is a recorder (`controls.tsx:328-382`); record
as unused until a keybinding editor is planned.

### F. Compatibility / risk

Theme, tokens, nsh pin and the sg gitlink are unchanged; every sg addition in
the pin is additive (no removed export). The work of adopting A/B/C is a new
slice change, not this one. At risk if adopted without adapters: the approval
protocol suite (6 files / 28 declarations / 95 `expect` / 82 selectors; 15 test
files / 170 tokens / 146 selector occurrences / 33 distinct selectors overall),
the picker tests (4 files, 12 `session-model-picker` selectors,
`approval-model-ai-elements.tui.test.tsx:129-184`,
`conversation.tui.test.tsx:317-346`), and the transcript suites
(`conversation.mounts.test.tsx:65-76`, `conversation.tui.test.tsx:348-475`,
`conversation.web.test.tsx:258-317,488-520`). New tests would be required per
slice (listed in `tasks.md`).

## Non-goals

- No product code, no test edit, no new locale keys, no `web/src` change.
- No change to `third_party/nsh-solid-glass` gitlink, theme or nsh pin.
- No archive and no merge; the change stays active until slice PRs land.
- No adoption of `AIChatCommandView`/`aiChatCommandSlice`, `GlassShortcutInput`,
  `ShortcutInput`, `Confirmation`, `AskCard`, `Questionnaire*`, `Chat` or any
  previously-unmounted AI-kit data component.
- No restyle of an sg component (as-is rule: `keel-sg-component-migration` spec
  §145-171; Owner #528).
- No change to the approval, model-picker or transcript acceptance contracts
  from the archived Slice C (`slice-c-evaluation.md` §1-§4).

## Acceptance summary

1. `openspec validate keel-sg-round2-adoption --strict` passes; `site`
   citations gate unchanged (the change's `file:line` anchors are verified
   against `f5c366731` but not scanned; `site/scripts/check-citations.mjs`
   reads `site/docs/**` only, `:55-60`).
2. Every per-surface verdict in `design.md` cites verified `file:line` on both
   the sg-v2.9.1 source and the Keel baseline.
3. Tasks are unchecked; slices S1-S7 carry explicit acceptance criteria and
   test requirements.
4. The change is committed on branch `design/sg-adoption-round2` with the
   project trailer and opened as a PR (`Refs #604`, no `Closes`).
