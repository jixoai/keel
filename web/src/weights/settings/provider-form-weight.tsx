// SettingsProviderFormWeight — the provider editor dialog Weight (issue #717).
// Pure ProviderForm machine over the editor's real signals; renders the
// production ProviderConfigDialog.
import { cleanup, effect } from "nsh";
import { store } from "../../data/store";
import { registerWeightDispatch } from "../../data/settings-weight-dispatch";
import {
  machine as providerFormMachine,
  resolveProviderFormState,
  type ProviderFormEvent,
  type ProviderFormFacts,
  type ProviderFormState,
} from "./provider-form.machine";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";
import {
  ProviderConfigDialogBody,
  closeProviderEditor,
  confirmDeleteProvider,
  deleteProvider,
  editorBaseUrlError,
  editorCredentialError,
  editorDocumentError,
  editorIdError,
  openProviderEditor,
  providerEditorMode,
  saveAttempted,
  saveFailure,
  saveProvider,
} from "./sections";

const storeFacts = (): ProviderFormFacts => {
  const editingError = !!(editorIdError() ?? editorBaseUrlError() ?? editorCredentialError() ?? editorDocumentError());
  return {
    open: providerEditorMode() !== "closed",
    saving: store.settingsSaving(),
    editingError,
    saveError: saveAttempted() && !editingError && saveFailure() !== null,
    confirmingDelete: confirmDeleteProvider(),
  };
};

export function SettingsProviderFormWeight(props: { facts?: ProviderFormFacts } = {}) {
  const port = {
    "open-form": (effect: { detail?: string }) => {
      if (!props.facts && effect.detail) openProviderEditor(effect.detail);
    },
    "close-form": () => {
      if (!props.facts) closeProviderEditor();
    },
    "save-provider": () => {
      if (!props.facts) void saveProvider();
    },
    "delete-provider": () => {
      if (!props.facts) void deleteProvider();
    },
    "clear-draft": () => {
      if (!props.facts) closeProviderEditor();
    },
  };
  const controller = createDerivedWeightController<ProviderFormState, ProviderFormEvent>(
    providerFormMachine,
    () => resolveProviderFormState(props.facts ?? storeFacts()),
    port,
  );
  const state = () => controller.state();
  effect(() => {
    if (props.facts) return;
    const off = registerWeightDispatch("provider-form", (event) => {
      controller.dispatch(event as ProviderFormEvent);
    });
    cleanup(off);
  });
  return (
    <WeightRoot testID="weight-settings-provider-form" title="SettingsProviderForm" state={state()}>
      <StateMarker testID={`weight-settings-provider-form-state-${state()}`} state={state()} />
      <ProviderConfigDialogBody />
    </WeightRoot>
  );
}
