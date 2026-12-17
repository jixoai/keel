// The layer-only main-canvas set must stay a subset of real manifest entries
// with the overlay/layer tag, while form+overlay controls (Select/Combobox)
// keep their anchored inline popup path.
import { expect, test } from "nsh/test";
import { COMPONENTS_MANIFEST } from "../preview-manifest";
import { PRESENTATION_LAYER_ONLY_IDS, isPresentationLayerOnly } from "./presentation-targets";

test("Presentation World layer-only targets are real overlay manifest entries", () => {
  const manifestIds = new Set(COMPONENTS_MANIFEST.map((entry) => entry.id));
  for (const id of PRESENTATION_LAYER_ONLY_IDS) {
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id);
    expect(`${id}:entry=${Boolean(entry)}`).toBe(`${id}:entry=true`);
    expect(`${id}:manifest=${manifestIds.has(id)}`).toBe(`${id}:manifest=true`);
    expect(`${id}:overlay=${Boolean(entry?.tags.includes("overlay"))}`).toBe(`${id}:overlay=true`);
    expect(`${id}:layerOnly=${isPresentationLayerOnly(id)}`).toBe(`${id}:layerOnly=true`);
  }
  expect(isPresentationLayerOnly("Select")).toBe(false);
  expect(isPresentationLayerOnly("Combobox")).toBe(false);
  expect(isPresentationLayerOnly("Command")).toBe(false);
  expect(isPresentationLayerOnly("Button")).toBe(false);
});
