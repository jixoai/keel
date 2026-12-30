// ToastsMachine — the app root's notice toast stack faces (#717 misc lane).
// Pure (`import type` only): empty / items; the toast entries are a controller
// input fed from the store's notice.
import type { WeightMachine, WeightStep } from "../types";

export const TOASTS_STATES = ["empty", "items"] as const;
export type ToastsState = (typeof TOASTS_STATES)[number];

export interface ToastsFacts {
  readonly count: number;
}

export type ToastsEvent = { readonly type: "facts"; readonly facts: ToastsFacts };

export function toastsStateOf(facts: ToastsFacts): ToastsState {
  return facts.count === 0 ? "empty" : "items";
}

export const machine: WeightMachine<ToastsState, ToastsEvent> = {
  id: "workspace-nav.toasts",
  initial: "empty",
  states: TOASTS_STATES,
  transition(state, event): WeightStep<ToastsState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: toastsStateOf(event.facts) };
  },
};
