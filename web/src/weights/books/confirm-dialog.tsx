// ConfirmDialogWeight — one destructive confirmation over `dialog.machine.ts`.
//
// The screen keeps the question store (who asked what); this Weight owns the
// dialog lifecycle: open → busy → closed, or open → failed (the action's error
// stays visible). It renders the kit's AlertDialog only and dispatches events
// from presses; effects run through the injected port.
import { effect } from "nsh";
import { AlertDialog } from "../../ui/kit";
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
  const open = () => state() !== "closed";
  return (
    <AlertDialog
      testID={props.testID ?? "confirm-dialog"}
      open={open()}
      title={props.title}
      description={props.description}
      confirmLabel={props.confirmLabel}
      cancelLabel={props.cancelLabel}
      destructive={props.destructive === true}
      onConfirm={() => {
        controller.dispatch({ type: "begin" });
        controller.dispatch({ type: "succeed" });
      }}
      onCancel={() => controller.dispatch({ type: "dismiss" })}
    />
  );
}
