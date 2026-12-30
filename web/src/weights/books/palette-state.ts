// Command palette open/query state seam (#717 misc lane). The palette's
// open/closed face is `panel.machine` through one controller; the query draft is
// a controller input cleared on every open. The visible face (closed /
// open-loading / open-error / open-empty / open-results) stays
// `command-palette.machine`'s derived state in the screen.
import { createWeightController, createWeightInput } from "../runtime";
import { machine as panelMachine, type PanelEvent, type PanelState } from "./panel.machine";

const controller = createWeightController<PanelState, PanelEvent>(panelMachine);
const query = createWeightInput("");

/** Whether the palette is up. */
export const paletteOpen = () => controller.state() === "open";

/** Open the palette on an empty query (what Mod+K does). */
export const openPalette = (): void => {
  if (paletteOpen()) return;
  query.set("");
  controller.dispatch({ type: "open" });
};

export const closePalette = (): void => {
  if (!paletteOpen()) return;
  query.set("");
  controller.dispatch({ type: "close" });
};

/** The controlled filter text. */
export const paletteQuery = query;

/** Test/preview seam (#733): set the visible search text directly through the
 * same single cell the field writes. */
export const setPaletteQuery = (value: string): void => {
  query.set(value);
};

/** Test seam: open/close without a UI round-trip (harness parity). */
export const setPaletteOpenForTest = (open: boolean): void => {
  if (open === paletteOpen()) return;
  if (open) openPalette();
  else closePalette();
};
