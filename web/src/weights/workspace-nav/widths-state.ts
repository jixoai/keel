// Workspace content column widths seam (#717 misc lane). Measured widths are
// per-page-instance layout facts (a fresh mount starts unmeasured): the
// component creates one input set per mount through this factory, and
// `workspace-widths.machine` derives the measured/restoring/restored face from
// them. Width commits still dispatch `workspace-columns.machine`'s
// `width-sidebar` / `width-side-pane` persistence effects.
import { createDerivedWeightController, createWeightInput } from "../runtime";
import { machine as widthsMachine, workspaceWidthsStateOf, type WorkspaceWidthsEvent, type WorkspaceWidthsState } from "./workspace-widths.machine";
import { paneWidth } from "../../ui/kit";

export interface WorkspaceWidthsInputs {
  /** The measured page (card content) width; 0 until it lays out. */
  readonly shellWidthPx: ReturnType<typeof createWeightInput<number>>;
  /** The list column's resolved preference width. */
  readonly sidebarWidthPx: ReturnType<typeof createWeightInput<number>>;
  /** The right pane's resolved preference width; 0 until stored/read. */
  readonly sidePaneWidthPx: ReturnType<typeof createWeightInput<number>>;
  /** True once the stored extension-rail width read settled. */
  readonly sidePaneWidthRestored: ReturnType<typeof createWeightInput<boolean>>;
  /** The measured/restoring/restored face of the split layout. */
  readonly face: () => WorkspaceWidthsState;
}

/** One per-mount set of width inputs + its derived machine face. */
export function createWorkspaceWidthsInputs(): WorkspaceWidthsInputs {
  const shellRaw = createWeightInput(0);
  const sidebarWidthPx = createWeightInput<number>(paneWidth.secondaryNav.default);
  const sidePaneWidthPx = createWeightInput(0);
  const restoredRaw = createWeightInput(false);
  const controller = createDerivedWeightController<WorkspaceWidthsState, WorkspaceWidthsEvent>(
    widthsMachine,
    () =>
      workspaceWidthsStateOf({
        shellMeasured: shellRaw() > 0,
        widthsRestored: restoredRaw(),
      }),
  );
  // The machine owns the measured/restored transitions as well as the derived
  // face: a measured width dispatches `measured`, the restore flag dispatches
  // `restored` (through the same controller the component reads).
  const shellWidthPx = Object.assign(() => shellRaw(), {
    get: shellRaw.get,
    set: (width: number) => {
      shellRaw.set(width);
      if (width > 0) controller.dispatch({ type: "measured", width });
    },
    update: (fn: (value: number) => number) => {
      const width = fn(shellRaw());
      shellRaw.set(width);
      if (width > 0) controller.dispatch({ type: "measured", width });
    },
  });
  const sidePaneWidthRestored = Object.assign(() => restoredRaw(), {
    get: restoredRaw.get,
    set: (restored: boolean) => {
      restoredRaw.set(restored);
      if (restored) controller.dispatch({ type: "restored", key: "extensionRail" });
    },
    update: (fn: (value: boolean) => boolean) => {
      const restored = fn(restoredRaw());
      restoredRaw.set(restored);
      if (restored) controller.dispatch({ type: "restored", key: "extensionRail" });
    },
  });
  return {
    shellWidthPx,
    sidebarWidthPx,
    sidePaneWidthPx,
    sidePaneWidthRestored,
    face: () => controller.state(),
  };
}
