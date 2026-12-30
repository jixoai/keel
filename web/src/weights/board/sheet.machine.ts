// Board overlay/sheet visibility state machine (issue #717, Keel-Weight).
// Pure module (`import type` only): overlay sheets (filters, new task, channel
// sheets, automation sheets, sync inbox/confirm, row sheets) have a two-state
// visibility machine owned by a controller, never a bare module signal.
import type { WeightMachine } from "../types";

export const BOARD_SHEET_STATES = ["closed", "open"] as const;
export type BoardSheetState = (typeof BOARD_SHEET_STATES)[number];

export type BoardSheetEvent = { readonly type: "open" } | { readonly type: "close" };

export const machine: WeightMachine<BoardSheetState, BoardSheetEvent> = {
  id: "board.sheet",
  initial: "closed",
  states: BOARD_SHEET_STATES,
  transition(state, event) {
    if (event.type === "open") {
      if (state === "open") return { state, error: "already-open" };
      return { state: "open" };
    }
    if (event.type === "close") {
      if (state === "closed") return { state, error: "already-closed" };
      return { state: "closed" };
    }
    return { state, error: "unknown-event" };
  },
};
