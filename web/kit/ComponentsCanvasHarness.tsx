import { View, mount } from "nsh";
import { CanvasCard } from "./preview/components-canvas";
import { COMPONENTS_MANIFEST, type PreviewEntry } from "./preview/preview-manifest";

/** B2 focused harness: one card per renderer seam exercised by the canvas tests (compound, controlled demos, nested scroll, overlays). */
function ComponentsCanvasHarness() {
  const ids = ["ContainerProof", "InputGroup", "Button", "Checkbox", "Switch", "Select", "ScrollArea"];
  const entries = ids
    .map((id) => COMPONENTS_MANIFEST.find((candidate) => candidate.id === id))
    .filter((entry): entry is PreviewEntry => Boolean(entry));
  return <View>{entries.map((entry) => <CanvasCard entry={entry} />)}</View>;
}

mount(ComponentsCanvasHarness);
