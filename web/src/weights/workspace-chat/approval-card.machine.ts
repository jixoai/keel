// Pure state machine for the ApprovalCard Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { DecisionView } from "../../data/contract";
import type { WeightMachine } from "../types";

export type ApprovalCardState =
  | "open"
  | "paused"
  | "expired"
  | "submitting"
  | "readonly"
  | "conflict"
  | "answered"
  | "timeout"
  | "cancelled";

export interface ApprovalCardFacts {
  readonly status: DecisionView["status"];
  readonly paused: boolean;
  readonly expired: boolean;
  readonly submitting: boolean;
  readonly readOnly: boolean;
  readonly conflict: boolean;
}

export type ApprovalCardEvent =
  | { readonly type: "facts"; readonly facts: ApprovalCardFacts }
  | { readonly type: "answer"; readonly decisionId: string; readonly optionId: string }
  | { readonly type: "skip"; readonly decisionId: string }
  | { readonly type: "submit-prompt"; readonly decisionId: string; readonly text: string }
  | { readonly type: "pause"; readonly decisionId: string; readonly sessionId: string }
  | { readonly type: "resume"; readonly decisionId: string; readonly sessionId: string };

export type ApprovalCardEffectType = "answer" | "submit-prompt" | "adjust-deadline";

/** Derive the card state. A terminal decision is always terminal; an open one
 * names the strongest in-flight fact (read-only > expired > submitting >
 * conflict > paused). */
export function approvalStateOf(facts: ApprovalCardFacts): ApprovalCardState {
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

export function approvalIsTerminal(state: ApprovalCardState): boolean {
  return state === "answered" || state === "timeout" || state === "cancelled";
}

export function approvalIsOpen(state: ApprovalCardState): boolean {
  return !approvalIsTerminal(state);
}

/** The option/free-text controls are locked unless the decision is answerable:
 * an open card (possibly paused or carrying an inline conflict) whose answer
 * write is not in flight. */
export function approvalLocked(state: ApprovalCardState): boolean {
  return state !== "open" && state !== "paused" && state !== "conflict";
}

/** The waiting face (warning family) covers every open-but-unsettled open
 * state except the expired one; terminal decisions are never waiting. */
export function approvalWaiting(state: ApprovalCardState): boolean {
  return state === "open" || state === "paused" || state === "submitting" || state === "readonly" || state === "conflict";
}

/** What one unmount-cleanup resume tick should do: stop when the typing pause
 * is already cleared (a blur/background resume was accepted) or the decision
 * settled in the window (a stray resume would be a duplicate or a 409); wait
 * while another countdown write is in flight; else send the resume. */
export type TypingResumeRetry = "stop" | "wait" | "resume";
export function typingResumeRetry(state: { pausedByTyping: boolean; open: boolean; adjusting: boolean }): TypingResumeRetry {
  if (!state.pausedByTyping || !state.open) return "stop";
  if (state.adjusting) return "wait";
  return "resume";
}

export const machine: WeightMachine<ApprovalCardState, ApprovalCardEvent> = {
  id: "workspace-chat.approval-card",
  initial: "open",
  states: ["open", "paused", "expired", "submitting", "readonly", "conflict", "answered", "timeout", "cancelled"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: approvalStateOf(event.facts) };
      case "answer":
        if (approvalLocked(state)) return { state, error: "locked" };
        return { state: "submitting", effects: [{ type: "answer", detail: event.optionId }] };
      case "skip":
        if (approvalLocked(state)) return { state, error: "locked" };
        return { state: "submitting", effects: [{ type: "answer", detail: "skip" }] };
      case "submit-prompt":
        if (approvalLocked(state)) return { state, error: "locked" };
        if (event.text.trim() === "") return { state, error: "empty-prompt" };
        return { state: "submitting", effects: [{ type: "submit-prompt" }] };
      case "pause":
        if (state !== "open" && state !== "conflict") return { state, error: "not-open" };
        return { state: "paused", effects: [{ type: "adjust-deadline", detail: "pause" }] };
      case "resume":
        if (state !== "paused" && state !== "conflict") return { state, error: "not-paused" };
        return { state, effects: [{ type: "adjust-deadline", detail: "resume" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
