// Pure state machine for the ModelChip Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ModelChipState = "tenant-default" | "session-selection";

export interface ModelChipFacts { readonly hasSessionSelection: boolean; }

export type ModelChipEvent = { readonly type: "facts"; readonly facts: ModelChipFacts } | { readonly type: "press" };

export type ModelChipEffectType = "open-picker";

export function modelChipStateOf(facts: ModelChipFacts): ModelChipState {
  return facts.hasSessionSelection ? "session-selection" : "tenant-default";
}

export const machine: WeightMachine<ModelChipState, ModelChipEvent> = {
  id: "workspace-chat.model-chip",
  initial: "tenant-default",
  states: ["tenant-default", "session-selection"],
  transition(state, event) {
    if (event.type === "press") return { state, effects: [{ type: "open-picker" }] };
    if (event.type === "facts") return { state: modelChipStateOf(event.facts) };
    return { state, error: "unknown-event" };
  },
};
