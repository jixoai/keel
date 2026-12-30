// Settings disclosure fold machine (issue #717 cleanup).
// Pure module (`import type` only): a Collapsible disclosure's collapsed /
// expanded face is a machine state, never a bare signal.
import type { WeightMachine, WeightStep } from "../types";

export const SETTINGS_FOLD_STATES = ["collapsed", "expanded"] as const;
export type SettingsFoldState = (typeof SETTINGS_FOLD_STATES)[number];

export type SettingsFoldEvent =
  | { readonly type: "facts"; readonly open: boolean }
  | { readonly type: "set"; readonly open: boolean }
  | { readonly type: "toggle" };

export const machine: WeightMachine<SettingsFoldState, SettingsFoldEvent> = {
  id: "settings.fold",
  initial: "collapsed",
  states: SETTINGS_FOLD_STATES,
  transition(state, event): WeightStep<SettingsFoldState> {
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
