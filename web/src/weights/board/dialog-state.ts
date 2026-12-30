// The one task dialog's open kind, owned by `dialog.machine` through a
// singleton controller (issue #717, Keel-Weight). `boardDialog()` reads the
// controller state (so it is reactive) and returns the dialog record; open /
// close / submit / settled / unavailable events drive the machine instead of
// assigning a module signal.
import { t } from "nsh/i18n";
import { boardStore } from "../../data/board";
import { createWeightController } from "./runtime";
import type { WeightStep } from "../types";
import {
  machine as dialogMachine,
  type BoardDialogEvent,
  type BoardDialogFacts,
  type BoardDialogKind,
  type BoardDialogState,
} from "./dialog.machine";

export type { BoardDialogKind };
export interface BoardDialogRecord {
  readonly kind: BoardDialogKind;
  readonly taskId?: string;
}

const controller = createWeightController<BoardDialogState, BoardDialogEvent>(dialogMachine, {
  open: () => {},
  close: () => {},
  submit: () => {},
  "flash-unavailable": () => boardStore.flash(t("board.task.actionUnavailable"), "warning"),
});
let record: BoardDialogRecord | null = null;

/** The one open dialog record, or null when closed. Reactive through the
 * machine controller's state. */
export function boardDialog(): BoardDialogRecord | null {
  // Read the machine state first: it is the reactive dependency every reader
  // (and the sync effect) subscribes to, even while no record is set yet.
  const state = controller.state();
  if (state === "closed" || record === null) return null;
  return record;
}

export function dialogState(): BoardDialogState {
  return controller.state();
}

export function dialogError(): string | undefined {
  return controller.error();
}

export function openDialog(kind: BoardDialogKind, taskId?: string): void {
  if (controller.state() === "submitting") return;
  const next = taskId ? { kind, taskId } : { kind };
  const previous = record;
  record = next;
  const step = controller.dispatch({ type: "open", kind, taskId });
  if (step.error !== undefined) record = previous;
}

export function closeDialog(): void {
  if (controller.state() === "closed" || controller.state() === "submitting") return;
  record = null;
  controller.dispatch({ type: "close" });
}

/** A submit was accepted: dispatch the machine's submit event. */
export function submitDialog(): WeightStep<BoardDialogState> {
  return controller.dispatch({ type: "submit" });
}

/** The in-flight submit succeeded: the dialog closes. */
export function dialogSubmitted(): void {
  record = null;
  if (controller.state() === "submitting") controller.dispatch({ type: "submitted" });
  else controller.dispatch({ type: "reset" });
}

/** The in-flight submit failed: show the submit-error face. */
export function dialogFailed(): void {
  if (controller.state() === "submitting") controller.dispatch({ type: "failed" });
}

/** The submit requires a move the server no longer offers. */
export function dialogUnavailable(): void {
  controller.dispatch({ type: "unavailable" });
}

/** Feed the live facts (kind/inFlight/failed/unavailable) into the machine.
 * A settling submit's transient facts (neither in flight nor failed nor
 * unavailable) do not reopen the kind face: `dialogSubmitted` / `dialogFailed`
 * decide the settled state. */
export function dialogSyncFacts(facts: BoardDialogFacts): void {
  if (controller.state() === "submitting" && !facts.inFlight && !facts.failed && !facts.unavailable) return;
  controller.dispatch({ type: "facts", facts });
}

/** Reset the singleton on route leave / readOnly transition. */
export function resetDialog(): void {
  record = null;
  controller.dispatch({ type: "reset" });
}
