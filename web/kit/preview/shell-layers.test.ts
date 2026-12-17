// Preview model assertions for the Shell/MultiLayers contract. Actual packaged
// semantic-class transport remains BLOCKED/UNCOVERED; this pins the intended
// layer kinds/states and their shared marker strings only.
import { expect, test } from "nsh/test";
import { SHELL_LAYER_KINDS, SHELL_LAYER_STATES, shellLayerModel } from "./shell-layers";

test("shell layer model: desktop parallel context and hidden overlay", () => {
  const model = shellLayerModel({ mobile: false, contextOpen: true, overlayOpen: false });
  expect(model.map((entry) => entry.kind).join(",")).toBe(SHELL_LAYER_KINDS.join(","));
  expect(model.find((entry) => entry.kind === "context")?.state).toBe("active");
  expect(model.find((entry) => entry.kind === "overlay")?.state).toBe("hidden");
  expect(model.every((entry) => entry.intendedClass === `ui-contract-layer-${entry.kind}`)).toBe(true);
  expect(model.every((entry) => SHELL_LAYER_STATES.includes(entry.state))).toBe(true);
});

test("shell layer model: mobile focused context and blocking overlay states", () => {
  const mobile = shellLayerModel({ mobile: true, contextOpen: true, overlayOpen: false });
  expect(mobile.find((entry) => entry.kind === "context")?.state).toBe("focused");
  expect(mobile.find((entry) => entry.kind === "primary")?.state).toBe("focused");
  expect(mobile.find((entry) => entry.kind === "action")?.state).toBe("inactive");
  const blocked = shellLayerModel({ mobile: false, contextOpen: true, overlayOpen: true });
  expect(blocked.find((entry) => entry.kind === "overlay")?.state).toBe("blocking");
  expect(blocked.find((entry) => entry.kind === "context")?.state).toBe("inactive");
  const closed = shellLayerModel({ mobile: false, contextOpen: false, overlayOpen: false });
  expect(closed.find((entry) => entry.kind === "context")?.state).toBe("hidden");
});
