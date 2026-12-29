// SettingsAppearanceMachine — the 外观 card's colour preference (issue #717).
// Pure: `import type` only. States are the preference values; selecting emits
// a persist effect through the injected port.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type AppearanceState = "system" | "light" | "dark";

export interface AppearanceFacts {
  readonly preference: AppearanceState;
}

export type AppearanceEvent =
  | { readonly type: "select"; readonly preference: AppearanceState }
  | { readonly type: "facts"; readonly preference: AppearanceState };

export type AppearanceEffect = "apply-appearance";

const accepted = (state: AppearanceState, effects?: readonly WeightEffect<AppearanceEffect>[]): WeightStep<AppearanceState> =>
  effects ? { state, effects } : { state };

/** Derive the appearance state from the stored preference. */
export function resolveAppearanceState(facts: AppearanceFacts): AppearanceState {
  return facts.preference;
}

export const machine: WeightMachine<AppearanceState, AppearanceEvent> = {
  id: "settings.appearance",
  initial: "system",
  states: ["system", "light", "dark"],
  transition(state, event) {
    if (event.type === "facts") return accepted(resolveAppearanceState(event));
    if (event.type === "select") {
      if (event.preference === state) return accepted(state);
      return accepted(event.preference, [{ type: "apply-appearance", detail: event.preference }]);
    }
    return { state, error: "unknown-event" };
  },
};
