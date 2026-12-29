// Pure state machine for the BatchQuestionRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type BatchQuestionState = 'answerable' | 'locked' | 'disabled';

export type BatchQuestionEvent = { readonly type: "facts"; readonly open: boolean, readonly answered: boolean, readonly submitting: boolean, readonly readOnly: boolean };

export const machine: WeightMachine<BatchQuestionState, BatchQuestionEvent> = {
  id: "workspace-chat.batch-question",
  initial: "answerable",
  states: ['answerable', 'locked', 'disabled'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    if (event.answered) return { state: "locked" };
    if (!event.open || event.submitting || event.readOnly) return { state: "disabled" };
    return { state: "answerable" };
  },
};
