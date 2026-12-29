// Board automation view state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The automation panel's face: permission, loading, error, empty (no watchers
// or schedules), ready (rows), stale, plus the per-row busy and the revoked
// schedule face (creator lost editor permission: stopped, only cancel offered).
// New watcher / new schedule creation sheets are their own records.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_AUTOMATION_STATES = [
  "permission",
  "loading",
  "error",
  "empty",
  "ready",
  "stale",
  "row-busy",
  "schedule-revoked",
  "create-watcher",
  "create-schedule",
  "cancel-confirm",
] as const;
export type BoardAutomationState = (typeof BOARD_AUTOMATION_STATES)[number];

export type BoardSectionPhase2 = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardAutomationFacts {
  readonly canManage: boolean;
  readonly phase: BoardSectionPhase2;
  readonly hasData: boolean;
  readonly watcherCount: number;
  readonly scheduleCount: number;
  readonly stale: boolean;
  readonly busyCount: number;
  /** A selected schedule is revoked (permission lost). */
  readonly revoked: boolean;
  /** The creation sheets / cancel dialog are open. */
  readonly creatingWatcher: boolean;
  readonly creatingSchedule: boolean;
  readonly canceling: boolean;
}

export function boardAutomationStateOf(facts: BoardAutomationFacts): BoardAutomationState {
  if (!facts.canManage) return "permission";
  if (facts.phase === "permission" && !facts.hasData) return "permission";
  if (facts.phase === "loading" && !facts.hasData) return "loading";
  if (facts.phase === "error" && !facts.hasData) return "error";
  if (!facts.hasData) return "loading";
  if (facts.canceling) return "cancel-confirm";
  if (facts.creatingWatcher) return "create-watcher";
  if (facts.creatingSchedule) return "create-schedule";
  if (facts.phase === "empty" || (facts.watcherCount === 0 && facts.scheduleCount === 0)) return "empty";
  if (facts.busyCount > 0) return "row-busy";
  if (facts.revoked) return "schedule-revoked";
  if (facts.stale) return "stale";
  return "ready";
}

export type BoardAutomationEvent =
  | { readonly type: "facts"; readonly facts: BoardAutomationFacts }
  | { readonly type: "retry" }
  | { readonly type: "open-watcher-deliveries"; readonly id: string }
  | { readonly type: "toggle-watcher"; readonly id: string; readonly enabled: boolean }
  | { readonly type: "retry-watcher-dead"; readonly id: string }
  | { readonly type: "toggle-schedule"; readonly id: string; readonly enabled: boolean }
  | { readonly type: "cancel-schedule"; readonly id: string }
  | { readonly type: "open-create-watcher" }
  | { readonly type: "open-create-schedule" }
  | { readonly type: "submit-create-watcher" }
  | { readonly type: "submit-create-schedule" }
  | { readonly type: "confirm-cancel" }
  | { readonly type: "close-sheet" };

export type BoardAutomationEffectType =
  | "retry"
  | "open-watcher-deliveries"
  | "toggle-watcher"
  | "retry-watcher-dead"
  | "toggle-schedule"
  | "cancel-schedule"
  | "open-create-watcher"
  | "open-create-schedule"
  | "submit-create-watcher"
  | "submit-create-schedule"
  | "confirm-cancel"
  | "close-sheet";

const accepted = (state: BoardAutomationState, effects?: readonly WeightEffect<BoardAutomationEffectType>[]): WeightStep<BoardAutomationState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardAutomationState, error: string): WeightStep<BoardAutomationState> => ({ state, error });

const ROW_STATES = new Set<BoardAutomationState>(["ready", "stale", "row-busy", "schedule-revoked"]);

export const machine: WeightMachine<BoardAutomationState, BoardAutomationEvent> = {
  id: "board.automation",
  initial: "loading",
  states: BOARD_AUTOMATION_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardAutomationStateOf(event.facts));
      case "retry":
        if (state !== "error" && state !== "stale") return rejected(state, "not-failed");
        return accepted(state, [{ type: "retry" }]);
      case "open-watcher-deliveries":
        if (!ROW_STATES.has(state)) return rejected(state, "no-rows");
        if (!event.id.trim()) return rejected(state, "empty-id");
        return accepted(state, [{ type: "open-watcher-deliveries", detail: event.id }]);
      case "toggle-watcher":
        if (!ROW_STATES.has(state)) return rejected(state, "no-rows");
        if (state === "row-busy") return rejected(state, "busy");
        return accepted(state, [{ type: "toggle-watcher", detail: `${event.id}:${event.enabled ? "on" : "off"}` }]);
      case "retry-watcher-dead":
        if (!ROW_STATES.has(state)) return rejected(state, "no-rows");
        if (state === "row-busy") return rejected(state, "busy");
        return accepted(state, [{ type: "retry-watcher-dead", detail: event.id }]);
      case "toggle-schedule":
        if (!ROW_STATES.has(state)) return rejected(state, "no-rows");
        if (state === "schedule-revoked") return rejected(state, "revoked");
        if (state === "row-busy") return rejected(state, "busy");
        return accepted(state, [{ type: "toggle-schedule", detail: `${event.id}:${event.enabled ? "on" : "off"}` }]);
      case "cancel-schedule":
        if (!ROW_STATES.has(state)) return rejected(state, "no-rows");
        if (state === "row-busy") return rejected(state, "busy");
        return accepted(state, [{ type: "cancel-schedule", detail: event.id }]);
      case "open-create-watcher":
        if (state === "permission" || state === "loading" || state === "error") return rejected(state, "not-ready");
        return accepted(state, [{ type: "open-create-watcher" }]);
      case "open-create-schedule":
        if (state === "permission" || state === "loading" || state === "error") return rejected(state, "not-ready");
        return accepted(state, [{ type: "open-create-schedule" }]);
      case "submit-create-watcher":
        if (state !== "create-watcher") return rejected(state, "sheet-closed");
        return accepted(state, [{ type: "submit-create-watcher" }]);
      case "submit-create-schedule":
        if (state !== "create-schedule") return rejected(state, "sheet-closed");
        return accepted(state, [{ type: "submit-create-schedule" }]);
      case "confirm-cancel":
        if (state !== "cancel-confirm") return rejected(state, "dialog-closed");
        return accepted(state, [{ type: "confirm-cancel" }]);
      case "close-sheet":
        if (state !== "create-watcher" && state !== "create-schedule" && state !== "cancel-confirm") return rejected(state, "no-sheet");
        return accepted(state, [{ type: "close-sheet" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
