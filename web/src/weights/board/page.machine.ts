// Board page + route + permission gate state machine (issue #717, Keel-Weight).
// Pure module (`import type` only): no nsh, no kit, no store.
//
// The page's one visible face: the permission chain (board.read / task.read /
// board.manage), the board phase (idle/loading/ready/error/permission/
// not_found/disabled), the route view (queue/sync/automation) and the quiet
// 403 sub-face. Every rendered look reads this state; the Weight dispatches
// facts and navigation events, and effects leave through the injected port.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_PAGE_STATES = [
  "loading",
  "migrate",
  "ready",
  "queue-offline",
  "not-found",
  "permission",
  "disabled",
  "sync-denied",
  "automation-denied",
  "sync-loading",
  "automation-loading",
  "sync-error",
  "automation-error",
  "sync-disabled",
  "sync-empty",
  "automation-empty",
] as const;
export type BoardPageState = (typeof BOARD_PAGE_STATES)[number];

export type BoardPageView = "queue" | "sync" | "automation";

export interface BoardPageFacts {
  readonly canRead: boolean;
  readonly canTaskRead: boolean;
  readonly canManage: boolean;
  readonly phase: "idle" | "loading" | "ready" | "error" | "permission" | "not_found" | "disabled";
  readonly view: BoardPageView;
  readonly taskId: string | null;
  readonly syncPhase: "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";
  readonly automationPhase: "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";
  /** The queue read failed with an empty list: not a live face. */
  readonly blankQueueError: boolean;
}

/** The page face for the live facts. Order mirrors the gate chain in the
 * route adapter: permission first, then the deployment phase, then the
 * management view's own permission/phase. */
export function boardPageStateOf(facts: BoardPageFacts): BoardPageState {
  if (!facts.canRead) return facts.canTaskRead ? "migrate" : "not-found";
  if (facts.phase === "permission") return "permission";
  if (facts.phase === "disabled") return "disabled";
  if (facts.phase === "not_found") return "not-found";
  if (facts.view === "sync" || facts.view === "automation") {
    if (!facts.canManage) return facts.view === "sync" ? "sync-denied" : "automation-denied";
    const section = facts.view === "sync" ? facts.syncPhase : facts.automationPhase;
    if (section === "permission") return facts.view === "sync" ? "sync-denied" : "automation-denied";
    if (section === "disabled") return "sync-disabled";
    if (section === "empty") return facts.view === "sync" ? "sync-empty" : "automation-empty";
    if (section === "loading") return facts.view === "sync" ? "sync-loading" : "automation-loading";
    if (section === "error") return facts.view === "sync" ? "sync-error" : "automation-error";
  }
  if (facts.phase === "loading" || facts.phase === "idle") return "loading";
  if (facts.view === "queue" && facts.blankQueueError) return "queue-offline";
  return "ready";
}

export type BoardPageEvent =
  | { readonly type: "facts"; readonly facts: BoardPageFacts }
  | { readonly type: "refresh" }
  | { readonly type: "navigate"; readonly view: BoardPageView }
  | { readonly type: "open-task"; readonly taskId: string }
  | { readonly type: "back" }
  | { readonly type: "workspace" };

export type BoardPageEffectType = "refresh-section" | "navigate" | "open-task" | "back" | "workspace";

const accepted = (state: BoardPageState, effects?: readonly WeightEffect<BoardPageEffectType>[]): WeightStep<BoardPageState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardPageState, error: string): WeightStep<BoardPageState> => ({ state, error });

export const machine: WeightMachine<BoardPageState, BoardPageEvent> = {
  id: "board.page",
  initial: "loading",
  states: BOARD_PAGE_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardPageStateOf(event.facts));
      case "refresh":
        if (state === "sync-denied" || state === "automation-denied") return rejected(state, "permission-denied");
        if (state === "permission" || state === "not-found" || state === "disabled" || state === "migrate") return rejected(state, "not-readable");
        return accepted(state, [{ type: "refresh-section", detail: state.startsWith("sync") ? "sync" : state.startsWith("automation") ? "automation" : "queue" }]);
      case "navigate":
        if (state === "permission" || state === "not-found" || state === "disabled" || state === "migrate") return rejected(state, "not-readable");
        return accepted(state, [{ type: "navigate", detail: event.view }]);
      case "open-task":
        if (state === "permission" || state === "not-found" || state === "disabled" || state === "migrate") return rejected(state, "not-readable");
        if (!event.taskId.trim()) return rejected(state, "empty-task-id");
        return accepted(state, [{ type: "open-task", detail: event.taskId }]);
      case "back":
        return accepted(state, [{ type: "back" }]);
      case "workspace":
        return accepted(state, [{ type: "workspace" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
