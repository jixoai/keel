// Run inspector tab machine (issue #717, Keel-Weight cleanup): the run
// inspector's three views are machine states.
import type { WeightMachine, WeightStep } from "../types";

export const INSPECTOR_TAB_STATES = ["summary", "tools", "permissions"] as const;
export type InspectorTabState = (typeof INSPECTOR_TAB_STATES)[number];

export type InspectorTabEvent =
  | { readonly type: "select"; readonly value: InspectorTabState }
  | { readonly type: "reset" };

export const machine: WeightMachine<InspectorTabState, InspectorTabEvent> = {
  id: "books.inspector-tab",
  initial: "summary",
  states: INSPECTOR_TAB_STATES,
  transition(state, event): WeightStep<InspectorTabState> {
    switch (event.type) {
      case "select":
        if (!(INSPECTOR_TAB_STATES as readonly string[]).includes(event.value)) return { state, error: "invalid-selection" };
        return { state: event.value };
      case "reset":
        return { state: "summary" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
