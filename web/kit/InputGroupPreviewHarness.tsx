import { mount, signal, Text, View } from "nsh";
import { Select } from "../src/ui/kit/components/select";
import { EntryScenario } from "./preview/components-canvas";
import { COMPONENTS_MANIFEST } from "./preview/preview-manifest";

const stateId = signal("default");
const inputGroup = COMPONENTS_MANIFEST.find((entry) => entry.id === "InputGroup")!;
function InputGroupPreviewHarness() {
  return <View><Text>InputGroup · composite · kit</Text><Text>{`scenario=InputGroup:${stateId()}:rendered · renderer=InputGroup`}</Text><Select accessibilityLabel="状态" items={["default", "empty"].map((value) => ({ value, title: value }))} value={stateId()} onChange={(value) => value && stateId.set(value)} /><EntryScenario entry={inputGroup} options={{ stateId }} /></View>;
}

mount(InputGroupPreviewHarness);
