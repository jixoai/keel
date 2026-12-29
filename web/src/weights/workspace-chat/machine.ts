// Workspace-chat Weight state machines (issue #717, change keel-ui-composition).
//
// Every Keel-Weight in the workspace-chat domain owns its UI state machine in
// this one pure module: states, events, transition tables, derived state
// functions, effects and the ports that execute effects. The components under
// `web/src/weights/workspace-chat/*.tsx` consume a machine's state id and
// dispatch its events; they keep no parallel flags for the transitions
// declared here. Threading/queue/decision facts remain owned by the store and
// the chat-surface projection — the machines derive only the UI states from
// them (never write the projection).
import type { DecisionView, Delivery, QueueItemView, ScrollState, TurnStatus, TurnView } from "../../data/contract";

/** One declarative effect produced by a transition. The executing side is an
 * injected port (the component/store seam), so the transition stays pure. */
export type Effect = { type: string; [key: string]: unknown };

export type Transition<S extends string, X extends Effect = Effect> = {
  state: S;
  effects: X[];
};

/** The common shape of a Weight state machine. */
export interface WeightMachine<S extends string, E extends { type: string }, X extends Effect = Effect> {
  readonly id: string;
  readonly initial: S;
  readonly states: readonly S[];
  readonly events: readonly E["type"][];
  transition(state: S, event: E): Transition<S, X>;
}

/** The injected side of a machine: effects are commands, not hidden IO. */
export interface MachinePort<X extends Effect> {
  run(effect: X): void;
}

/** Run a transition's effects against an injected port. */
export function runEffects<X extends Effect>(effects: readonly X[], port: MachinePort<X>): void {
  for (const effect of effects) port.run(effect);
}

// ---------------------------------------------------------------------------
// Transcript paging (jixoai/keel#681, #687 P3) — moved here as a pure rule.
// ---------------------------------------------------------------------------

/** Pure sentinel decision (jixoai/keel#681, #687 P3), exported for tests:
 * given the current visibility of the head/tail sentinels and whether more
 * pages exist in each direction, which direction should load now and what the
 * new visibility latch is. The latch is a pure function of visibility and
 * existence (no previous state): a sentinel that stays visible across loads
 * returns the same direction (so loading continues until it leaves the
 * viewport); leaving clears the latch, and re-entering returns the direction
 * again. The caller's in-flight guard prevents overlapping requests. */
export function sentinelLoadDecision(
  visible: { head: boolean; tail: boolean },
  window: { hasOlder: boolean; hasNewer: boolean },
): { direction: "head" | "tail" | null; latch: { head: boolean; tail: boolean } } {
  // A sentinel is latched only while its direction still has pages; a
  // direction whose pages ran out drops its latch so the sentinel row
  // disappearing does not keep a phantom visible state.
  const latch = {
    head: visible.head && window.hasOlder,
    tail: visible.tail && window.hasNewer,
  };
  return {
    // Head wins when both are visible (older pages load before newer ones).
    direction: latch.head ? "head" : latch.tail ? "tail" : null,
    latch,
  };
}

/** Applies one sentinel visibility report: computes the latch and invokes the
 * loader for the decided direction (none when no page exists that way). The
 * conversation component uses this exact function, so the pure decision is not
 * dead code and its visibility/existence rules are the live behavior
 * (jixoai/keel#687 P2-9). */
export function applySentinelDecision(
  visible: { head: boolean; tail: boolean },
  window: { hasOlder: boolean; hasNewer: boolean },
  load: (direction: "head" | "tail") => void,
): { head: boolean; tail: boolean } {
  const decision = sentinelLoadDecision(visible, window);
  if (decision.direction !== null) load(decision.direction);
  return decision.latch;
}

// ---------------------------------------------------------------------------
// Conversation — the page's transcript phase and dock/layer state
// ---------------------------------------------------------------------------

export const CONVERSATION_STATES = ["loading", "empty", "ready"] as const;
export type ConversationState = (typeof CONVERSATION_STATES)[number];

export interface ConversationFacts {
  activeSession: boolean;
  snapshotLoaded: boolean;
  rowCount: number;
}

export type ConversationEvent =
  | { type: "facts"; facts: ConversationFacts }
  | { type: "jump-end" }
  | { type: "scroll-start" }
  | { type: "page"; direction: -1 | 1 }
  | { type: "sentinel"; visible: { head: boolean; tail: boolean }; window: { hasOlder: boolean; hasNewer: boolean } }
  | { type: "focus"; focused: boolean };

export type ConversationEffect =
  | { type: "scroll-end" }
  | { type: "scroll-top" }
  | { type: "page"; direction: -1 | 1 }
  | { type: "load"; direction: "head" | "tail" }
  | { type: "focus-transcript"; focused: boolean };

export interface ConversationPort {
  scrollToEnd(animated?: boolean): void;
  scrollToOffset(offset: number, animated?: boolean): void;
  load(direction: "head" | "tail"): void;
  focusTranscript(focused: boolean): void;
}

/** The page phase: draft/empty greeting, loading skeleton, or rows. */
export function conversationStateOf(
  facts: ConversationFacts,
): ConversationState {
  if (!facts.activeSession) return "empty";
  if (!facts.snapshotLoaded) return "loading";
  if (facts.rowCount === 0) return "empty";
  return "ready";
}

/** Whether the transcript has a snapshot to wait for (a draft never loads). */
export function conversationIsDraft(facts: ConversationFacts): boolean {
  return conversationStateOf(facts) === "empty";
}

