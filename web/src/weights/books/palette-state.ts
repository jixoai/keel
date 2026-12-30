// Command palette open/query state seam (#717 misc lane). The palette's
// open/closed face is `panel.machine` through one controller; the query draft is
// a controller input cleared on every open. The visible face (closed /
// open-loading / open-error / open-empty / open-results) stays
// `command-palette.machine`'s derived state in the screen.
import { untracked } from "nsh";
import { createWeightController, createWeightInput } from "../runtime";
import { machine as panelMachine, type PanelEvent, type PanelState } from "./panel.machine";

const controller = createWeightController<PanelState, PanelEvent>(panelMachine);
const query = createWeightInput("");

/** Whether the palette is up. Callable face plus a `.set` seam for #733
 * preview/test fixtures (sets visibility without touching the query, so a
 * fixture can set the filter before opening). */
export const paletteOpen = Object.assign(() => controller.state() === "open", {
  set: (open: boolean): void => {
    const current = untracked(() => controller.state() === "open");
    if (open === current) return;
    controller.dispatch({ type: open ? "open" : "close" });
  },
});

/** Open the palette on an empty query (what Mod+K does). */
export const openPalette = (): void => {
  if (paletteOpen()) return;
  query.set("");
  controller.dispatch({ type: "open" });
};

/** Close the palette and clear its filter text (one owner of the query). */
export const closePalette = (): void => {
  query.set("");
  if (!paletteOpen()) return;
  controller.dispatch({ type: "close" });
};

/** The controlled filter text. */
export const paletteQuery = query;

/** Test/preview seam (#733): set the visible search text directly through the
 * same single cell the field writes. */
export const setPaletteQuery = (value: string): void => {
  query.set(value);
};
