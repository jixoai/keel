// Settings navigation tree expand/collapse face machine (issue #717 cleanup).
// Pure module (`import type` only): the tree's expanded set is on when at least
// one group is open, off when all are collapsed; the group list is payload.
import type { WeightMachine, WeightStep } from "../types";

export const NAV_EXPANDED_STATES = ["collapsed", "expanded"] as const;
export type NavExpandedState = (typeof NAV_EXPANDED_STATES)[number];

export type NavExpandedEvent =
  | { readonly type: "facts"; readonly count: number }
  | { readonly type: "set"; readonly count: number }
  | { readonly type: "toggle" };

export const machine: WeightMachine<NavExpandedState, NavExpandedEvent> = {
  id: "settings.nav-expanded",
  initial: "expanded",
  states: NAV_EXPANDED_STATES,
  transition(state, event): WeightStep<NavExpandedState> {
    switch (event.type) {
      case "facts":
      case "set":
        return { state: event.count > 0 ? "expanded" : "collapsed" };
      case "toggle":
        return { state: state === "expanded" ? "collapsed" : "expanded" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
