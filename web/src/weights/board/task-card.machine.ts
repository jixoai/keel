// Board task card state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The card's face is the task's effective state plus the lease/claim and
// moves-contract facts:
//   waiting / ready / claimed / blocked / completed / failed / canceled
//   claim-lost    claimed by this actor but this tab holds no token
//   lease-lapsed  the claim lease expired (effective ready)
//   archived      read-only archived task
//   moves-missing old board without `moves` (read-only contract)
//   no-actions    writable/readable caller with zero actions
//   stale         the thread refresh failed: write lock on the card
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_TASK_CARD_STATES = [
  "waiting",
  "ready",
  "claimed",
  "blocked",
  "completed",
  "failed",
  "canceled",
  "claim-lost",
  "lease-lapsed",
  "archived",
  "moves-missing",
  "no-actions",
  "stale",
] as const;
export type BoardTaskCardState = (typeof BOARD_TASK_CARD_STATES)[number];

export interface BoardTaskCardFacts {
  /** The server task state (effective state after lease expiry). */
  readonly taskState: "waiting" | "ready" | "claimed" | "blocked" | "completed" | "failed" | "canceled" | string;
  readonly claimLost: boolean;
  readonly leaseLapsed: boolean;
  readonly archived: boolean;
  readonly movesMissing: boolean;
  readonly stale: boolean;
  readonly canWrite: boolean;
  readonly actionCount: number;
}

/** The card look. Structural facts win over the task state. */
export function boardTaskCardStateOf(facts: BoardTaskCardFacts): BoardTaskCardState {
  if (facts.archived) return "archived";
  if (facts.claimLost) return "claim-lost";
  if (facts.stale) return "stale";
  if (facts.movesMissing) return "moves-missing";
  if (facts.leaseLapsed) return "lease-lapsed";
  const state = facts.taskState;
  if (state === "waiting" || state === "ready" || state === "claimed" || state === "blocked" || state === "completed" || state === "failed" || state === "canceled") {
    if (state !== "completed" && state !== "canceled" && facts.actionCount === 0) return "no-actions";
    return state;
  }
  return "waiting";
}

export type BoardTaskCardEvent =
  | { readonly type: "facts"; readonly facts: BoardTaskCardFacts }
  | { readonly type: "move"; readonly move: string }
  | { readonly type: "copy-link" };

export type BoardTaskCardEffectType = "move" | "copy-link";

const accepted = (state: BoardTaskCardState, effects?: readonly WeightEffect<BoardTaskCardEffectType>[]): WeightStep<BoardTaskCardState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardTaskCardState, error: string): WeightStep<BoardTaskCardState> => ({ state, error });

const WRITE_MOVES = new Set(["claim", "renew", "release", "complete", "fail", "block", "unblock", "reopen", "assign", "needs", "cancel"]);

export const machine: WeightMachine<BoardTaskCardState, BoardTaskCardEvent> = {
  id: "board.task-card",
  initial: "waiting",
  states: BOARD_TASK_CARD_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardTaskCardStateOf(event.facts));
      case "move":
        if (!WRITE_MOVES.has(event.move)) return rejected(state, "unknown-move");
        if (state === "archived") return rejected(state, "archived");
        if (state === "stale") return rejected(state, "stale-lock");
        if (state === "claim-lost") return rejected(state, "claim-lost");
        if (state === "moves-missing" || state === "no-actions") return rejected(state, "no-actions");
        if (state === "completed" || state === "canceled") return rejected(state, "terminal");
        return accepted(state, [{ type: "move", detail: event.move }]);
      case "copy-link":
        return accepted(state, [{ type: "copy-link" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
