// Pure state machine for the Fold Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type FoldState = 'collapsed' | 'expanded';

export type FoldEvent = { readonly type: "facts";  } | { readonly type: "toggle" } | { readonly type: "set"; readonly open: boolean };

export const machine: WeightMachine<FoldState, FoldEvent> = {
  id: "workspace-chat.fold",
  initial: "collapsed",
  states: ['collapsed', 'expanded'],
  transition(state, event) {
    if (event.type === "toggle") return { state: state === "expanded" ? "collapsed" : "expanded" };
    if (event.type === "set") return { state: event.open ? "expanded" : "collapsed" };
    return { state, error: "unknown-event" };
  },
};
