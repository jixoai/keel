// SettingsGeneralMachine — the 通用 reading preference (逐字预览) (issue #717).
// Pure: `import type` only.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type GeneralState = "off" | "on";

export interface GeneralFacts {
  readonly enabled: boolean;
}

export type GeneralEvent =
  | { readonly type: "toggle"; readonly enabled: boolean }
  | { readonly type: "facts"; readonly enabled: boolean };

export type GeneralEffect = "set-partials";

const accepted = (state: GeneralState, effects?: readonly WeightEffect<GeneralEffect>[]): WeightStep<GeneralState> =>
  effects ? { state, effects } : { state };

/** Derive the reading-preference state from the store's boolean. */
export function resolveGeneralState(facts: GeneralFacts): GeneralState {
  return facts.enabled ? "on" : "off";
}

export const machine: WeightMachine<GeneralState, GeneralEvent> = {
  id: "settings.general",
  initial: "on",
  states: ["off", "on"],
  transition(state, event) {
    if (event.type === "facts") return accepted(resolveGeneralState(event));
    if (event.type === "toggle") {
      const next: GeneralState = event.enabled ? "on" : "off";
      if (next === state) return accepted(state);
      return accepted(next, [{ type: "set-partials", detail: next }]);
    }
    return { state, error: "unknown-event" };
  },
};
