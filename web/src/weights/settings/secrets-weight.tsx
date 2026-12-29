// SettingsSecretsWeight — the 密钥 section Weight (issue #717). The pure
// Secrets machine holds the state (createWeightController). Store facts and
// controller-owned draft/delete-target inputs are synced as `facts` events;
// typing, submit, retry and delete request/confirm/cancel dispatch machine
// events, and the port runs the real store calls. The component never calls
// store.deleteSecret itself: `delete/confirm` is a machine transition and the
// port's `delete-secret` effect performs the delete.
import { cleanup, effect } from "nsh";
import { t } from "nsh/i18n";
import { store } from "../../data/store";
import { machine as secretsMachine, resolveSecretsState, type SecretsEvent, type SecretsFacts, type SecretsState } from "./secrets.machine";
import { StateMarker, WeightRoot } from "./faces";
import { createWeightController, createWeightInput } from "./runtime";
import { SecretsPanel } from "./secrets-panel";

export function SettingsSecretsWeight(props: { facts?: SecretsFacts } = {}) {
  // Controller-owned transient inputs: the form draft and the delete-question
  // target (the question being open is the machine's delete-confirm state, not
  // these inputs). They live on this Weight mount, not in a data module.
  const nameInput = createWeightInput("");
  const valueInput = createWeightInput("");
  const deleteTarget = createWeightInput<string | null>(null);
  let loadStarted = false;
  const readFacts = (): SecretsFacts => ({
    available: store.secretsAvailable(),
    loading: store.secretsLoading() || !loadStarted,
    error: !!store.secretsError(),
    count: store.secrets().length,
    busy: store.secretsBusy(),
    actionError: !!store.secretsActionError(),
    confirming: false,
    dirty: nameInput.get().trim() !== "" || valueInput.get() !== "",
  });
  const port = {
    "load-secrets": () => {
      if (!props.facts) void store.loadSecrets();
    },
    "save-secret": () => {
      const name = nameInput.get().trim();
      const value = valueInput.get();
      if (!name || !value || props.facts) return;
      void store.saveSecret(name, value).then((ok) => {
        if (ok) valueInput.set("");
      });
    },
    "delete-secret": (effect: { detail?: string }) => {
      const name = effect.detail ?? deleteTarget.get();
      deleteTarget.set(null);
      if (name && !props.facts) void store.deleteSecret(name);
    },
    "clear-draft": () => {
      valueInput.set("");
      deleteTarget.set(null);
    },
    "remember-delete": (effect: { detail?: string }) => {
      if (effect.detail) deleteTarget.set(effect.detail);
    },
    "forget-delete": () => {
      deleteTarget.set(null);
    },
  };
  const controller = createWeightController<SecretsState, SecretsEvent>(secretsMachine, port);
  const state = () => controller.state();

  // Sync facts (store + controller inputs) into the machine. Preview facts
  // replace the production facts (the fixture seam).
  effect(() => {
    const facts = props.facts ?? readFacts();
    controller.dispatch({ type: "facts", facts });
  });

  // Production only: ask the machine to load the list once on mount; the port
  // performs the read. The flag keeps a reactive re-run from clearing a face.
  effect(() => {
    if (props.facts || loadStarted) return;
    loadStarted = true;
    if (store.secretsLoading()) {
      controller.dispatch({ type: "facts", facts: readFacts() });
      return;
    }
    const timer = setTimeout(() => {
      controller.dispatch({ type: "load" });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });

  return (
    <WeightRoot testID="weight-settings-secrets" title="SettingsSecrets" state={state()}>
      <StateMarker testID={`weight-settings-secrets-state-${state()}`} state={state()} />
      <SecretsPanel
        state={state}
        available={() => store.secretsAvailable()}
        loading={() => store.secretsLoading()}
        error={() => store.secretsError()}
        busy={() => store.secretsBusy()}
        actionError={() => store.secretsActionError()}
        name={() => nameInput.get()}
        value={() => valueInput.get()}
        confirming={() => (state() === "delete-confirm" ? (deleteTarget.get() ?? "") : null)}
        onNameChange={(value) => {
          nameInput.set(value);
          controller.dispatch({ type: "draft/change" });
        }}
        onValueChange={(value) => {
          valueInput.set(value);
          controller.dispatch({ type: "draft/change" });
        }}
        onSubmit={() => {
          const name = nameInput.get().trim();
          const value = valueInput.get();
          if (!name || !value) {
            store.flash({ tone: "warn", text: t("settings.secrets.error.empty") });
            return;
          }
          controller.dispatch({ type: "submit" });
        }}
        onRetry={() => controller.dispatch({ type: "retry" })}
        onDeleteRequest={(name) => {
          controller.dispatch({ type: "delete/request", name });
        }}
        onDeleteConfirm={() => {
          controller.dispatch({ type: "delete/confirm" });
        }}
        onDeleteCancel={() => {
          controller.dispatch({ type: "delete/cancel" });
        }}
      />
    </WeightRoot>
  );
}
