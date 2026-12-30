// Books overlay sheet visibility machine (issue #717, Keel-Weight cleanup).
// Pure module (`import type` only): dialog/sheet overlays have a two-state
// visibility machine owned by a controller, never a bare module signal.
import type { WeightMachine, WeightStep } from "../types";

export const SHEET_STATES = ["closed", "open"] as const;
export type SheetState = (typeof SHEET_STATES)[number];

export type SheetEvent =
  | { readonly type: "facts"; readonly open: boolean }
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "toggle" };

export const machine: WeightMachine<SheetState, SheetEvent> = {
  id: "books.sheet",
  initial: "closed",
  states: SHEET_STATES,
  transition(state, event): WeightStep<SheetState> {
    switch (event.type) {
      case "facts":
        return { state: event.open ? "open" : "closed" };
      case "open":
        if (state === "open") return { state, error: "already-open" };
        return { state: "open" };
      case "close":
        if (state === "closed") return { state, error: "already-closed" };
        return { state: "closed" };
      case "toggle":
        return { state: state === "open" ? "closed" : "open" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
