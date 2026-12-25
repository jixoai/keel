/** Entries whose main-canvas card is a layer specimen; real presentation lives in the isolated Presentation World. */
export const PRESENTATION_LAYER_ONLY_IDS = new Set([
  "Dialog",
  "AlertDialog",
  "Sheet",
  "Popover",
  "Tooltip",
  "DropdownMenu",
  "ContextMenu",
  "Toast",
  "ToastViewport",
]);

export const isPresentationLayerOnly = (id: string) => PRESENTATION_LAYER_ONLY_IDS.has(id);
