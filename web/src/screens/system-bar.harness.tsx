// The system bar's headless harness: the real `SystemBar` with a fake
// `nsh/desktop` module, so a test can give it the hidden title bar area a
// native host would report. The engine has no window of its own, so `TitleBar`
// itself adds no insets here; the bar's explicit padding is what the layout
// test reads.
//
// The scenario arrives in `open`'s `modules`, not in the launch parameters:
// the fake replaces the app's import of `nsh/desktop`.
import { mount, View } from "nsh";
import { SystemBar } from "./system-bar";

function Harness() {
  return (
    <View style={{ flex: 1, backgroundColor: "#000000" }}>
      <SystemBar />
    </View>
  );
}

mount(Harness);
