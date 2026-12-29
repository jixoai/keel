// Board queue view state machine (issue #717, Keel-Weight).
// Pure module (`import type` only): no nsh, no kit, no store.
//
// The queue's five states stay inside the tabs and filters shell:
//   loading      first read in flight (skeleton rows)
//   error        first read failed with no rows (retry + request id)
//   success      rows present (oldest first)
//   filtered     zero rows under an active filter (clear / new task)
//   refresh      rows present while the last read/paging failed (stale banner)
// plus the designed zero-row faces (no channel / no access / archived /
// project window) and the project filter's own read faces, so every visible
// queue look is one enumerable machine state.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const BOARD_QUEUE_STATES = [
  "loading",
  "success",
  "empty",
  "filtered",
  "error",
  "refresh",
  "loading-more",
  "empty-no-channels",
  "empty-no-access",
  "empty-archived",
  "empty-project",
  "project-loading",
  "project-permission",
  "project-error",
] as const;
export type BoardQueueState = (typeof BOARD_QUEUE_STATES)[number];

export type BoardQueuePhase = "idle" | "loading" | "ready" | "error" | "permission" | "not_found" | "disabled";
export type BoardProjectPhase = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardQueueFacts {
  readonly phase: BoardQueuePhase;
  readonly rowCount: number;
  readonly loading: boolean;
  /** The first read failed (queueError !== null). */
  readonly error: boolean;
  readonly stale: boolean;
  readonly more: boolean;
  readonly hasMore: boolean;
  readonly channelsLoaded: boolean;
  readonly channelCount: number;
  readonly canCreateChannel: boolean;
  readonly canWrite: boolean;
  readonly canManage: boolean;
  readonly readOnly: boolean;
  readonly newTaskVisible: boolean;
  readonly channelAdminVisible: boolean;
  readonly filtered: boolean;
  readonly archived: boolean;
  readonly archivedUnsupported: boolean;
  readonly project: string;
  readonly projectPhase: BoardProjectPhase;
}

/** Derive the queue's visible state from the live facts. Order matters:
 * project read face -> skeleton -> first-read error -> rows -> zero-row faces. */
export function boardQueueStateOf(facts: BoardQueueFacts): BoardQueueState {
  if (facts.project) {
    if (facts.projectPhase === "permission") return "project-permission";
    if (facts.projectPhase === "error") return "project-error";
    if (facts.projectPhase !== "ready") return "project-loading";
  }
  if (facts.loading) return "loading";
  if (facts.error && facts.rowCount === 0) return "error";
  if (facts.rowCount > 0) {
    if (facts.stale) return "refresh";
    if (facts.more) return "loading-more";
    return "success";
  }
  if (facts.error) return "refresh";
  if (facts.channelsLoaded && facts.channelCount === 0) {
    return facts.newTaskVisible && !facts.readOnly && (facts.canWrite || facts.canManage) && facts.canCreateChannel
      ? "empty-no-channels"
      : "empty-no-access";
  }
  if (facts.archived) return "empty-archived";
  if (facts.project) return "empty-project";
  if (facts.filtered) return "filtered";
  return "empty";
}

export type BoardQueueEvent =
  | { readonly type: "facts"; readonly facts: BoardQueueFacts }
  | { readonly type: "open-task"; readonly taskId: string }
  | { readonly type: "new-task" }
  | { readonly type: "create-channel" }
  | { readonly type: "clear-filters" }
  | { readonly type: "show-all" }
  | { readonly type: "back-project" }
  | { readonly type: "load-more" }
  | { readonly type: "retry" }
  | { readonly type: "filter-state"; readonly state: string }
  | { readonly type: "open-filters" }
  | { readonly type: "clear-filters-close" };

export type BoardQueueEffectType =
  | "open-task"
  | "new-task"
  | "create-channel"
  | "clear-filters"
  | "show-all"
  | "back-project"
  | "load-more"
  | "retry"
  | "filter-state"
  | "open-filters"
  | "clear-filters-close";

const accepted = (state: BoardQueueState, effects?: readonly WeightEffect<BoardQueueEffectType>[]): WeightStep<BoardQueueState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: BoardQueueState, error: string): WeightStep<BoardQueueState> => ({ state, error });

/** The rows-bearing states accept row actions; zero-row/loading faces do not. */
const hasRows = (state: BoardQueueState): boolean =>
  state === "success" || state === "refresh" || state === "loading-more";

export const machine: WeightMachine<BoardQueueState, BoardQueueEvent> = {
  id: "board.queue",
  initial: "loading",
  states: BOARD_QUEUE_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardQueueStateOf(event.facts));
      case "open-task":
        if (!hasRows(state)) return rejected(state, "no-rows");
        if (!event.taskId.trim()) return rejected(state, "empty-task-id");
        return accepted(state, [{ type: "open-task", detail: event.taskId }]);
      case "new-task":
        if (state === "project-permission" || state === "project-error" || state === "project-loading") return rejected(state, "project-blocked");
        return accepted(state, [{ type: "new-task" }]);
      case "create-channel":
        if (state !== "empty-no-channels") return rejected(state, "not-offered");
        return accepted(state, [{ type: "create-channel" }]);
      case "load-more":
        if (!hasRows(state)) return rejected(state, "no-rows");
        if (state === "loading-more") return rejected(state, "already-loading");
        return accepted(state, [{ type: "load-more" }]);
      case "retry":
        if (state !== "error" && state !== "refresh" && state !== "project-error") return rejected(state, "not-failed");
        return accepted(state, [{ type: "retry" }]);
      case "clear-filters":
        if (state !== "filtered" && state !== "empty-archived" && state !== "empty-project" && state !== "empty") {
          return rejected(state, "no-filters");
        }
        return accepted(state, [{ type: "clear-filters" }]);
      case "show-all":
        if (state !== "empty") return rejected(state, "not-offered");
        return accepted(state, [{ type: "show-all" }]);
      case "back-project":
        if (state !== "empty-project" && state !== "empty" && state !== "filtered") return rejected(state, "no-project");
        return accepted(state, [{ type: "back-project" }]);
      case "filter-state":
        if (!event.state.trim()) return rejected(state, "empty-state");
        return accepted(state, [{ type: "filter-state", detail: event.state }]);
      case "open-filters":
        if (state === "loading" || state === "error") return rejected(state, "not-ready");
        return accepted(state, [{ type: "open-filters" }]);
      case "clear-filters-close":
        if (state !== "filtered") return rejected(state, "no-filters");
        return accepted(state, [{ type: "clear-filters-close" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
