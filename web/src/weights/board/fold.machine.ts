// Board fold/collapse state machine (issue #717, Keel-Weight).
// Pure module (`import type` only): the task card's raw-error disclosure
// (Collapsible) is a fold, not a parallel flag.
import type { WeightMachine } from "../types";

export const BOARD_FOLD_STATES = ["collapsed", "expanded"] as const;
export type BoardFoldState = (typeof BOARD_FOLD_STATES)[number];

export type BoardFoldEvent = { readonly type: "toggle" } | { readonly type: "set"; readonly open: boolean };

export const machine: WeightMachine<BoardFoldState, BoardFoldEvent> = {
  id: "board.fold",
  initial: "collapsed",
  states: BOARD_FOLD_STATES,
  transition(state, event) {
    if (event.type === "set") return { state: event.open ? "expanded" : "collapsed" };
    if (event.type === "toggle") return { state: state === "expanded" ? "collapsed" : "expanded" };
    return { state, error: "unknown-event" };
  },
};
