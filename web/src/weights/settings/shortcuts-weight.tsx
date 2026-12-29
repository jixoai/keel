// SettingsShortcutsWeight — the read-only 快捷键 table (issue #717).
import { machine, type ShortcutsEvent, type ShortcutsState } from "./shortcuts.machine";
import { ShortcutsPanel } from "./shortcuts-panel";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";

export function SettingsShortcutsWeight() {
  const controller = createDerivedWeightController<ShortcutsState, ShortcutsEvent>(machine, () => "readonly");
  const state = () => controller.state();
  return (
    <WeightRoot testID="weight-settings-shortcuts" title="SettingsShortcuts" state={state()}>
      <StateMarker testID={`weight-settings-shortcuts-state-${state()}`} state={state()} />
      <ShortcutsPanel />
    </WeightRoot>
  );
}
