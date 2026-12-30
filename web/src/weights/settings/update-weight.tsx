// SettingsUpdateWeight — the 更新 card Weight (issue #717). Pure Update machine
// over the store's real update signals; the check/install/save controls
// dispatch the machine's events and the port runs the real update operations.
// The native-updater capability fact and the advanced disclosure live in this
// Weight's controller inputs (runtime seam), not in a data module.
import { cleanup, effect } from "nsh";
import { can, permissionsLoaded } from "../../data/permissions";
import { updateBusy, updateError, updateStatus } from "../../data/update";
import { checkUpdateCard, installUpdateCard, loadUpdateCard, saveUpdateCardSettings } from "../../data/update-card";
import { machine as updateMachine, resolveUpdateState, type UpdateEvent, type UpdateStateName } from "./update.machine";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController, createFold, createToggle } from "./runtime";
import { UpdatePanel } from "./update-panel";

export type UpdateFacts = {
  readonly canRead: boolean;
  readonly wireState: string;
  readonly busy: boolean;
  readonly error: string | null;
  readonly updateAvailable: boolean;
};

const storeFacts = (): UpdateFacts => ({
  canRead: permissionsLoaded() && can("update.read"),
  wireState: updateStatus()?.state ?? "idle",
  busy: updateBusy(),
  error: updateError(),
  updateAvailable: !!updateStatus()?.updateAvailable,
});

export function SettingsUpdateWeight(
  props: { facts?: UpdateFacts; hostVersion?: () => string | undefined } = {},
) {
  // Host capability fact (native updater in charge) and the mirror
  // disclosure face are machine-backed stores: the disclosure is
  // `settings.fold`'s expanded/collapsed state; the native fact is a toggle.
  const nativeInput = createToggle(false);
  const advancedInput = createFold(false);
  const port = {
    "load-update": () => void loadUpdateCard({ get: () => nativeInput(), set: (value: boolean) => nativeInput.set(value) }),
    "check-update": () => checkUpdateCard({ get: () => nativeInput(), set: (value: boolean) => nativeInput.set(value) }),
    "apply-update": () => installUpdateCard({ get: () => nativeInput(), set: (value: boolean) => nativeInput.set(value) }),
    "save-settings": () => saveUpdateCardSettings({ get: () => nativeInput(), set: (value: boolean) => nativeInput.set(value) }),
  };
  const controller = createDerivedWeightController<UpdateStateName, UpdateEvent>(
    updateMachine,
    () => resolveUpdateState(props.facts ?? storeFacts()),
    port,
  );
  const state = () => controller.state();
  // In preview (fixture facts) no production effect runs: the machine state
  // is the facts seam. In production the card asks for its status once the
  // permission answer allows it.
  effect(() => {
    if (props.facts) return;
    if (state() === "permission") return;
    const timer = setTimeout(() => {
      controller.dispatch({ type: "load" });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  return (
    <WeightRoot testID="weight-settings-update" title="SettingsUpdate" state={state()}>
      <StateMarker testID={`weight-settings-update-state-${state()}`} state={state()} />
      <UpdatePanel
        state={state}
        native={() => nativeInput()}
        hostVersion={() => props.hostVersion?.()}
        advancedOpen={() => advancedInput()}
        onAdvancedChange={(open) => advancedInput.set(open)}
        onCheck={() => {
          controller.dispatch({ type: "check" });
        }}
        onInstall={() => {
          controller.dispatch({ type: "install" });
        }}
        onSave={() => {
          controller.dispatch({ type: "save-mirror" });
        }}
      />
    </WeightRoot>
  );
}
