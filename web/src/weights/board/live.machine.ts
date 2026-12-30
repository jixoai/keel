// Board live connection + header status machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The header's Live badge, last-event line and connection notice are one
// machine over the board's SSE state. A blank queue read failure is its own
// `disconnected` face: the Live badge, last-event line and error body must
// agree.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_LIVE_STATES = [
  "connecting",
  "live",
  "reconnecting",
  "offline",
  "disconnected",
  "closed",
] as const;
export type BoardLiveState = (typeof BOARD_LIVE_STATES)[number];

export type BoardLiveStatus = "connecting" | "live" | "reconnecting" | "offline" | "closed";

export interface BoardLiveFacts {
  readonly status: BoardLiveStatus;
  readonly blankQueueError: boolean;
}

export function boardLiveStateOf(facts: BoardLiveFacts): BoardLiveState {
  if (facts.blankQueueError) return "disconnected";
  return facts.status;
}

export type BoardLiveEvent =
  | { readonly type: "facts"; readonly facts: BoardLiveFacts }
  | { readonly type: "reconnect" };

export type BoardLiveEffectType = "reconnect";

const accepted = (state: BoardLiveState, effects?: readonly WeightEffect<BoardLiveEffectType>[]): WeightStep<BoardLiveState> =>
  effects && effects.length > 0 ? { state, effects } : { state };
const rejected = (state: BoardLiveState, error: string): WeightStep<BoardLiveState> => ({ state, error });

export const machine: WeightMachine<BoardLiveState, BoardLiveEvent> = {
  id: "board.live",
  initial: "connecting",
  states: BOARD_LIVE_STATES,
  transition(state, event) {
    if (event.type === "facts") return accepted(boardLiveStateOf(event.facts));
    if (event.type === "reconnect") {
      if (state === "live" || state === "connecting") return rejected(state, "already-connected");
      return accepted("connecting", [{ type: "reconnect" }]);
    }
    return rejected(state, "unknown-event");
  },
};
