// Work mode tabs — Bots / Projects / Sessions (#717, Keel-Weight).
// Pure state machine: the active work projection, one state per tab.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const WORK_MODE_STATES = ["bots", "projects", "sessions"] as const;
export type WorkModeState = (typeof WORK_MODE_STATES)[number];

export type WorkModeEvent =
  | { readonly type: "select"; readonly mode: WorkModeState }
  | { readonly type: "sync"; readonly mode: WorkModeState }
  | { readonly type: "roster-entry" };

export type WorkModeEffectType = "persist-mode" | "ensure-data" | "clear-selection" | "open-roster";

const isMode = (value: string): value is WorkModeState => value === "bots" || value === "projects" || value === "sessions";

const accepted = (state: WorkModeState, effects?: readonly WeightEffect<WorkModeEffectType>[]): WeightStep<WorkModeState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: WorkModeState, error: string): WeightStep<WorkModeState> => ({ state, error });

export const machine: WeightMachine<WorkModeState, WorkModeEvent> = {
  id: "workspace-nav.work-mode",
  initial: "bots",
  states: WORK_MODE_STATES,
  transition(state, event) {
    switch (event.type) {
      case "select":
        if (!isMode(event.mode)) return rejected(state, "unknown-mode");
        if (event.mode === state) return accepted(state);
        return accepted(event.mode, [
          { type: "persist-mode", detail: event.mode },
          { type: "clear-selection" },
          { type: "ensure-data", detail: event.mode },
        ]);
      case "sync":
        if (!isMode(event.mode)) return rejected(state, "unknown-mode");
        if (event.mode === state) return accepted(state);
        return accepted(event.mode);
      case "roster-entry":
        return accepted("bots", [{ type: "open-roster" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
