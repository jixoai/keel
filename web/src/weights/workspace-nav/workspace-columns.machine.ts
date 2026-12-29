// Workspace content columns (#717, Keel-Weight): single-column / split /
// split-with-side-pane. Layout stays the kit's Resizable split; the machine
// owns which columns are shown and the width persistence side effects.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const WORKSPACE_COLUMNS_STATES = ["single-column", "split", "split-with-side-pane"] as const;
export type WorkspaceColumnsState = (typeof WORKSPACE_COLUMNS_STATES)[number];

export interface WorkspaceColumnsFacts {
  readonly singleColumn: boolean;
  readonly sidePaneOpen: boolean;
  readonly cardFits: boolean;
}

export function workspaceColumnsStateOf(facts: WorkspaceColumnsFacts): WorkspaceColumnsState {
  if (facts.singleColumn) return "single-column";
  if (facts.sidePaneOpen && facts.cardFits) return "split-with-side-pane";
  return "split";
}

export type WorkspaceColumnsEvent =
  | { readonly type: "facts"; readonly facts: WorkspaceColumnsFacts }
  | { readonly type: "pane-toggle" }
  | { readonly type: "pane-close" }
  | { readonly type: "width-sidebar"; readonly width: number }
  | { readonly type: "width-side-pane"; readonly width: number };

export type WorkspaceColumnsEffectType = "pane-intent" | "persist-width";

const accepted = (state: WorkspaceColumnsState, effects?: readonly WeightEffect<WorkspaceColumnsEffectType>[]): WeightStep<WorkspaceColumnsState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: WorkspaceColumnsState, error: string): WeightStep<WorkspaceColumnsState> => ({ state, error });

export const machine: WeightMachine<WorkspaceColumnsState, WorkspaceColumnsEvent> = {
  id: "workspace-nav.workspace-columns",
  initial: "split",
  states: WORKSPACE_COLUMNS_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(workspaceColumnsStateOf(event.facts));
      case "pane-toggle":
        if (state === "single-column") return rejected(state, "single-column");
        return accepted(state === "split-with-side-pane" ? "split" : "split-with-side-pane", [
          { type: "pane-intent", detail: state === "split-with-side-pane" ? "close" : "open" },
        ]);
      case "pane-close":
        if (state !== "split-with-side-pane") return rejected(state, "not-open");
        return accepted("split", [{ type: "pane-intent", detail: "close" }]);
      case "width-sidebar":
        if (!(event.width > 0)) return rejected(state, "invalid-width");
        return accepted(state, [{ type: "persist-width", detail: `secondaryNav:${event.width}` }]);
      case "width-side-pane":
        if (!(event.width > 0)) return rejected(state, "invalid-width");
        return accepted(state, [{ type: "persist-width", detail: `extensionRail:${event.width}` }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
