import { View, mount } from "nsh";
import { CanvasCard } from "./preview/components-canvas";
import { COMPONENTS_MANIFEST, type PreviewEntry } from "./preview/preview-manifest";

/** B2 focused harness: the window-layer overlay cards start closed and expose their real triggers. */
function ComponentsCanvasOverlaysHarness() {
  const entries = ["Dialog", "AlertDialog", "Sheet"]
    .map((id) => COMPONENTS_MANIFEST.find((candidate) => candidate.id === id))
    .filter((entry): entry is PreviewEntry => Boolean(entry));
  return <View>{entries.map((entry) => <CanvasCard entry={entry} />)}</View>;
}

mount(ComponentsCanvasOverlaysHarness);
