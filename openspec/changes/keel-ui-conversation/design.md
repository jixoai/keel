# Design

## Context

See [proposal.md](proposal.md) for motivation and [specs/client-shell/spec.md](specs/client-shell/spec.md) for the behavior contract. Phase 1 already provides the Quiet Workshop shell, shared NSH kit, conversation projection, model picker, status pane and embeddable `KeelHarnessChatView`. The conversation is an event-log projection: the server owns turns, tool results, approvals, run status and model facts; the UI owns only transient presentation choices. Web/native/TUI share TSX, and a downstream ChatView host relies on its current public props/events.

## Goals / Non-Goals

**Goals:**
- Make the reading path unmistakable: reader input → assistant answer, with reasoning/tool work visually subordinate but easy to inspect, and explicit decision cards at the point they occur.
- Make action and status surfaces feel like one product, not separate utility dialogs: model choice, approval, session facts, running/settled states and recovery have consistent hierarchy and language.
- Keep long histories navigable while a live tail changes, with one scroll owner and a clearly reachable latest position.
- Render every essential fact and action meaningfully in the TUI using the same projection and shared TSX.
- Use existing official kit components, semantic theme tokens and single-color Lucide icons; add no new UI dependency or backend state.

**Non-Goals:**
- Rebuild message data, infer agent behavior, change SSE sequencing/replay, alter queue/guide/stop/approval writes, or change session/model authority.
- Change tenant settings, database schema, server APIs, embedded ChatView public contract, plugin contribution contracts or other application slices.
- Introduce a second renderer, hand-drawn shadcn equivalents, OpenDesign artifacts, polling, manual refresh controls or a demo-only long-history solution.

## Decisions

### 1. Keep one projection and one transcript renderer

Continue to compose `Conversation` → `TurnRow` / `ApprovalCard` / `Composer`, including in the embedded ChatView. The ledger remains the source of visible order; all user-facing status text is a projection of current server facts. Local state is limited to folds, focus, pending submission and other short-lived presentation details. A component change must not duplicate a state machine or bypass the ChatView action callbacks.

**Alternative considered:** Build a separate “premium” workspace renderer and leave embed/TUI on the old path. Rejected because it would split bug fixes, violate the embedded contract and let states drift between hosts.

### 2. Establish an editorial hierarchy, not more chrome

Use the Quiet Workshop reading column and tokenized type/space scales already in the kit. Make user input and the latest assistant answer the primary narrative; group reasoning and tool calls into concise, stateful activity summaries; let a reader expand arguments/results and copy text without making raw payloads the default face. Keep approval cards at their ledger position, visibly distinct as a human decision and free of “still working” motion while waiting. Keep run summary compact and subordinate to the answer.

**Alternative considered:** Put every tool/result/usage field in equally weighted cards, or hide all work under a single global details pane. Rejected because dense metadata obscures the answer and a global pane divorces a decision from the event it gates.

### 3. Make the model choice and status pane tell one consistent story

The header chip identifies the effective model for the next input. The picker compares session choice and tenant default, groups only selectable models, and exposes model facts/reasoning choice without modifying tenant settings. Cross-surface changes remain a new-session confirmation. The status pane is a selective facts surface: one lifecycle state, connection truth, available usage/model/plugin/deliverable facts and honest loading/empty/error/permission recovery; absent data stays absent instead of becoming invented zeroes.

**Alternative considered:** Turn the pane into a live dashboard of guessed progress and zero-filled metrics. Rejected because the client cannot authoritatively calculate Agent lifecycle or missing usage, and contradictory status is worse than omission.

### 4. Preserve reader intent with the existing scroll owner

`Conversation`'s transcript list remains the only writer of transcript position. Keep scroll intent and saved position scoped by session, treat selection/manual navigation as detachment, and expose “回到底部” only as an intent routed to that owner. Keyboard navigation must use the transcript's focusable controls and host keymap rather than bind keys globally while a text editor owns input. Any history-navigation affordance must preserve a detached reader and must not steal focus when SSE content arrives.

**Alternative considered:** Add an independent scroll hook, second auto-scroll button writer or a fixed “new message” overlay with direct DOM scrolling. Rejected because competing writers can pull readers away or destroy the per-session restore invariant.

### 5. Keep platform differences in presentation, not behavior

The TUI uses the same ledger, decisions, tools and composer. Its labels make state and action explicit where hover, graphical icons, tooltips or color cannot carry meaning. It may use plain text/linear disclosure for rich visual content, but it does not change order, omit the final answer, or invent separate approval behavior. On touch layouts, interactive controls have at least 44px hit areas; the desktop reading column and phone's single column remain overflow-safe.

**Alternative considered:** Add a TUI-specific transcript tree or rely on icon glyphs and color alone. Rejected because it creates a second product and makes essential states inaccessible in terminal environments.

## Risks / Trade-offs

- [High-variance message heights can expose list/scroll defects] → Keep the current single owner and per-session intent, test a real 1,000-message fixture at web and TUI sizes, and add process-level scroll assertions for streaming and detached reading; do not accept empty-state screenshots as performance evidence.
- [The TUI host measures cells rather than browser pixels] → Assert structural hierarchy and key behavior in TUI, then separately verify responsive clipping, overflow and ≥44px hit targets in actual 1280×900 and 390×844 browser viewports.
- [Model/catalog or plugin reads may be unavailable] → Render the existing explicit loading/error/permission states and preserve retry only where the underlying read supports it; never substitute fixture facts for service truth.
- [The real preview SSH endpoint is not yet available] → Keep local fixture evidence clearly identified, list real-service/device/deployment gaps in root `NEEDS.md`, and do not claim production verification.

## Migration Plan

No API, database, state migration or deployment change is planned. Ship as a local-only Phase 2 branch; rollback is a source revert. Keep `keel-ui-conversation` open and unarchived, keep issue #228 open, and do not push, open a PR or deploy.

## Open Questions

None. The required owner/preview endpoint is an external evidence dependency only; its absence does not change the UI contract or the local implementation plan.
