// SettingsAppearanceWeight — the 外观 colour preference (issue #717). State
// comes from the Appearance machine over the stored preference; a selection
// dispatches `select` and the port persists through `applyAppearance`. The
// language radio stays a direct locale preference write (not an appearance
// machine state) and is reported as such.
import { appearancePreference, applyAppearance, type Appearance } from "../../ui/appearance";
import type { AppearanceEvent, AppearanceFacts, AppearanceState } from "./appearance.machine";
import { machine, resolveAppearanceState } from "./appearance.machine";
import { AppearancePanel } from "./appearance-panel";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";

const storeFacts = (): AppearanceFacts => ({ preference: appearancePreference() });

export function SettingsAppearanceWeight(props: { facts?: AppearanceFacts } = {}) {
  const port = {
    "apply-appearance": (effect: { detail?: string }) => {
      if (effect.detail === "system" || effect.detail === "light" || effect.detail === "dark") {
        applyAppearance(effect.detail as Appearance);
      }
    },
  };
  const controller = createDerivedWeightController<AppearanceState, AppearanceEvent>(
    machine,
    () => resolveAppearanceState(props.facts ?? storeFacts()),
    port,
  );
  const state = () => controller.state();
  return (
    <WeightRoot testID="weight-settings-appearance" title="SettingsAppearance" state={state()}>
      <StateMarker testID={`weight-settings-appearance-state-${state()}`} state={state()} />
      <AppearancePanel
        preference={state}
        onSelect={(preference) => {
          controller.dispatch({ type: "select", preference });
        }}
      />
    </WeightRoot>
  );
}
