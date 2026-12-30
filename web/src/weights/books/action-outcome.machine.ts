// ActionOutcomeMachine — a one-line action result face (#717 misc lane):
// hidden (no result yet) / ok / failed. Used by the CLI capability copy row
// and the terminal plugin browser hand-off; the payload text/key is a
// controller input, the visible tone face is the machine state.
import type { WeightMachine, WeightStep } from "../types";

export const ACTION_OUTCOME_STATES = ["hidden", "ok", "failed"] as const;
export type ActionOutcomeState = (typeof ACTION_OUTCOME_STATES)[number];

export type ActionOutcomeEvent =
  | { readonly type: "show"; readonly ok: boolean }
  | { readonly type: "clear" }
  | { readonly type: "facts"; readonly ok: boolean | null };

export function actionOutcomeStateOf(ok: boolean | null): ActionOutcomeState {
  return ok === null ? "hidden" : ok ? "ok" : "failed";
}

export const machine: WeightMachine<ActionOutcomeState, ActionOutcomeEvent> = {
  id: "books.action-outcome",
  initial: "hidden",
  states: ACTION_OUTCOME_STATES,
  transition(state, event): WeightStep<ActionOutcomeState> {
    switch (event.type) {
      case "show":
        return { state: event.ok ? "ok" : "failed" };
      case "facts":
        return { state: actionOutcomeStateOf(event.ok) };
      case "clear":
        if (state === "hidden") return { state, error: "already-hidden" };
        return { state: "hidden" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
