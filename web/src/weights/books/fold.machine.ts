// Books disclosure fold machine (issue #717 cleanup): an expandable group
// (permission-group domain fold) is collapsed or expanded; the open face is
// this machine state.
import type { WeightMachine, WeightStep } from "../types";

export const FOLD_STATES = ["collapsed", "expanded"] as const;
export type FoldState = (typeof FOLD_STATES)[number];

export type FoldEvent =
  | { readonly type: "facts"; readonly open: boolean }
  | { readonly type: "set"; readonly open: boolean }
  | { readonly type: "toggle" };

export const machine: WeightMachine<FoldState, FoldEvent> = {
  id: "books.fold",
  initial: "collapsed",
  states: FOLD_STATES,
  transition(state, event): WeightStep<FoldState> {
    switch (event.type) {
      case "facts":
      case "set":
        return { state: event.open ? "expanded" : "collapsed" };
      case "toggle":
        return { state: state === "expanded" ? "collapsed" : "expanded" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
