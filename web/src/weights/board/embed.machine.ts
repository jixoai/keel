// Board embeddable view state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// KeelHarnessBoardView's bootstrap gate: no-transport / loading / error+retry
// / ready(face queue|task) / task-missing. The host-injected transport is the
// only gate; a missing read never silently falls back to a host origin.
import type { WeightEffect, WeightMachine } from "../types";

export const BOARD_EMBED_STATES = [
  "no-transport",
  "loading",
  "error",
  "ready-queue",
  "ready-task",
  "task-missing",
] as const;
export type BoardEmbedState = (typeof BOARD_EMBED_STATES)[number];

export type BoardTransportPhase = "idle" | "loading" | "ready" | "error" | "unsupported";

export interface BoardEmbedFacts {
  readonly phase: BoardTransportPhase;
  readonly face: "queue" | "task";
  readonly taskId: string;
  readonly hasTransport: boolean;
}

export function boardEmbedStateOf(facts: BoardEmbedFacts): BoardEmbedState {
  if (!facts.hasTransport) return "no-transport";
  if (facts.phase === "loading") return "loading";
  if (facts.phase === "error") return "error";
  if (facts.phase !== "ready") return "no-transport";
  if (facts.face === "task") {
    return facts.taskId.trim() ? "ready-task" : "task-missing";
  }
  return "ready-queue";
}

export type BoardEmbedEvent =
  | { readonly type: "facts"; readonly facts: BoardEmbedFacts }
  | { readonly type: "retry" }
  | { readonly type: "open-task"; readonly taskId: string }
  | { readonly type: "back" };

export const machine: WeightMachine<BoardEmbedState, BoardEmbedEvent> = {
  id: "board.embed",
  initial: "no-transport",
  states: BOARD_EMBED_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: boardEmbedStateOf(event.facts) };
      case "retry":
        if (state !== "error") return { state, error: "not-failed" };
        return { state: "loading", effects: [{ type: "retry" }] };
      case "open-task":
        if (state !== "ready-queue" && state !== "ready-task") return { state, error: "not-ready" };
        if (!event.taskId.trim()) return { state, error: "empty-task-id" };
        return { state: "ready-task", effects: [{ type: "open-task", detail: event.taskId }] };
      case "back":
        if (state !== "ready-task") return { state, error: "not-in-task" };
        return { state: "ready-queue", effects: [{ type: "back" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
