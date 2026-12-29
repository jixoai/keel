// Board new-task sheet state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The sheet's face: closed / open (idle) / invalid (channel or text missing) /
// submitting / error (create rejected) / no-channel (no selectable channel).
import type { WeightEffect, WeightMachine } from "../types";

export const BOARD_NEW_TASK_STATES = [
  "closed",
  "open",
  "invalid",
  "submitting",
  "error",
  "no-channel",
  "channel-missing",
  "label-invalid",
] as const;
export type BoardNewTaskState = (typeof BOARD_NEW_TASK_STATES)[number];

export interface BoardNewTaskFacts {
  readonly open: boolean;
  readonly channel: string;
  readonly text: string;
  readonly labelKey: string;
  readonly selectableChannels: number;
  readonly channelSelectable: boolean;
  readonly inFlight: boolean;
  readonly error: boolean;
  readonly claim: boolean;
}

export function boardNewTaskStateOf(facts: BoardNewTaskFacts): BoardNewTaskState {
  if (!facts.open) return "closed";
  if (facts.inFlight) return "submitting";
  if (facts.error) return "error";
  if (facts.selectableChannels === 0) return "no-channel";
  if (facts.labelKey.trim().startsWith("board.")) return "label-invalid";
  if (!facts.channelSelectable || !facts.channel.trim()) return "channel-missing";
  if (!facts.text.trim()) return "invalid";
  return "open";
}

export type BoardNewTaskEvent =
  | { readonly type: "facts"; readonly facts: BoardNewTaskFacts }
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "submit" }
  | { readonly type: "created" };

export const machine: WeightMachine<BoardNewTaskState, BoardNewTaskEvent> = {
  id: "board.new-task",
  initial: "closed",
  states: BOARD_NEW_TASK_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: boardNewTaskStateOf(event.facts) };
      case "open":
        if (state !== "closed") return { state, error: "already-open" };
        return { state: "open" };
      case "close":
        if (state === "closed") return { state, error: "already-closed" };
        if (state === "submitting") return { state, error: "busy" };
        return { state: "closed" };
      case "submit":
        if (state === "open" || state === "error") return { state: "submitting", effects: [{ type: "submit" }] };
        if (state === "submitting") return { state, error: "already-submitting" };
        return { state, error: state === "closed" ? "closed" : "invalid-form" };
      case "created":
        if (state !== "submitting") return { state, error: "not-submitting" };
        return { state: "closed", effects: [{ type: "created" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
