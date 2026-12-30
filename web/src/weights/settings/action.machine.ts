// Settings async action machine (issue #717 cleanup).
// Pure module (`import type` only): an in-flight action's idle/busy face is a
// machine state; the async work and its error face belong to the owning flow
// (a notice/error machine state or the section machine), never to a dead branch
// in this machine.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const SETTINGS_ACTION_STATES = ["idle", "busy"] as const;
export type SettingsActionState = (typeof SETTINGS_ACTION_STATES)[number];

export type SettingsActionEvent =
  | { readonly type: "begin" }
  | { readonly type: "succeed" }
  | { readonly type: "reset" };

export type SettingsActionEffect = "run-action";

const accepted = (state: SettingsActionState, effects?: readonly WeightEffect<SettingsActionEffect>[]): WeightStep<SettingsActionState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: SettingsActionState, error: string): WeightStep<SettingsActionState> => ({ state, error });

export const machine: WeightMachine<SettingsActionState, SettingsActionEvent> = {
  id: "settings.action",
  initial: "idle",
  states: SETTINGS_ACTION_STATES,
  transition(state, event): WeightStep<SettingsActionState> {
    switch (event.type) {
      case "begin":
        if (state === "busy") return rejected(state, "busy");
        return accepted("busy", [{ type: "run-action" }]);
      case "succeed":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("idle");
      case "reset":
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
