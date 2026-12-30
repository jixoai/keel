// Settings async action machine (issue #717 cleanup).
// Pure module (`import type` only): an in-flight action's idle/busy/error face
// is a machine state; the port runs the async work.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const SETTINGS_ACTION_STATES = ["idle", "busy", "error"] as const;
export type SettingsActionState = (typeof SETTINGS_ACTION_STATES)[number];

export type SettingsActionEvent =
  | { readonly type: "facts"; readonly busy: boolean; readonly error: boolean }
  | { readonly type: "begin" }
  | { readonly type: "succeed" }
  | { readonly type: "fail" }
  | { readonly type: "reset" };

export type SettingsActionEffect = "run-action";

const accepted = (state: SettingsActionState, effects?: readonly WeightEffect<SettingsActionEffect>[]): WeightStep<SettingsActionState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: SettingsActionState, error: string): WeightStep<SettingsActionState> => ({ state, error });

export function settingsActionStateOf(busy: boolean, error: boolean): SettingsActionState {
  if (busy) return "busy";
  return error ? "error" : "idle";
}

export const machine: WeightMachine<SettingsActionState, SettingsActionEvent> = {
  id: "settings.action",
  initial: "idle",
  states: SETTINGS_ACTION_STATES,
  transition(state, event): WeightStep<SettingsActionState> {
    switch (event.type) {
      case "facts":
        return accepted(settingsActionStateOf(event.busy, event.error));
      case "begin":
        if (state === "busy") return rejected(state, "busy");
        return accepted("busy", [{ type: "run-action" }]);
      case "succeed":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("idle");
      case "fail":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("error");
      case "reset":
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
