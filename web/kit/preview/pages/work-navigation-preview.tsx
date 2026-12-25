// Preview-only page-level composite wrapper: the real WorkNavigation screen.
import { cleanup, effect, View, windowSize } from "nsh";
import { color } from "../../../src/ui/kit/tokens";
import { WorkNavigation as ProductionWorkNavigation } from "../../../src/screens/work-navigation";
import { applyWorkNavigationState, bootPreviewFixture } from "./fixture";
import { workNavigation, type WorkMode } from "../../../src/data/work-navigation";

const frameHeight = () => Math.max(420, Math.min(620, windowSize().height - 300));
const MODES: readonly WorkMode[] = ["bots", "projects", "sessions"];
const modeOf = (value?: string): WorkMode => MODES.includes(value as WorkMode) ? value as WorkMode : "sessions";

export function WorkNavigation(props: { state?: string; mode?: string }) {
  bootPreviewFixture();
  // Apply the initial state before the real screen mounts: its own
  // `ensureLoaded` effect must see the state's transport (the empty state's
  // read returns no rows, so no late refresh can repopulate it).
  let appliedState = props.state ?? "default";
  let appliedMode = modeOf(props.mode);
  workNavigation.mode.set(appliedMode);
  applyWorkNavigationState(appliedState);
  effect(() => {
    const nextMode = modeOf(props.mode);
    const nextState = props.state ?? "default";
    if (nextMode !== appliedMode) {
      appliedMode = nextMode;
      workNavigation.mode.set(nextMode);
    }
    if (nextState !== appliedState) {
      appliedState = nextState;
      applyWorkNavigationState(nextState);
    }
    cleanup(() => {
      appliedMode = "sessions";
      appliedState = "default";
      workNavigation.mode.set("sessions");
      applyWorkNavigationState("default");
    });
  });
  return (
    <View
      testID="preview-page-work-navigation"
      accessibilityLabel={`WorkNavigation 复合预览 · ${props.state ?? "default"}`}
      style={{ width: "100%", height: frameHeight(), overflow: "hidden", backgroundColor: color.background }}
    >
      <ProductionWorkNavigation onSelect={() => {}} activeId={null} wide={windowSize().width > 900} />
    </View>
  );
}
