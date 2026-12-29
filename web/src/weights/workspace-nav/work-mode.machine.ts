// Work mode tabs — Bots / Projects / Sessions (#717, Keel-Weight).
// Pure state machine: the active work projection, one state per tab.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const WORK_MODE_STATES = ["bots", "projects", "sessions"] as const;
export type WorkModeState = (typeof WORK_MODE_STATES)[number];

export interface WorkModeFacts {
  readonly mode: string;
}

/** Derive the active tab from facts: an unknown persisted mode falls back to
 * the stable default (bots), the same rule the store's preference restore uses. */
export function workModeStateOf(facts: WorkModeFacts): WorkModeState {
  return isMode(facts.mode) ? facts.mode : "bots";
}

export type WorkModeEvent =
  | { readonly type: "facts"; readonly facts: WorkModeFacts }
  | { readonly type: "select"; readonly mode: WorkModeState };

export type WorkModeEffectType = "persist-mode" | "ensure-data" | "clear-selection";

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
      case "facts":
        return accepted(workModeStateOf(event.facts));
      case "select":
        if (!isMode(event.mode)) return rejected(state, "unknown-mode");
        if (event.mode === state) return accepted(state);
        return accepted(event.mode, [
          { type: "persist-mode", detail: event.mode },
          { type: "clear-selection" },
          { type: "ensure-data", detail: event.mode },
        ]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
