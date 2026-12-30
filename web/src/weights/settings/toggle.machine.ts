// Settings disclosure/flag toggle machine (issue #717 cleanup).
// Pure module (`import type` only): a two-state switch face (dirty flag, inline
// toggle, probe-failed flag) is a machine state, never a bare signal.
import type { WeightMachine, WeightStep } from "../types";

export const SETTINGS_TOGGLE_STATES = ["off", "on"] as const;
export type SettingsToggleState = (typeof SETTINGS_TOGGLE_STATES)[number];

export type SettingsToggleEvent =
  | { readonly type: "facts"; readonly value: boolean }
  | { readonly type: "set"; readonly value: boolean }
  | { readonly type: "toggle" };

export const machine: WeightMachine<SettingsToggleState, SettingsToggleEvent> = {
  id: "settings.toggle",
  initial: "off",
  states: SETTINGS_TOGGLE_STATES,
  transition(state, event): WeightStep<SettingsToggleState> {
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
