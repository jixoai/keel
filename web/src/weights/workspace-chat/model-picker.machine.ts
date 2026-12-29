// Pure state machine for the ModelPicker Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ModelPickerEffect = "load-registry" | "select" | "confirm-switch" | "cancel-switch" | "reset";

export type ModelPickerState = 'closed' | 'open' | 'loading' | 'empty' | 'error' | 'surface-confirm' | 'switching';

export type ModelPickerEvent = { readonly type: "facts"; readonly open: boolean, readonly switching: boolean, readonly pendingConfirm: boolean, readonly registryLoaded: boolean, readonly registryError: string, readonly selectableCount: number } | { readonly type: "open" } | { readonly type: "close" } | { readonly type: "select"; readonly modelId: string; readonly providerId: string } | { readonly type: "confirm-switch" } | { readonly type: "cancel-switch" } | { readonly type: "reset" };

export const machine: WeightMachine<ModelPickerState, ModelPickerEvent> = {
  id: "workspace-chat.model-picker",
  initial: "closed",
  states: ['closed', 'open', 'loading', 'empty', 'error', 'surface-confirm', 'switching'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (!event.open) return { state: "closed" };
        if (event.switching) return { state: "switching" };
        if (event.pendingConfirm) return { state: "surface-confirm" };
        if (event.registryError && event.selectableCount === 0) return { state: "error" };
        if (!event.registryLoaded && !event.registryError) return { state: "loading" };
        if (event.registryLoaded && event.selectableCount === 0) return { state: "empty" };
        return { state: "open" };
      case "open":
        return { state: "open", effects: [{ type: "load-registry" }] };
      case "close":
        return { state: "closed" };
      case "select":
        if (state === "closed" || state === "loading" || state === "empty" || state === "error" || state === "switching") return { state, error: "not-selectable" };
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
