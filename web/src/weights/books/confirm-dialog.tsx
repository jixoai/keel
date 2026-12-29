// ConfirmDialogWeight — one destructive confirmation over `dialog.machine.ts`.
//
// The question store stays with the screen; this Weight owns the lifecycle and
// renders a distinct face per state: open (kit AlertDialog), busy (spinner +
// retrying line, confirm ignored), failed (destructive Alert + confirm acts as
// retry), closed (nothing). No local state flags: the controller drives it.
import { effect, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, AlertDialog, Spinner, color, space, typeScale } from "../../ui/kit";
import { createWeightController } from "../runtime";
import type { WeightPort } from "../types";
import { machine, type DialogEvent, type DialogState } from "./dialog.machine";

export function ConfirmDialogWeight(props: {
  open: boolean;
  busy?: boolean;
  failed?: boolean;
  title: string;
  description?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
  testID?: string;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const port: WeightPort = {
    "run-action": () => props.onConfirm(),
    "clear-dialog": () => props.onCancel(),
    "focus-dialog": () => {},
    "show-failure": () => {},
  };
  const controller = createWeightController<DialogState, DialogEvent>(machine, port);
  effect(() => {
    controller.dispatch({
      type: "facts",
      open: props.open,
      busy: props.busy === true,
      failed: props.failed === true,
    });
  });
  const state = () => controller.state();
  const testID = () => props.testID ?? "confirm-dialog";
  const open = () => state() !== "closed";
  const confirmLabel = () => (state() === "failed" ? t("common.retry") : (props.confirmLabel ?? ""));
  // `onConfirm` is the success path (the port runs the action before the
  // dispatch); a failed `show-failure`/`fail` effect is reported through the
  // machine explicitly, never by swallowing a throw in the component.
  const confirm = () => {
    if (state() !== "open" && state() !== "failed") return;
    controller.dispatch({ type: "begin" });
    controller.dispatch({ type: "succeed" });
  };
  const cancel = () => {
    controller.dispatch({ type: "dismiss" });
  };
  return (
    <AlertDialog
      testID={testID()}
      open={open()}
      title={props.title}
      description={props.description}
      confirmLabel={confirmLabel()}
      cancelLabel={props.cancelLabel}
      destructive={props.destructive === true}
      onConfirm={confirm}
      onCancel={cancel}
    >
      <View style={{ flexDirection: "column", gap: space.sm }}>
        <If when={state() === "busy"}>
          <View
            testID={`${testID()}-busy`}
            accessibilityLabel={t("common.retrying")}
            style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}
          >
            <Spinner size="sm" accessibilityLabel={t("common.retrying")} />
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("common.retrying")}</Text>
          </View>
        </If>
        <If when={state() === "failed"}>
          <Alert
            variant="destructive"
            testID={`${testID()}-failure`}
            title={t("common.serviceUnavailable")}
          />
        </If>
      </View>
    </AlertDialog>
  );
}
