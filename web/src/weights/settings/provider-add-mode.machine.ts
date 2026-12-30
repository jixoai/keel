// Settings add-provider step modifier selection machine (issue #717 cleanup).
// Pure module (`import type` only): the picker step's mode (preset/custom/
// copy/import) is the machine's state; the browse step's form is payload.
import type { WeightMachine, WeightStep } from "../types";

export const PROVIDER_ADD_MODE_STATES = ["preset", "custom", "copy", "import"] as const;
export type ProviderAddModeState = (typeof PROVIDER_ADD_MODE_STATES)[number];

export type ProviderAddModeEvent =
  | { readonly type: "select"; readonly value: ProviderAddModeState }
  | { readonly type: "reset" };

export const machine: WeightMachine<ProviderAddModeState, ProviderAddModeEvent> = {
  id: "settings.provider-add-mode",
  initial: "preset",
  states: PROVIDER_ADD_MODE_STATES,
  transition(state, event): WeightStep<ProviderAddModeState> {
    switch (event.type) {
      case "select":
        return { state: (PROVIDER_ADD_MODE_STATES as readonly string[]).includes(event.value) ? event.value : state };
      case "reset":
        return { state: "preset" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
