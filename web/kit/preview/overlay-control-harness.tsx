import { mount, signal, View } from "nsh";
import { Button } from "../../src/ui/kit/components/button";
import { CanvasCard } from "./components-canvas";
import { COMPONENTS_MANIFEST, type PreviewEntry } from "./preview-manifest";

/** Focused preview harness: one card per controlled/popup seam, driven by the same overlayOpen getter the canvas uses. */
const forcedTarget = signal<string | null>(null);
const forcedValue = signal<boolean | undefined>(true);

function OverlayControlHarness() {
  const ids = ["Popover", "DropdownMenu", "ContextMenu", "Tooltip", "Toast", "Select", "Combobox", "Command"];
  const entries = ids
    .map((id) => COMPONENTS_MANIFEST.find((candidate) => candidate.id === id))
    .filter((entry): entry is PreviewEntry => Boolean(entry));
  const overlayOpenFor = (id: string) => {
    if (forcedTarget() !== id) return undefined;
    return forcedValue() === undefined ? undefined : forcedValue();
  };
  return <View style={{ flex: 1, gap: 8, padding: 8 }}>
    <View style={{ flexDirection: "row", gap: 8, flexWrap: "wrap" }}>
      {ids.map((id) => <Button testID={`overlay-force-${id}`} label={`强制 ${id}`} onPress={() => { forcedValue.set(true); forcedTarget.set(id); }} />)}
      <Button testID="overlay-force-closed" label="强制关闭" onPress={() => forcedValue.set(false)} />
      <Button testID="overlay-force-default" label="清除强制" onPress={() => forcedTarget.set(null)} />
    </View>
    <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "flex-start", gap: 8 }}>
      {entries.map((entry) => <CanvasCard entry={entry} overlayOpen={() => overlayOpenFor(entry.id)} />)}
    </View>
  </View>;
}

mount(OverlayControlHarness);
