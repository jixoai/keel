// Board task page (thread) state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The task page's visible faces: loading (first read), error (first read
// failed, retry), stale (cached root rendered while refresh failed), ready
// (root present), plus the layout face (single / two-pane / compact).
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_TASK_STATES = [
  "loading",
  "error",
  "stale",
  "ready",
  "ready-two-pane",
  "ready-compact",
] as const;
export type BoardTaskState = (typeof BOARD_TASK_STATES)[number];

export type BoardThreadPhase = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardTaskFacts {
  readonly phase: BoardThreadPhase;
  readonly hasRoot: boolean;
  readonly stale: boolean;
  readonly mobile: boolean;
  readonly twoPane: boolean;
}

/** Derive the task page's state. Loading/error only before the first root:
 * a cached root renders immediately and the refresh paints over it. */
export function boardTaskStateOf(facts: BoardTaskFacts): BoardTaskState {
  if (!facts.hasRoot) {
    return facts.phase === "error" ? "error" : "loading";
  }
  if (facts.stale) return "stale";
  return facts.mobile ? "ready-compact" : facts.twoPane ? "ready-two-pane" : "ready";
}

export type BoardTaskEvent =
  | { readonly type: "facts"; readonly facts: BoardTaskFacts }
  | { readonly type: "back" }
  | { readonly type: "open-task"; readonly taskId: string }
  | { readonly type: "retry" };

export type BoardTaskEffectType = "back" | "open-task" | "retry";

const accepted = (state: BoardTaskState, effects?: readonly WeightEffect<BoardTaskEffectType>[]): WeightStep<BoardTaskState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardTaskState, error: string): WeightStep<BoardTaskState> => ({ state, error });

export const machine: WeightMachine<BoardTaskState, BoardTaskEvent> = {
  id: "board.task",
  initial: "loading",
  states: BOARD_TASK_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardTaskStateOf(event.facts));
      case "back":
        return accepted(state, [{ type: "back" }]);
      case "open-task":
        if (!event.taskId.trim()) return rejected(state, "empty-task-id");
        return accepted(state, [{ type: "open-task", detail: event.taskId }]);
      case "retry":
        if (state !== "error" && state !== "stale") return rejected(state, "not-failed");
        return accepted(state, [{ type: "retry" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
