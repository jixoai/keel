// Pure state machine for the ApprovalCard Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ApprovalCardEffect = "answer" | "submit-prompt" | "adjust-deadline";

export type ApprovalCardState = 'open' | 'paused' | 'expired' | 'submitting' | 'readonly' | 'conflict' | 'answered' | 'timeout' | 'cancelled';

export type ApprovalCardEvent = { readonly type: "facts"; readonly status: "open" | "answered" | "timeout" | "cancelled", readonly paused: boolean, readonly expired: boolean, readonly submitting: boolean, readonly readOnly: boolean, readonly conflict: boolean } | { readonly type: "answer"; readonly decisionId: string; readonly optionId: string } | { readonly type: "skip"; readonly decisionId: string } | { readonly type: "submit-prompt"; readonly decisionId: string; readonly text: string } | { readonly type: "pause"; readonly decisionId: string; readonly sessionId: string } | { readonly type: "resume"; readonly decisionId: string; readonly sessionId: string };

export const machine: WeightMachine<ApprovalCardState, ApprovalCardEvent> = {
  id: "workspace-chat.approval-card",
  initial: "open",
  states: ['open', 'paused', 'expired', 'submitting', 'readonly', 'conflict', 'answered', 'timeout', 'cancelled'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (event.status === "answered") return { state: "answered" };
        if (event.status === "timeout") return { state: "timeout" };
        if (event.status === "cancelled") return { state: "cancelled" };
        if (event.readOnly) return { state: "readonly" };
        if (event.expired) return { state: "expired" };
        if (event.submitting) return { state: "submitting" };
        if (event.conflict) return { state: "conflict" };
        if (event.paused) return { state: "paused" };
        return { state: "open" };
      case "answer":
        if (state === "open" || state === "paused" || state === "conflict") return { state: "submitting", effects: [{ type: "answer", detail: event.optionId }] };
        return { state, error: "locked" };
      case "skip":
        if (state === "open" || state === "paused" || state === "conflict") return { state: "submitting", effects: [{ type: "answer", detail: "skip" }] };
        return { state, error: "locked" };
      case "submit-prompt":
        if (state !== "open" && state !== "paused" && state !== "conflict") return { state, error: "locked" };
        if (event.text.trim() === "") return { state, error: "empty-prompt" };
        return { state: "submitting", effects: [{ type: "submit-prompt" }] };
      case "pause":
        if (state === "open" || state === "conflict") return { state: "paused", effects: [{ type: "adjust-deadline", detail: "pause" }] };
        return { state, error: "not-open" };
      case "resume":
        if (state === "paused" || state === "conflict") return { state, effects: [{ type: "adjust-deadline", detail: "resume" }] };
        return { state, error: "not-paused" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
