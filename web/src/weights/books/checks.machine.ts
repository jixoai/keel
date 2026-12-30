// Books confirmation-checklist machine (issue #717 cleanup): the high-risk
// confirm checkbox gate is empty (no required keys) / none / partial / all
// checked. The checkbox payload is a controller input; the submit-gating face
// is this machine's state.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const CHECKS_STATES = ["empty", "none", "partial", "all"] as const;
export type ChecksState = (typeof CHECKS_STATES)[number];

export interface ChecksFacts {
  readonly required: number;
  readonly checked: number;
}

export type ChecksEvent =
  | { readonly type: "facts"; readonly facts: ChecksFacts }
  | { readonly type: "reset" };

export type ChecksEffect = "clear-checks";

export function checksStateOf(facts: ChecksFacts): ChecksState {
  if (facts.required <= 0) return "empty";
  if (facts.checked <= 0) return "none";
  if (facts.checked >= facts.required) return "all";
  return "partial";
}

export const machine: WeightMachine<ChecksState, ChecksEvent> = {
  id: "books.checks",
  initial: "empty",
  states: CHECKS_STATES,
  transition(state, event): WeightStep<ChecksState> {
    switch (event.type) {
      case "facts":
        return { state: checksStateOf(event.facts) };
      case "reset":
        return { state: "empty", effects: [{ type: "clear-checks" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
