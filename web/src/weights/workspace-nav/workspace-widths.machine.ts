// WorkspaceWidthsMachine — the measured/restored column widths of the workspace
// content split (#717 misc lane). Pure (`import type` only): widths are
// controller inputs (layout facts, never persisted by this machine); the
// machine derives whether the split is measured/restored-ready and its
// persistence side effects stay in workspace-columns.machine.
import type { WeightMachine, WeightStep } from "../types";

export const WORKSPACE_WIDTHS_STATES = ["unmeasured", "measuring", "restored"] as const;
export type WorkspaceWidthsState = (typeof WORKSPACE_WIDTHS_STATES)[number];

export interface WorkspaceWidthsFacts {
  readonly shellMeasured: boolean;
  readonly widthsRestored: boolean;
}

export type WorkspaceWidthsEvent =
  | { readonly type: "facts"; readonly facts: WorkspaceWidthsFacts }
  | { readonly type: "measured"; readonly width: number }
  | { readonly type: "restored"; readonly key: "secondaryNav" | "extensionRail" };

export type WorkspaceWidthsEffect = "persist-width";

export function workspaceWidthsStateOf(facts: WorkspaceWidthsFacts): WorkspaceWidthsState {
  if (!facts.shellMeasured) return "unmeasured";
  return facts.widthsRestored ? "restored" : "measuring";
}

export const machine: WeightMachine<WorkspaceWidthsState, WorkspaceWidthsEvent> = {
  id: "workspace-nav.workspace-widths",
  initial: "unmeasured",
  states: WORKSPACE_WIDTHS_STATES,
  transition(state, event): WeightStep<WorkspaceWidthsState> {
    switch (event.type) {
      case "facts":
        return { state: workspaceWidthsStateOf(event.facts) };
      case "measured":
        if (!(event.width > 0)) return { state, error: "invalid-width" };
        return { state: "measuring" };
      case "restored":
        if (event.key !== "secondaryNav" && event.key !== "extensionRail") return { state, error: "unknown-key" };
        return { state: "restored" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
