// Settings settings.provider-add-step selection machine (issue #717 cleanup).
// Pure module (`import type` only).
import type { WeightMachine, WeightStep } from "../types";

export const PROVIDER_ADD_STEP_STATES = ["browse", "endpoint", "credential", "discover", "models", "import", "success"] as const;
export type ProviderAddStepState = (typeof PROVIDER_ADD_STEP_STATES)[number];

export type ProviderAddStepEvent =
  | { readonly type: "select"; readonly value: ProviderAddStepState }
  | { readonly type: "reset" };

export const machine: WeightMachine<ProviderAddStepState, ProviderAddStepEvent> = {
  id: "settings.provider-add-step",
  initial: "browse",
  states: PROVIDER_ADD_STEP_STATES,
  transition(state, event): WeightStep<ProviderAddStepState> {
    switch (event.type) {
      case "select":
        return { state: (PROVIDER_ADD_STEP_STATES as readonly string[]).includes(event.value) ? event.value : state };
      case "reset":
        return { state: "browse" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
