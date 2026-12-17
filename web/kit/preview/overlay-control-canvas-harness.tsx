import { mount } from "nsh";
import { ComponentsCanvas } from "./components-canvas";

/** TUI harness: the real canvas toolbar/overlay URL control with every kit card mounted. */
function OverlayControlCanvasHarness() {
  return <ComponentsCanvas />;
}

mount(OverlayControlCanvasHarness);
