// Board sync view state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The sync panel's face: permission (board.manage missing), loading, error,
// disabled (tenant sync off), empty (no entries), ready (entries/status), plus
// the stale banner when a cached read is shown after a refresh failure and the
// tenant switch's busy/error faces (issue #197).
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_SYNC_STATES = [
  "permission",
  "loading",
  "error",
  "disabled",
  "empty",
  "ready",
  "stale",
  "switch-busy",
  "switch-error",
] as const;
export type BoardSyncState = (typeof BOARD_SYNC_STATES)[number];

export type BoardSectionPhase = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardSyncFacts {
  readonly canManage: boolean;
  readonly phase: BoardSectionPhase;
  readonly hasData: boolean;
  readonly entryCount: number;
  readonly statusKeyCount: number;
  readonly stale: boolean;
  readonly switchBusy: boolean;
  readonly switchError: boolean;
}

/** Derive the sync panel's visible state. The permission gate is first; the
 * switch's own busy/error faces are over the ready/stale data face. */
export function boardSyncStateOf(facts: BoardSyncFacts): BoardSyncState {
  if (!facts.canManage) return "permission";
  if (facts.phase === "permission" && !facts.hasData) return "permission";
  if (facts.phase === "loading" && !facts.hasData) return "loading";
  if (facts.phase === "error" && !facts.hasData) return "error";
  if (facts.phase === "disabled" && !facts.hasData) return "disabled";
  if (!facts.hasData) return "loading";
  if (facts.phase === "empty" || (facts.entryCount === 0 && facts.statusKeyCount === 0)) return "empty";
  if (facts.switchBusy) return "switch-busy";
  if (facts.switchError) return "switch-error";
  if (facts.stale) return "stale";
  return "ready";
}

export type BoardSyncEvent =
  | { readonly type: "facts"; readonly facts: BoardSyncFacts }
  | { readonly type: "retry" }
  | { readonly type: "toggle-switch"; readonly enabled: boolean }
  | { readonly type: "open-inbox" }
  | { readonly type: "retry-dead" }
  | { readonly type: "retry-outbox" }
  | { readonly type: "retry-inbox" };

export type BoardSyncEffectType = "retry" | "toggle-switch" | "open-inbox" | "retry-dead" | "retry-outbox" | "retry-inbox";

const accepted = (state: BoardSyncState, effects?: readonly WeightEffect<BoardSyncEffectType>[]): WeightStep<BoardSyncState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardSyncState, error: string): WeightStep<BoardSyncState> => ({ state, error });

const DATA_STATES = new Set<BoardSyncState>(["ready", "stale", "switch-busy", "switch-error", "empty"]);

export const machine: WeightMachine<BoardSyncState, BoardSyncEvent> = {
  id: "board.sync",
  initial: "loading",
  states: BOARD_SYNC_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardSyncStateOf(event.facts));
      case "retry":
        if (state !== "error" && state !== "stale") return rejected(state, "not-failed");
        return accepted(state, [{ type: "retry" }]);
      case "toggle-switch":
        if (state === "permission") return rejected(state, "permission");
        if (state === "switch-busy") return rejected(state, "busy");
        return accepted(state, [{ type: "toggle-switch", detail: event.enabled ? "enable" : "disable" }]);
      case "open-inbox":
        if (!DATA_STATES.has(state)) return rejected(state, "no-data");
        return accepted(state, [{ type: "open-inbox" }]);
      case "retry-dead":
        if (!DATA_STATES.has(state)) return rejected(state, "no-data");
        return accepted(state, [{ type: "retry-dead" }]);
      case "retry-outbox":
        if (!DATA_STATES.has(state)) return rejected(state, "no-data");
        return accepted(state, [{ type: "retry-outbox" }]);
      case "retry-inbox":
        if (!DATA_STATES.has(state)) return rejected(state, "no-data");
        return accepted(state, [{ type: "retry-inbox" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
