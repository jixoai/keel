// Pure state machine for the ModelPicker Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ModelPickerState = "closed" | "open" | "loading" | "empty" | "error" | "surface-confirm" | "switching";

export interface ModelPickerFacts {
  readonly open: boolean;
  readonly switching: boolean;
  readonly pendingConfirm: boolean;
  readonly registryLoaded: boolean;
  readonly registryError: string;
  readonly selectableCount: number;
}

export type ModelPickerEvent =
  | { readonly type: "facts"; readonly facts: ModelPickerFacts }
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "select"; readonly modelId: string; readonly providerId: string }
  | { readonly type: "confirm-switch" }
  | { readonly type: "cancel-switch" }
  | { readonly type: "reset" };

export type ModelPickerEffectType = "load-registry" | "select" | "confirm-switch" | "cancel-switch" | "reset";

export function modelPickerStateOf(facts: ModelPickerFacts): ModelPickerState {
  if (!facts.open) return "closed";
  if (facts.switching) return "switching";
  if (facts.pendingConfirm) return "surface-confirm";
  if (facts.registryError && facts.selectableCount === 0) return "error";
  if (!facts.registryLoaded && !facts.registryError) return "loading";
  if (facts.registryLoaded && facts.selectableCount === 0) return "empty";
  return "open";
}

export const machine: WeightMachine<ModelPickerState, ModelPickerEvent> = {
  id: "workspace-chat.model-picker",
  initial: "closed",
  states: ["closed", "open", "loading", "empty", "error", "surface-confirm", "switching"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: modelPickerStateOf(event.facts) };
      case "open":
        return { state: "open", effects: [{ type: "load-registry" }] };
      case "close":
        return { state: "closed" };
      case "select":
        if (state === "closed" || state === "loading" || state === "empty" || state === "error" || state === "switching") {
          return { state, error: "not-selectable" };
        }
        return { state, effects: [{ type: "select", detail: `${event.providerId}/${event.modelId}` }] };
      case "confirm-switch":
        if (state !== "surface-confirm") return { state, error: "no-pending-switch" };
        return { state: "switching", effects: [{ type: "confirm-switch" }] };
      case "cancel-switch":
        if (state !== "surface-confirm") return { state, error: "no-pending-switch" };
        return { state: "open", effects: [{ type: "cancel-switch" }] };
      case "reset":
        if (state === "closed") return { state, error: "closed" };
        return { state, effects: [{ type: "reset" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
