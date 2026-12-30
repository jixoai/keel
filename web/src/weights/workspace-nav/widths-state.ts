// Workspace content column widths seam (#717 misc lane). Measured widths are
// per-page-instance layout facts (a fresh mount starts unmeasured): they are
// controller inputs in the domain runtime seam, and `workspace-widths.machine`
// derives the measured/restoring/restored face from them. Width commits still
// dispatch `workspace-columns.machine`'s `width-sidebar` / `width-side-pane`
// persistence effects.
import { createWeightInput } from "../runtime";
import { createDerivedWeightController } from "../runtime";
import { machine as widthsMachine, workspaceWidthsStateOf, type WorkspaceWidthsEvent, type WorkspaceWidthsState } from "./workspace-widths.machine";
import { paneWidth } from "../../ui/kit";

/** The measured page (card content) width; 0 until it lays out. */
export const shellWidthPx = createWeightInput(0);
/** The list column's resolved preference width. */
export const sidebarWidthPx = createWeightInput<number>(paneWidth.secondaryNav.default);
/** The right pane's resolved preference width; 0 until stored/read. */
export const sidePaneWidthPx = createWeightInput(0);
/** True once the stored extension-rail width read settled. */
export const sidePaneWidthRestored = createWeightInput(false);

const controller = createDerivedWeightController<WorkspaceWidthsState, WorkspaceWidthsEvent>(widthsMachine, () =>
  workspaceWidthsStateOf({
    shellMeasured: shellWidthPx() > 0,
    widthsRestored: sidePaneWidthRestored(),
  }),
);

/** The measured/restoring/restored face of the split layout. */
export const workspaceWidthsState = () => controller.state();
