// Pure state machine for the BatchQuestionRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type BatchQuestionState = "answerable" | "locked" | "disabled";

export interface BatchQuestionFacts {
  readonly open: boolean;
  readonly answered: boolean;
  readonly submitting: boolean;
  readonly readOnly: boolean;
}

export type BatchQuestionEvent = { readonly type: "facts"; readonly facts: BatchQuestionFacts };

export function batchQuestionStateOf(facts: BatchQuestionFacts): BatchQuestionState {
  if (facts.answered) return "locked";
  if (!facts.open || facts.submitting || facts.readOnly) return "disabled";
  return "answerable";
}

export const machine: WeightMachine<BatchQuestionState, BatchQuestionEvent> = {
  id: "workspace-chat.batch-question",
  initial: "answerable",
  states: ["answerable", "locked", "disabled"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: batchQuestionStateOf(event.facts) };
  },
};