export const conversationMachine: WeightMachine<ConversationState, ConversationEvent, ConversationEffect> = {
  id: "workspace-chat/conversation",
  initial: "empty",
  states: CONVERSATION_STATES,
  events: ["facts", "jump-end", "scroll-start", "page", "sentinel", "focus"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: conversationStateOf(event.facts), effects: [] };
      case "jump-end":
        return { state, effects: [{ type: "scroll-end" }] };
      case "scroll-start":
        return { state, effects: [{ type: "scroll-top" }] };
      case "page":
        return { state, effects: [{ type: "page", direction: event.direction }] };
      case "sentinel": {
        const decision = sentinelLoadDecision(event.visible, event.window);
        return { state, effects: decision.direction ? [{ type: "load", direction: decision.direction }] : [] };
      }
      case "focus":
        return { state, effects: [{ type: "focus-transcript", focused: event.focused }] };
    }
  },
};

export function runConversationEvent(
  state: ConversationState,
  event: ConversationEvent,
  port: ConversationPort,
): ConversationState {
  const next = conversationMachine.transition(state, event);
  for (const effect of next.effects) {
    if (effect.type === "scroll-end") port.scrollToEnd(false);
    else if (effect.type === "scroll-top") port.scrollToOffset(0, false);
    else if (effect.type === "page") port.scrollToOffset(effect.direction * 400, false);
    else if (effect.type === "load") port.load(effect.direction);
    else if (effect.type === "focus-transcript") port.focusTranscript(effect.focused);
  }
  return next.state;
}

// ---------------------------------------------------------------------------
// Connection banner / read-only banner — layer strips over the transcript
// ---------------------------------------------------------------------------

export const CONNECTION_BANNER_STATES = ["hidden", "reconnecting"] as const;
export type ConnectionBannerState = (typeof CONNECTION_BANNER_STATES)[number];

export interface ConnectionBannerFacts {
  reconnecting: boolean;
}

export type ConnectionBannerEvent = { type: "facts"; facts: ConnectionBannerFacts };

export function connectionBannerStateOf(facts: ConnectionBannerFacts): ConnectionBannerState {
  return facts.reconnecting ? "reconnecting" : "hidden";
}

export const connectionBannerMachine: WeightMachine<ConnectionBannerState, ConnectionBannerEvent> = {
  id: "workspace-chat/connection-banner",
  initial: "hidden",
  states: CONNECTION_BANNER_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: connectionBannerStateOf(event.facts), effects: [] };
  },
};

export const READONLY_BANNER_STATES = ["hidden", "readonly"] as const;
export type ReadonlyBannerState = (typeof READONLY_BANNER_STATES)[number];

export interface ReadonlyBannerFacts {
  readOnly: boolean;
}

export type ReadonlyBannerEvent = { type: "facts"; facts: ReadonlyBannerFacts };

export function readonlyBannerStateOf(facts: ReadonlyBannerFacts): ReadonlyBannerState {
  return facts.readOnly ? "readonly" : "hidden";
}

