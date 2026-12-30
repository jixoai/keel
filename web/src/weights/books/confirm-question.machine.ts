// ConfirmQuestionMachine — the app-root confirmation's question kind
// (#717 misc lane). Pure (`import type` only): closed when no question is up,
// `session` for the owner-bound delete-session question, `generic` for the
// generic requestConfirm question. The question payloads are controller
// inputs; this machine owns which question kind is visible.
import type { WeightMachine, WeightStep } from "../types";

export const CONFIRM_QUESTION_STATES = ["closed", "session", "generic"] as const;
export type ConfirmQuestionState = (typeof CONFIRM_QUESTION_STATES)[number];

export interface ConfirmQuestionFacts {
  readonly hasSession: boolean;
  readonly hasGeneric: boolean;
}

export type ConfirmQuestionEvent =
  | { readonly type: "facts"; readonly facts: ConfirmQuestionFacts }
  | { readonly type: "open-session" }
  | { readonly type: "open-generic" }
  | { readonly type: "cancel" };

export function confirmQuestionStateOf(facts: ConfirmQuestionFacts): ConfirmQuestionState {
  if (facts.hasSession) return "session";
  if (facts.hasGeneric) return "generic";
  return "closed";
}

export const machine: WeightMachine<ConfirmQuestionState, ConfirmQuestionEvent> = {
  id: "books.confirm-question",
  initial: "closed",
  states: CONFIRM_QUESTION_STATES,
  transition(state, event): WeightStep<ConfirmQuestionState> {
    switch (event.type) {
      case "facts":
        return { state: confirmQuestionStateOf(event.facts) };
      case "open-session":
        return { state: "session" };
      case "open-generic":
        return { state: "generic" };
      case "cancel":
        if (state === "closed") return { state, error: "not-open" };
        return { state: "closed" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
