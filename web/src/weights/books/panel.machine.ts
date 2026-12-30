// PanelMachine — an overlay panel's open/closed face (#717 misc lane).
// One controller instance per overlay (notification panel, sound dialog,
// sandbox grant sheets, application palette); the payload/target is a
// controller input next to the state, never a parallel open flag.
import type { WeightMachine, WeightStep } from "../types";

export const PANEL_STATES = ["closed", "open"] as const;
export type PanelState = (typeof PANEL_STATES)[number];

export type PanelEvent =
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "facts"; readonly open: boolean };

export const machine: WeightMachine<PanelState, PanelEvent> = {
  id: "books.panel",
  initial: "closed",
  states: PANEL_STATES,
  transition(state, event): WeightStep<PanelState> {
    switch (event.type) {
      case "open":
        if (state === "open") return { state, error: "already-open" };
        return { state: "open" };
      case "close":
        if (state === "closed") return { state, error: "already-closed" };
        return { state: "closed" };
      case "facts":
        return { state: event.open ? "open" : "closed" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