export const readonlyBannerMachine: WeightMachine<ReadonlyBannerState, ReadonlyBannerEvent> = {
  id: "workspace-chat/readonly-banner",
  initial: "hidden",
  states: READONLY_BANNER_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: readonlyBannerStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Conversation dock — composer / frozen / banners / hidden
// ---------------------------------------------------------------------------

export const CONVERSATION_DOCK_STATES = ["frozen", "composer", "banners", "hidden"] as const;
export type ConversationDockState = (typeof CONVERSATION_DOCK_STATES)[number];

export interface ConversationDockFacts {
  frozen: boolean;
  composerShown: boolean;
  bannersVisible: boolean;
}

export type ConversationDockEvent = { type: "facts"; facts: ConversationDockFacts };

export function conversationDockStateOf(facts: ConversationDockFacts): ConversationDockState {
  if (facts.frozen) return "frozen";
  if (facts.composerShown) return "composer";
  if (facts.bannersVisible) return "banners";
  return "hidden";
}

export const conversationDockMachine: WeightMachine<ConversationDockState, ConversationDockEvent> = {
  id: "workspace-chat/conversation-dock",
  initial: "hidden",
  states: CONVERSATION_DOCK_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: conversationDockStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Messages — the transcript list (window paging + streaming)
// ---------------------------------------------------------------------------

export const MESSAGES_STATES = ["empty", "loading-older", "loading-newer", "streaming", "ready"] as const;
export type MessagesState = (typeof MESSAGES_STATES)[number];

export interface MessagesFacts {
  rowCount: number;
  loadingOlder: boolean;
  loadingNewer: boolean;
  streaming: boolean;
}

export type MessagesEvent =
  | { type: "facts"; facts: MessagesFacts }
  | { type: "sentinel"; visible: { head: boolean; tail: boolean }; window: { hasOlder: boolean; hasNewer: boolean } };

export type MessagesEffect = { type: "load"; direction: "head" | "tail" };

export interface MessagesPort {
  load(direction: "head" | "tail"): void;
}

export function messagesStateOf(facts: MessagesFacts): MessagesState {
  if (facts.rowCount === 0) return "empty";
  if (facts.loadingOlder) return "loading-older";
  if (facts.loadingNewer) return "loading-newer";
  if (facts.streaming) return "streaming";
  return "ready";
}

export const messagesMachine: WeightMachine<MessagesState, MessagesEvent, MessagesEffect> = {
  id: "workspace-chat/messages",
  initial: "empty",
  states: MESSAGES_STATES,
  events: ["facts", "sentinel"],
  transition(state, event) {
    if (event.type === "facts") return { state: messagesStateOf(event.facts), effects: [] };
    const decision = sentinelLoadDecision(event.visible, event.window);
    return {
      state,
      effects: decision.direction ? [{ type: "load", direction: decision.direction }] : [],
    };
  },
};

// ---------------------------------------------------------------------------
// TurnRow — synthetic / waiting / streaming / running / settled / failed
// ---------------------------------------------------------------------------

export const TURN_STATES = ["synthetic", "waiting", "streaming", "running", "interrupted", "failed", "completed"] as const;
export type TurnState = (typeof TURN_STATES)[number];

export interface TurnFacts {
  status: TurnStatus;
  visibleInputCount: number;
  /** Every work segment holds no answer, no thinking and no tool call. */
  maintenanceOnly: boolean;
  isLastRunning: boolean;
  waiting: boolean;
  hasPartial: boolean;
}

export type TurnEvent = { type: "facts"; facts: TurnFacts } | { type: "is-last"; isLast: boolean };

export function turnStateOf(facts: TurnFacts): TurnState {
  if (facts.visibleInputCount === 0 && facts.maintenanceOnly) return "synthetic";
  if (facts.status === "running" || facts.status === "settling") {
    if (facts.waiting) return "waiting";
    if (facts.isLastRunning && facts.status === "running" && facts.hasPartial) return "streaming";
    return "running";
  }
  if (facts.status === "interrupted") return "interrupted";
  if (facts.status === "failed") return "failed";
  return "completed";
}

/** The turn's partial text belongs in the last work segment when one exists. */
export function turnStreamPosition(
  state: TurnState,
  facts: { hasSegments: boolean },
): "none" | "float" | "segment" {
  if (state !== "streaming") return "none";
  return facts.hasSegments ? "segment" : "float";
}

export const turnMachine: WeightMachine<TurnState, TurnEvent> = {
  id: "workspace-chat/turn-row",
  initial: "completed",
  states: TURN_STATES,
  events: ["facts", "is-last"],
  transition(state, event) {
    if (event.type === "facts") return { state: turnStateOf(event.facts), effects: [] };
    return { state, effects: [] };
  },
};

export function turnFactsOf(
  turn: TurnView,
  opts: { isLastRunning: boolean; waiting: boolean; partialText: string | undefined },
): TurnFacts {
  return {
    status: turn.status,
    visibleInputCount: turn.visibleInputs.length,
    maintenanceOnly: turn.workSegments.every(
      (segment) => !segment.assistantText && !segment.assistantThinking && segment.toolCalls.length === 0,
    ),
    isLastRunning: opts.isLastRunning,
    waiting: opts.waiting,
    hasPartial: !!opts.partialText,
  };
}

// ---------------------------------------------------------------------------
// Fold — collapsed / expanded (reasoning, tool groups, segment folds, errors)
// ---------------------------------------------------------------------------

export const FOLD_STATES = ["collapsed", "expanded"] as const;
export type FoldState = (typeof FOLD_STATES)[number];

export type FoldEvent = { type: "toggle" } | { type: "set"; open: boolean };

export function foldStateOf(map: Record<string, boolean>, key: string, fallback: boolean): FoldState {
  return (map[key] ?? fallback) ? "expanded" : "collapsed";
}

export function foldOpen(state: FoldState): boolean {
  return state === "expanded";
}

export function foldToggle(map: Record<string, boolean>, key: string, fallback = false): Record<string, boolean> {
  const current = foldStateOf(map, key, fallback);
  return { ...map, [key]: !foldOpen(current) };
}

export function foldSet(map: Record<string, boolean>, key: string, open: boolean): Record<string, boolean> {
  return { ...map, [key]: foldOpen(foldStateOf({ [key]: open }, key, false)) };
}

export const foldMachine: WeightMachine<FoldState, FoldEvent> = {
  id: "workspace-chat/fold",
  initial: "collapsed",
  states: FOLD_STATES,
  events: ["toggle", "set"],
  transition(state, event) {
    if (event.type === "toggle") return { state: state === "expanded" ? "collapsed" : "expanded", effects: [] };
    return { state: event.open ? "expanded" : "collapsed", effects: [] };
  },
};

// ---------------------------------------------------------------------------
// ReasoningBlock — streaming/settled x collapsed/expanded
// ---------------------------------------------------------------------------

export const REASONING_STATES = [
  "streaming-collapsed",
  "streaming-expanded",
  "settled-collapsed",
  "settled-expanded",
] as const;
export type ReasoningState = (typeof REASONING_STATES)[number];

export interface ReasoningFacts {
  running: boolean;
  open: boolean;
}

export type ReasoningEvent =
  | { type: "facts"; facts: ReasoningFacts }
  | { type: "toggle" }
  | { type: "open"; open: boolean }
  | { type: "running"; running: boolean };

export function reasoningStateOf(facts: ReasoningFacts): ReasoningState {
  return `${facts.running ? "streaming" : "settled"}-${facts.open ? "expanded" : "collapsed"}` as ReasoningState;
}

export const reasoningMachine: WeightMachine<ReasoningState, ReasoningEvent> = {
  id: "workspace-chat/reasoning-block",
  initial: "settled-collapsed",
  states: REASONING_STATES,
  events: ["facts", "toggle", "open", "running"],
  transition(state, event) {
    const [runtime, open] = state.split("-") as ["streaming" | "settled", "collapsed" | "expanded"];
    switch (event.type) {
      case "facts":
        return { state: reasoningStateOf(event.facts), effects: [] };
      case "toggle":
        return { state: reasoningStateOf({ running: runtime === "streaming", open: open !== "expanded" }), effects: [] };
      case "open":
        return { state: reasoningStateOf({ running: runtime === "streaming", open: event.open }), effects: [] };
      case "running":
        return { state: reasoningStateOf({ running: event.running, open: open === "expanded" }), effects: [] };
    }
  },
};

// ---------------------------------------------------------------------------
// Tool row / family — waiting / running / done / failed and collapsed/expanded
// ---------------------------------------------------------------------------

export const TOOL_STATES = ["waiting", "running", "done", "failed"] as const;
export type ToolState = (typeof TOOL_STATES)[number];

export interface ToolFacts {
  tone: "running" | "done" | "failed";
  settled: boolean;
}

export type ToolEvent = { type: "facts"; facts: ToolFacts };

export function toolStateOf(facts: ToolFacts): ToolState {
  if (facts.tone === "failed") return "failed";
  if (facts.tone === "done") return "done";
  return facts.settled ? "running" : "waiting";
}

export const toolMachine: WeightMachine<ToolState, ToolEvent> = {
  id: "workspace-chat/tool-row",
  initial: "waiting",
  states: TOOL_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: toolStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// GuideWaitingRow — waiting / stopping
// ---------------------------------------------------------------------------

export const GUIDE_STATES = ["waiting", "stopping"] as const;
export type GuideState = (typeof GUIDE_STATES)[number];

export interface GuideFacts {
  item: Pick<QueueItemView, "delivery" | "text">;
  stopping: boolean;
}

export type GuideEvent = { type: "facts"; facts: GuideFacts };

export function guideStateOf(facts: GuideFacts): GuideState {
  return facts.stopping ? "stopping" : "waiting";
}

export const guideMachine: WeightMachine<GuideState, GuideEvent> = {
  id: "workspace-chat/guide-waiting-row",
  initial: "waiting",
  states: GUIDE_STATES,
  events: ["facts"],
  transition(state, event) {
    return { state: guideStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// EmptyConversation (welcome) — greeting / suggestion picked
// ---------------------------------------------------------------------------

export const WELCOME_STATES = ["greeting", "prefilled", "no-suggestions"] as const;
export type WelcomeState = (typeof WELCOME_STATES)[number];

export interface WelcomeFacts {
  suggestions: boolean;
  prefilled: boolean;
}

export type WelcomeEvent =
  | { type: "facts"; facts: WelcomeFacts }
  | { type: "pick"; text: string }
  | { type: "reset" };

export type WelcomeEffect = { type: "prefill-composer"; text: string };

export interface WelcomePort {
  prefillComposer(text: string): void;
}

export function welcomeStateOf(facts: WelcomeFacts): WelcomeState {
  if (facts.prefilled) return "prefilled";
  return facts.suggestions ? "greeting" : "no-suggestions";
}

export const welcomeMachine: WeightMachine<WelcomeState, WelcomeEvent, WelcomeEffect> = {
  id: "workspace-chat/empty-conversation",
  initial: "greeting",
  states: WELCOME_STATES,
  events: ["facts", "pick", "reset"],
  transition(state, event) {
    if (event.type === "pick") return { state: "prefilled", effects: [{ type: "prefill-composer", text: event.text }] };
    if (event.type === "reset") return { state: "greeting", effects: [] };
    if (!event.facts.suggestions && !event.facts.prefilled) return { state: "no-suggestions", effects: [] };
    return { state: welcomeStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// ApprovalCard — open / paused / expired / submitting / readonly / conflict /
// answered / timeout / cancelled
// ---------------------------------------------------------------------------

export const APPROVAL_STATES = [
  "open",
  "paused",
  "expired",
  "submitting",
  "readonly",
  "conflict",
  "answered",
  "timeout",
  "cancelled",
] as const;
export type ApprovalState = (typeof APPROVAL_STATES)[number];

export interface ApprovalFacts {
  status: DecisionView["status"];
  paused: boolean;
  expired: boolean;
  submitting: boolean;
  readOnly: boolean;
  conflict: boolean;
}

export type ApprovalEvent =
  | { type: "facts"; facts: ApprovalFacts }
  | { type: "answer"; decisionId: string; optionId: string; text?: string; questionId?: string; skip?: boolean }
  | { type: "pause"; decisionId: string; sessionId: string }
  | { type: "resume"; decisionId: string; sessionId: string }
  | { type: "skip"; decisionId: string }
  | { type: "submit-prompt"; decisionId: string; text: string };

export type ApprovalEffect =
  | { type: "answer"; decisionId: string; optionId: string; text?: string; questionId?: string; skip?: boolean }
  | { type: "adjust-deadline"; decisionId: string; mode: "pause" | "resume"; sessionId: string }
  | { type: "submit-prompt"; decisionId: string; text: string };

export interface ApprovalPort {
  answer(decisionId: string, optionId: string, text?: string, extra?: { questionId?: string; skip?: boolean }): void | Promise<void>;
  adjustDeadline(decisionId: string, mode: "pause" | "resume", sessionId: string): Promise<boolean>;
}

/** Derive the card state. A terminal decision is always terminal; an open one
 * names the strongest in-flight fact (conflict > read-only > expired >
 * submitting > paused). */
export function approvalStateOf(facts: ApprovalFacts): ApprovalState {
  if (facts.status === "answered") return "answered";
  if (facts.status === "timeout") return "timeout";
  if (facts.status === "cancelled") return "cancelled";
  if (facts.readOnly) return "readonly";
  if (facts.expired) return "expired";
  if (facts.submitting) return "submitting";
  if (facts.conflict) return "conflict";
  if (facts.paused) return "paused";
  return "open";
}

/** Structural helpers shared by the card and the tests. */
export function approvalIsTerminal(state: ApprovalState): boolean {
  return state === "answered" || state === "timeout" || state === "cancelled";
}

export function approvalIsOpen(state: ApprovalState): boolean {
  return !approvalIsTerminal(state);
}

/** The option/free-text controls are locked unless the decision is answerable:
 * an open card (possibly paused or carrying an inline conflict) whose answer
 * write is not in flight. */
export function approvalLocked(state: ApprovalState): boolean {
  return state !== "open" && state !== "paused" && state !== "conflict";
}

/** The waiting face (warning family) covers every open-but-unsettled open
 * state except the expired one; terminal decisions are never waiting. */
export function approvalWaiting(state: ApprovalState): boolean {
  return (
    state === "open" ||
    state === "paused" ||
    state === "submitting" ||
    state === "readonly" ||
    state === "conflict"
  );
}

export const approvalMachine: WeightMachine<ApprovalState, ApprovalEvent, ApprovalEffect> = {
  id: "workspace-chat/approval-card",
  initial: "open",
  states: APPROVAL_STATES,
  events: ["facts", "answer", "pause", "resume", "skip", "submit-prompt"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: approvalStateOf(event.facts), effects: [] };
      case "answer": {
        if (approvalLocked(state)) return { state, effects: [] };
        const effect: ApprovalEffect = {
          type: "answer",
          decisionId: event.decisionId,
          optionId: event.optionId,
          ...(event.text !== undefined ? { text: event.text } : {}),
          ...(event.questionId !== undefined ? { questionId: event.questionId } : {}),
          ...(event.skip ? { skip: true } : {}),
        };
        return { state: "submitting", effects: [effect] };
      }
      case "skip":
        if (approvalLocked(state)) return { state, effects: [] };
        return {
          state: "submitting",
          effects: [{ type: "answer", decisionId: event.decisionId, optionId: "", skip: true }],
        };
      case "submit-prompt":
        if (approvalLocked(state) || !event.text.trim()) return { state, effects: [] };
        return {
          state: "submitting",
          effects: [{ type: "submit-prompt", decisionId: event.decisionId, text: event.text }],
        };
      case "pause":
        if (approvalLocked(state) || state === "paused") return { state, effects: [] };
        return {
          state: "paused",
          effects: [{ type: "adjust-deadline", decisionId: event.decisionId, mode: "pause", sessionId: event.sessionId }],
        };
      case "resume":
        if (approvalLocked(state) && state !== "paused") return { state, effects: [] };
        return {
          state,
          effects: [{ type: "adjust-deadline", decisionId: event.decisionId, mode: "resume", sessionId: event.sessionId }],
        };
    }
  },
};

// ---------------------------------------------------------------------------
// BatchQuestionRow — answerable / locked / disabled
// ---------------------------------------------------------------------------

export const BATCH_QUESTION_STATES = ["answerable", "locked", "disabled"] as const;
export type BatchQuestionState = (typeof BATCH_QUESTION_STATES)[number];

export interface BatchQuestionFacts {
  open: boolean;
  answered: boolean;
  submitting: boolean;
  readOnly: boolean;
}

export type BatchQuestionEvent = { type: "facts"; facts: BatchQuestionFacts };

export function batchQuestionStateOf(facts: BatchQuestionFacts): BatchQuestionState {
  if (facts.answered) return "locked";
  if (!facts.open || facts.submitting || facts.readOnly) return "disabled";
  return "answerable";
}

export const batchQuestionMachine: WeightMachine<BatchQuestionState, BatchQuestionEvent> = {
  id: "workspace-chat/batch-question",
  initial: "answerable",
  states: BATCH_QUESTION_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: batchQuestionStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Composer — disabled / idle / sending / busy-queue / busy-guide / stopping
// ---------------------------------------------------------------------------

export const COMPOSER_STATES = [
  "disabled",
  "stopping",
  "sending",
  "busy-guide",
  "busy-queue",
  "idle-ready",
  "idle-empty",
] as const;
export type ComposerState = (typeof COMPOSER_STATES)[number];

export interface ComposerFacts {
  enabled: boolean;
  send: boolean;
  readOnly: boolean;
  busy: boolean;
  stopping: boolean;
  sending: boolean;
  commandSubmitting: boolean;
  hasContent: boolean;
  guide: boolean;
  mode: Delivery;
}

export type ComposerEvent =
  | { type: "facts"; facts: ComposerFacts }
  | { type: "mode"; mode: Delivery }
  | { type: "submit" }
  | { type: "stop" };

export type ComposerEffect =
  | { type: "set-mode"; mode: Delivery }
  | { type: "submit" }
  | { type: "stop" };

export interface ComposerPort {
  setMode(mode: Delivery): void;
  submit(): void;
  stop(): void;
}

export function composerStateOf(facts: ComposerFacts): ComposerState {
  if (!facts.enabled || !facts.send || facts.readOnly) return "disabled";
  if (facts.stopping) return "stopping";
  if (facts.sending || facts.commandSubmitting) return "sending";
  if (facts.busy) return facts.guide && facts.mode === "guide" ? "busy-guide" : "busy-queue";
  return facts.hasContent ? "idle-ready" : "idle-empty";
}

/** Effective delivery mode: guide applies only while a run is active and the
 * host offers the guide tab; an idle session always sends queue. */
export function composerEffectiveMode(facts: Pick<ComposerFacts, "busy" | "guide" | "mode">): Delivery {
  return facts.busy && facts.guide ? facts.mode : "queue";
}

export function composerCanSend(facts: ComposerFacts): boolean {
  const state = composerStateOf(facts);
  return facts.hasContent && facts.enabled && facts.send && !facts.readOnly && state !== "sending" && state !== "stopping";
}

/** The placeholder face key, derived from the machine state alone. */
export function composerPlaceholderKey(state: ComposerState, narrow: boolean, custom: string | undefined): string {
  if (custom) return "custom";
  switch (state) {
    case "stopping":
      return narrow ? "stoppingNarrow" : "stopping";
    case "busy-guide":
      return narrow ? "guideNarrow" : "guide";
    case "busy-queue":
      return narrow ? "queueNarrow" : "queue";
    default:
      return "idle";
  }
}

/** The toolbar hint key, derived from the machine state alone. */
export function composerHintKey(state: ComposerState): string {
  switch (state) {
    case "stopping":
      return "stopping";
    case "busy-guide":
      return "guide";
    case "busy-queue":
      return "queue";
    default:
      return "idle";
  }
}

export const composerMachine: WeightMachine<ComposerState, ComposerEvent, ComposerEffect> = {
  id: "workspace-chat/composer",
  initial: "idle-empty",
  states: COMPOSER_STATES,
  events: ["facts", "mode", "submit", "stop"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: composerStateOf(event.facts), effects: [] };
      case "mode":
        return { state, effects: [{ type: "set-mode", mode: event.mode }] };
      case "submit":
        if (state !== "idle-ready" && state !== "busy-queue" && state !== "busy-guide") {
          return { state, effects: [] };
        }
        return { state, effects: [{ type: "submit" }] };
      case "stop":
        if (state === "stopping" || state === "disabled" || state === "idle-empty" || state === "idle-ready" || state === "sending") {
          return { state, effects: [] };
        }
        return { state, effects: [{ type: "stop" }] };
    }
  },
};

// ---------------------------------------------------------------------------
// Queue preview — hidden / queued / frozen
// ---------------------------------------------------------------------------

export const QUEUE_STATES = ["hidden", "queued", "frozen"] as const;
export type QueueState = (typeof QUEUE_STATES)[number];

export interface QueueFacts {
  items: readonly QueueItemView[];
}

export type QueueEvent = { type: "facts"; facts: QueueFacts };

export function queueStateOf(facts: QueueFacts): QueueState {
  const items = facts.items.filter((item) => item.delivery !== "guide");
  if (items.length === 0) return "hidden";
  return items.some((item) => item.frozen === true) ? "frozen" : "queued";
}

export const queueMachine: WeightMachine<QueueState, QueueEvent> = {
  id: "workspace-chat/queue-preview",
  initial: "hidden",
  states: QUEUE_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: queueStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Command menu — loading / error / empty / nomatch / ready
// ---------------------------------------------------------------------------

export const COMMAND_MENU_STATES = ["loading", "error", "empty", "nomatch", "ready"] as const;
export type CommandMenuState = (typeof COMMAND_MENU_STATES)[number];

export interface CommandMenuFacts {
  loading: boolean;
  error: string | null;
  hasCatalog: boolean;
  catalogCount: number;
  matchCount: number;
}

export type CommandMenuEvent =
  | { type: "facts"; facts: CommandMenuFacts }
  | { type: "pick"; name: string; available: boolean; busy: boolean }
  | { type: "retry" };

export type CommandMenuEffect = { type: "pick"; name: string } | { type: "retry" };

export interface CommandMenuPort {
  run(effect: CommandMenuEffect): void;
}

export function commandMenuStateOf(facts: CommandMenuFacts): CommandMenuState {
  if (facts.error) return "error";
  if (facts.loading && !facts.hasCatalog) return "loading";
  if (facts.hasCatalog && facts.catalogCount === 0) return facts.loading ? "ready" : "empty";
  if (facts.hasCatalog && facts.matchCount === 0) return facts.loading ? "ready" : "nomatch";
  if (facts.hasCatalog) return "ready";
  return "empty";
}

export const commandMenuMachine: WeightMachine<CommandMenuState, CommandMenuEvent, CommandMenuEffect> = {
  id: "workspace-chat/composer-commands",
  initial: "empty",
  states: COMMAND_MENU_STATES,
  events: ["facts", "pick", "retry"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: commandMenuStateOf(event.facts), effects: [] };
      case "pick":
        if (!event.available || event.busy) return { state, effects: [] };
        return { state, effects: [{ type: "pick", name: event.name }] };
      case "retry":
        return { state, effects: [{ type: "retry" }] };
    }
  },
};

// ---------------------------------------------------------------------------
// Command form — closed / editing / invalid / executing / error
// ---------------------------------------------------------------------------

export const COMMAND_FORM_STATES = ["closed", "editing", "invalid", "executing", "error"] as const;
export type CommandFormState = (typeof COMMAND_FORM_STATES)[number];

export interface CommandFormFacts {
  open: boolean;
  fieldErrors: number;
  error: string;
  executing: boolean;
}

export type CommandFormEvent =
  | { type: "facts"; facts: CommandFormFacts }
  | { type: "execute" }
  | { type: "cancel" };

export type CommandFormEffect = { type: "execute" } | { type: "cancel" };

export interface CommandFormPort {
  run(effect: CommandFormEffect): void;
}

export function commandFormStateOf(facts: CommandFormFacts): CommandFormState {
  if (!facts.open) return "closed";
  if (facts.executing) return "executing";
  if (facts.error) return "error";
  if (facts.fieldErrors > 0) return "invalid";
  return "editing";
}

export const commandFormMachine: WeightMachine<CommandFormState, CommandFormEvent, CommandFormEffect> = {
  id: "workspace-chat/command-form",
  initial: "closed",
  states: COMMAND_FORM_STATES,
  events: ["facts", "execute", "cancel"],
  transition(state, event) {
    if (event.type === "execute") {
      if (state === "closed" || state === "executing") {
        return { state, effects: [] };
      }
      return { state, effects: [{ type: "execute" }] };
    }
    if (event.type === "cancel") {
      if (state === "closed" || state === "executing") return { state, effects: [] };
      return { state, effects: [{ type: "cancel" }] };
    }
    return { state: commandFormStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Completion menu — closed / loading / empty / error / ready
// ---------------------------------------------------------------------------

export const COMPLETION_STATES = ["closed", "loading", "empty", "error", "ready"] as const;
export type CompletionState = (typeof COMPLETION_STATES)[number];

export interface CompletionFacts {
  active: boolean;
  current: boolean;
  loading: boolean;
  error: string | null;
  total: number;
}

export type CompletionEvent = { type: "facts"; facts: CompletionFacts } | { type: "pick"; insert: string };

export type CompletionEffect = { type: "pick"; insert: string };

export interface CompletionPort {
  run(effect: CompletionEffect): void;
}

export function completionStateOf(facts: CompletionFacts): CompletionState {
  if (!facts.active) return "closed";
  if (facts.error) return "error";
  if (facts.loading && facts.total === 0) return "loading";
  if (!facts.current) return "closed";
  if (facts.total > 0) return "ready";
  return "empty";
}

export const completionMachine: WeightMachine<CompletionState, CompletionEvent, CompletionEffect> = {
  id: "workspace-chat/composer-completion",
  initial: "closed",
  states: COMPLETION_STATES,
  events: ["facts", "pick"],
  transition(state, event) {
    if (event.type === "pick") return { state, effects: [{ type: "pick", insert: event.insert }] };
    return { state: completionStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Model picker — closed / open / loading / empty / error / surface-confirm /
// switching; chip — tenant-default / session-selection
// ---------------------------------------------------------------------------

export const MODEL_PICKER_STATES = ["closed", "open", "loading", "empty", "error", "surface-confirm", "switching"] as const;
export type ModelPickerState = (typeof MODEL_PICKER_STATES)[number];

export interface ModelPickerFacts {
  open: boolean;
  switching: boolean;
  pendingConfirm: boolean;
  registryLoaded: boolean;
  registryError: string;
  selectableCount: number;
}

export type ModelPickerEvent =
  | { type: "facts"; facts: ModelPickerFacts }
  | { type: "open" }
  | { type: "close" }
  | { type: "select"; modelId: string; providerId: string }
  | { type: "confirm-switch" }
  | { type: "cancel-switch" }
  | { type: "reset" };

export type ModelPickerEffect =
  | { type: "load-registry" }
  | { type: "select"; modelId: string; providerId: string }
  | { type: "confirm-switch" }
  | { type: "cancel-switch" }
  | { type: "reset" };

export interface ModelPickerPort {
  run(effect: ModelPickerEffect): void;
}

export function modelPickerStateOf(facts: ModelPickerFacts): ModelPickerState {
  if (!facts.open) return "closed";
  if (facts.switching) return "switching";
  if (facts.pendingConfirm) return "surface-confirm";
  if (facts.registryError && facts.selectableCount === 0) return "error";
  if (!facts.registryLoaded && !facts.registryError) return "loading";
  if (facts.registryLoaded && facts.selectableCount === 0) return "empty";
  return "open";
}

export const modelPickerMachine: WeightMachine<ModelPickerState, ModelPickerEvent, ModelPickerEffect> = {
  id: "workspace-chat/model-picker",
  initial: "closed",
  states: MODEL_PICKER_STATES,
  events: ["facts", "open", "close", "select", "confirm-switch", "cancel-switch", "reset"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: modelPickerStateOf(event.facts), effects: [] };
      case "open":
        return { state: "open", effects: [{ type: "load-registry" }] };
      case "close":
        return { state: "closed", effects: [] };
      case "select":
        if (state === "closed" || state === "loading" || state === "empty" || state === "error" || state === "switching") {
          return { state, effects: [] };
        }
        return { state, effects: [{ type: "select", modelId: event.modelId, providerId: event.providerId }] };
      case "confirm-switch":
        if (state !== "surface-confirm") return { state, effects: [] };
        return { state: "switching", effects: [{ type: "confirm-switch" }] };
      case "cancel-switch":
        if (state !== "surface-confirm") return { state, effects: [] };
        return { state: "open", effects: [{ type: "cancel-switch" }] };
      case "reset":
        if (state === "closed") return { state, effects: [] };
        return { state, effects: [{ type: "reset" }] };
    }
  },
};

export const MODEL_CHIP_STATES = ["tenant-default", "session-selection"] as const;
export type ModelChipState = (typeof MODEL_CHIP_STATES)[number];

export interface ModelChipFacts {
  hasSessionSelection: boolean;
}

export type ModelChipEvent = { type: "facts"; facts: ModelChipFacts } | { type: "press" };

export type ModelChipEffect = { type: "open-picker" };

export function modelChipStateOf(facts: ModelChipFacts): ModelChipState {
  return facts.hasSessionSelection ? "session-selection" : "tenant-default";
}

export const modelChipMachine: WeightMachine<ModelChipState, ModelChipEvent, ModelChipEffect> = {
  id: "workspace-chat/model-chip",
  initial: "tenant-default",
  states: MODEL_CHIP_STATES,
  events: ["facts", "press"],
  transition(state, event) {
    if (event.type === "press") return { state, effects: [{ type: "open-picker" }] };
    return { state: modelChipStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Attachment row — loading / forbidden / error / file-forbidden / thumbnail
// states / ready
// ---------------------------------------------------------------------------

export const ATTACHMENT_STATES = [
  "loading",
  "forbidden",
  "error",
  "file-forbidden",
  "thumb-pending",
  "thumb-ready",
  "thumb-failed",
  "thumb-none",
  "ready",
] as const;
export type AttachmentState = (typeof ATTACHMENT_STATES)[number];

export interface AttachmentFacts {
  status: "loading" | "ready" | "forbidden" | "error";
  access: "checking" | "ok" | "forbidden" | "error";
  isImage: boolean;
  hasThumbSource: boolean;
  thumbStatus: "ready" | "pending" | "failed" | "none" | undefined;
  thumbLoaded: boolean;
  thumbFailed: boolean;
}

export type AttachmentEvent =
  | { type: "facts"; facts: AttachmentFacts }
  | { type: "retry" }
  | { type: "download"; fileId: string }
  | { type: "open-result"; opened: boolean; note?: string };

export type AttachmentEffect =
  | { type: "retry" }
  | { type: "download"; fileId: string }
  | { type: "note"; note: string };

export interface AttachmentPort {
  run(effect: AttachmentEffect): void;
}

export function attachmentStateOf(facts: AttachmentFacts): AttachmentState {
  if (facts.status === "loading") return "loading";
  if (facts.status === "forbidden") return "forbidden";
  if (facts.status === "error") return "error";
  if (facts.access === "forbidden") return "file-forbidden";
  if (facts.hasThumbSource) {
    if (facts.access === "checking") return "thumb-pending";
    if (facts.thumbFailed) return "thumb-failed";
    if (facts.thumbLoaded) return "thumb-ready";
    return "thumb-pending";
  }
  if (facts.isImage) return facts.thumbStatus === "failed" ? "thumb-failed" : "thumb-none";
  return "ready";
}

export const attachmentMachine: WeightMachine<AttachmentState, AttachmentEvent, AttachmentEffect> = {
  id: "workspace-chat/attachment-row",
  initial: "loading",
  states: ATTACHMENT_STATES,
  events: ["facts", "retry", "download", "open-result"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: attachmentStateOf(event.facts), effects: [] };
      case "retry":
        return { state, effects: [{ type: "retry" }] };
      case "download":
        if (state === "file-forbidden" || state === "forbidden") return { state, effects: [] };
        return { state, effects: [{ type: "download", fileId: event.fileId }] };
      case "open-result":
        return { state, effects: event.opened ? [] : [{ type: "note", note: event.note ?? "open failed" }] };
    }
  },
};

// ---------------------------------------------------------------------------
// Message markdown — streaming / settled
// ---------------------------------------------------------------------------

export const MESSAGE_RESPONSE_STATES = ["streaming", "settled"] as const;
export type MessageResponseState = (typeof MESSAGE_RESPONSE_STATES)[number];

export interface MessageResponseFacts {
  streaming: boolean;
}

export type MessageResponseEvent = { type: "facts"; facts: MessageResponseFacts };

export function messageResponseStateOf(facts: MessageResponseFacts): MessageResponseState {
  return facts.streaming ? "streaming" : "settled";
}

export const messageResponseMachine: WeightMachine<MessageResponseState, MessageResponseEvent> = {
  id: "workspace-chat/message-markdown",
  initial: "settled",
  states: MESSAGE_RESPONSE_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: messageResponseStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Turn error banner — hidden / shown / detail-open; offline banner
// ---------------------------------------------------------------------------

export const TURN_ERROR_BANNER_STATES = ["hidden", "shown", "detail-open"] as const;
export type TurnErrorBannerState = (typeof TURN_ERROR_BANNER_STATES)[number];

export interface TurnErrorBannerFacts {
  visible: boolean;
  detailOpen: boolean;
}

export type TurnErrorBannerEvent = { type: "facts"; facts: TurnErrorBannerFacts } | { type: "toggle-detail" } | { type: "dismiss" };

export function turnErrorBannerStateOf(facts: TurnErrorBannerFacts): TurnErrorBannerState {
  if (!facts.visible) return "hidden";
  return facts.detailOpen ? "detail-open" : "shown";
}

export const turnErrorBannerMachine: WeightMachine<TurnErrorBannerState, TurnErrorBannerEvent> = {
  id: "workspace-chat/turn-error-banner",
  initial: "hidden",
  states: TURN_ERROR_BANNER_STATES,
  events: ["facts", "toggle-detail", "dismiss"],
  transition(state, event) {
    if (event.type === "facts") return { state: turnErrorBannerStateOf(event.facts), effects: [] };
    if (event.type === "dismiss") return { state: "hidden", effects: [] };
    if (event.type === "toggle-detail") {
      return { state: turnErrorBannerStateOf({ visible: state !== "hidden", detailOpen: state !== "detail-open" }), effects: [] };
    }
    return { state, effects: [] };
  },
};

export const OFFLINE_BANNER_STATES = ["online", "offline"] as const;
export type OfflineBannerState = (typeof OFFLINE_BANNER_STATES)[number];

export interface OfflineBannerFacts {
  offline: boolean;
}

export type OfflineBannerEvent = { type: "facts"; facts: OfflineBannerFacts };

export function offlineBannerStateOf(facts: OfflineBannerFacts): OfflineBannerState {
  return facts.offline ? "offline" : "online";
}

export const offlineBannerMachine: WeightMachine<OfflineBannerState, OfflineBannerEvent> = {
  id: "workspace-chat/offline-banner",
  initial: "online",
  states: OFFLINE_BANNER_STATES,
  events: ["facts"],
  transition(_state, event) {
    return { state: offlineBannerStateOf(event.facts), effects: [] };
  },
};

// ---------------------------------------------------------------------------
// Typing-pause resume retry (approval card) — kept as a pure transition helper
// ---------------------------------------------------------------------------

/** What one unmount-cleanup resume tick should do: stop when the typing pause
 * is already cleared (a blur/background resume was accepted) or the decision
 * settled in the window (a stray resume would be a duplicate or a 409); wait
 * while another countdown write is in flight; else send the resume. */
export type TypingResumeRetry = "stop" | "wait" | "resume";
export function typingResumeRetry(state: {
  pausedByTyping: boolean;
  open: boolean;
  adjusting: boolean;
}): TypingResumeRetry {
  if (!state.pausedByTyping || !state.open) return "stop";
  if (state.adjusting) return "wait";
  return "resume";
}

/** The turn ordinal header detail (jixoai/keel#687 review): only a positive
 * session ordinal renders as `#N`; non-session turns omit the detail. */
export function ordinalDetail(ordinal: number): string | undefined {
  return ordinal > 0 ? `#${ordinal}` : undefined;
}

/** Re-exported ScrollState shape so conversation components can name it
 * without importing the contract twice. */
export type { ScrollState };
