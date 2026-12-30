// Books disclosure/copied toggle machine (issue #717, Keel-Weight cleanup).
// Pure module (`import type` only): two-state switches (show-all disclosure,
// copied confirmation) are machine states, never a bare signal.
import type { WeightMachine, WeightStep } from "../types";

export const TOGGLE_STATES = ["off", "on"] as const;
export type ToggleState = (typeof TOGGLE_STATES)[number];

export type ToggleEvent =
  | { readonly type: "facts"; readonly value: boolean }
  | { readonly type: "set"; readonly value: boolean }
  | { readonly type: "toggle" };

export const machine: WeightMachine<ToggleState, ToggleEvent> = {
  id: "books.toggle",
  initial: "off",
  states: TOGGLE_STATES,
  transition(state, event): WeightStep<ToggleState> {
    switch (event.type) {
      case "facts":
      case "set":
        return { state: event.value ? "on" : "off" };
      case "toggle":
        return { state: state === "off" ? "on" : "off" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
