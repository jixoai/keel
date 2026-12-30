// App-root confirmation question seam (#717 misc lane). The two question
// payloads (owner-bound session delete and the generic requestConfirm
// question) are controller inputs; `confirm-question.machine` owns which
// question kind is visible, and `DeleteDialog` renders the `ConfirmDialogWeight`
// from that machine state.
import { attachSet, createDerivedWeightController, createWeightInput } from "../runtime";
import { machine, confirmQuestionStateOf, type ConfirmQuestionEvent, type ConfirmQuestionState } from "./confirm-question.machine";

export type ConfirmRequest = {
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive: boolean;
  onConfirm: () => void;
};

export interface SessionDeleteTarget {
  readonly sessionId: string;
  readonly title: string;
}

const sessionTarget = createWeightInput<SessionDeleteTarget | null>(null);
const genericTarget = createWeightInput<ConfirmRequest | null>(null);
const controller = createDerivedWeightController<ConfirmQuestionState, ConfirmQuestionEvent>(machine, () =>
  confirmQuestionStateOf({ hasSession: sessionTarget() !== null, hasGeneric: genericTarget() !== null }),
);

const sync = (): void => {
  controller.dispatch({
    type: "facts",
    facts: { hasSession: sessionTarget() !== null, hasGeneric: genericTarget() !== null },
  });
};

/** The confirmation's rendered face: closed / session / generic. */
export const confirmQuestionState = () => controller.state();

/** The session a delete question is about (only while the question is open). */
export const pendingDeleteId = () => sessionTarget()?.sessionId ?? null;

/** The session delete target payload, read by `DeleteDialog`. */
export const deleteTarget = () => sessionTarget();

/** The generic question payload, read by `DeleteDialog`. */
export const genericConfirmRequest = () => genericTarget();

/** The question a confirmation is showing, if any — the one source of truth
 * for generic questions. Every closer clears it. */
export const confirmRequest = attachSet(
  () => genericTarget(),
  (value: ConfirmRequest | null) => {
    if (value === null) {
      sessionTarget.set(null);
      genericTarget.set(null);
      controller.dispatch({ type: "cancel" });
      sync();
      return;
    }
    sessionTarget.set(null);
    genericTarget.set(value);
    controller.dispatch({ type: "open-generic" });
    sync();
  },
);

export const requestConfirm = (request: ConfirmRequest) => {
  sessionTarget.set(null);
  genericTarget.set(request);
  controller.dispatch({ type: "open-generic" });
  sync();
};

export const cancelConfirm = () => {
  sessionTarget.set(null);
  genericTarget.set(null);
  controller.dispatch({ type: "cancel" });
  sync();
};

export const setSessionDeleteTarget = (target: SessionDeleteTarget | null, request: ConfirmRequest | null): void => {
  sessionTarget.set(target);
  genericTarget.set(request);
  if (target !== null) controller.dispatch({ type: "open-session" });
  else if (request !== null) controller.dispatch({ type: "open-generic" });
  else controller.dispatch({ type: "cancel" });
  sync();
};

/** The session delete instance — a list row's delete entry. */
export const setDeleteRequest = (value: SessionDeleteTarget | null): void => {
  if (value === null) {
    cancelConfirm();
    return;
  }
  sessionTarget.set(value);
  sync();
};
