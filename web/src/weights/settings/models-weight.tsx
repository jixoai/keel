// SettingsModelsWeight — the 模型接入 Weight (issue #717). State is derived
// from real store facts through the Models machine; the optional `facts`
// prop is the fixture seam (the harness feeds typed facts, never a state
// value); the Models panel itself lives in `./screen.tsx`. No local signal and
// no copied UI.
import { cleanup, effect } from "nsh";
import { store } from "../../data/store";
import { registerWeightDispatch } from "../../data/settings-weight-dispatch";
import { can, permissionsLoaded } from "../../data/permissions";
import { machine, resolveModelsState, type ModelsFacts, type ModelsState } from "./models.machine";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";
import {
  ModelsSectionBody,
  closeProviderEditor,
  openProviderEditor,
  providerEditorMode,
  rawDirty,
  saveAttempted,
  saveFailure,
  saveRawDocument,
} from "./screen";

const storeFacts = (): ModelsFacts => ({
  denied: permissionsLoaded() && !can("model.read"),
  loaded: store.settings() !== null,
  loading: store.settingsLoading(),
  loadError: !!store.settingsError(),
  providerCount: store.settings()
    ? (((store.settings()?.document as Record<string, unknown> | undefined)?.providers as unknown[] | undefined)?.length ?? 0)
    : 0,
  dialogOpen: providerEditorMode() !== "closed",
  dirty: rawDirty(),
  saving: store.settingsSaving(),
  validationError: saveAttempted() && (store.settingsIssues().length > 0 || store.settingsConflict() !== null),
  saveError: saveAttempted() && saveFailure() !== null,
});

export function SettingsModelsWeight(props: { facts?: ModelsFacts } = {}) {
  const port = {
    "reload-panel": () => {
      if (!props.facts) void store.loadModelsPanel();
    },
    "open-editor": (effect: { detail?: string }) => {
      if (!props.facts && effect.detail) openProviderEditor(effect.detail);
    },
    "close-editor": () => {
      if (!props.facts) closeProviderEditor();
    },
    "save-document": () => {
      if (!props.facts) saveRawDocument();
    },
    "dismiss-saved": () => {
      if (!props.facts) rawDirty.set(false);
    },
  };
  const derived = (): ModelsState => resolveModelsState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController(machine, derived, port);
  const state = () => controller.state();
  effect(() => {
    if (props.facts) return;
    const off = registerWeightDispatch("models", (event) => {
      controller.dispatch(event as never);
    });
    cleanup(off);
  });
  return (
    <WeightRoot testID="weight-settings-models" title="SettingsModels" state={state()}>
      <StateMarker testID={`weight-settings-models-state-${state()}`} state={state()} />
      <ModelsSectionBody />
    </WeightRoot>
  );
}
