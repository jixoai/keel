// Books async action machine (issue #717, Keel-Weight cleanup).
// Pure module (`import type` only): a toolbar/editor action's idle/busy/error
// faces are machine states; the port runs the async work.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const ACTION_STATES = ["idle", "busy", "error"] as const;
export type ActionState = (typeof ACTION_STATES)[number];

export type ActionEvent =
  | { readonly type: "facts"; readonly busy: boolean; readonly error: boolean }
  | { readonly type: "begin" }
  | { readonly type: "succeed" }
  | { readonly type: "fail" }
  | { readonly type: "reject" }
  | { readonly type: "reset" };

export type ActionEffect = "run-action";

const accepted = (state: ActionState, effects?: readonly WeightEffect<ActionEffect>[]): WeightStep<ActionState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: ActionState, error: string): WeightStep<ActionState> => ({ state, error });

export function actionStateOf(busy: boolean, error: boolean): ActionState {
  if (busy) return "busy";
  return error ? "error" : "idle";
}

export const machine: WeightMachine<ActionState, ActionEvent> = {
  id: "books.action",
  initial: "idle",
  states: ACTION_STATES,
  transition(state, event): WeightStep<ActionState> {
    switch (event.type) {
      case "facts":
        return accepted(actionStateOf(event.busy, event.error));
      case "begin":
        if (state === "busy") return rejected(state, "busy");
        return accepted("busy", [{ type: "run-action" }]);
      case "succeed":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("idle");
      case "fail":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("error");
      case "reject":
        if (state === "busy") return rejected(state, "busy");
        return accepted("error");
      case "reset":
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
