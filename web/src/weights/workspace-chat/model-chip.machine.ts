// Pure state machine for the ModelChip Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ModelChipEffect = "open-picker";

export type ModelChipState = 'tenant-default' | 'session-selection';

export type ModelChipEvent = { readonly type: "facts"; readonly hasSessionSelection: boolean } | { readonly type: "press" };

export const machine: WeightMachine<ModelChipState, ModelChipEvent> = {
  id: "workspace-chat.model-chip",
  initial: "tenant-default",
  states: ['tenant-default', 'session-selection'],
  transition(state, event) {
    if (event.type === "facts") return { state: event.hasSessionSelection ? "session-selection" : "tenant-default" };
    if (event.type === "press") return { state, effects: [{ type: "open-picker" }] };
    return { state, error: "unknown-event" };
  },
};
