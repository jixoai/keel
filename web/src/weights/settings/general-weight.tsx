// SettingsGeneralWeight — the 通用 reading preference (issue #717). State comes
// from the General machine over the store's real boolean; the switch dispatches
// a `toggle` event and the port writes the store. No local signal.
import { store } from "../../data/store";
import { machine, resolveGeneralState, type GeneralEvent, type GeneralFacts, type GeneralState } from "./general.machine";
import { GeneralPanel } from "./general-panel";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";

const storeFacts = (): GeneralFacts => ({ enabled: store.showPartials() });

export function SettingsGeneralWeight(props: { facts?: GeneralFacts } = {}) {
  const port = {
    "set-partials": (effect: { detail?: string }) => {
      void store.setPartials(effect.detail === "on");
    },
  };
  const controller = createDerivedWeightController<GeneralState, GeneralEvent>(
    machine,
    () => resolveGeneralState(props.facts ?? storeFacts()),
    port,
  );
  const state = () => controller.state();
  return (
    <WeightRoot testID="weight-settings-general" title="SettingsGeneral" state={state()}>
      <StateMarker testID={`weight-settings-general-state-${state()}`} state={state()} />
      <GeneralPanel
        enabled={() => state() === "on"}
        onToggle={(enabled) => {
          controller.dispatch({ type: "toggle", enabled });
        }}
      />
    </WeightRoot>
  );
}
