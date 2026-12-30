// The one confirmation the app asks: a page raises a question, the kit's
// `AlertDialog` draws it through the Dialog Weight (`confirm-dialog.tsx`),
// whose pure `dialog.machine.ts` owns the open/busy/failed/closed lifecycle.
// This file owns the *question*: title, description, the two labels and the
// one action. The question kind (closed / session delete / generic) is
// `books.confirm-question`'s state; the payloads are controller inputs in
// `weights/books/confirm-question-state`. Mounted once at the app root:
// `<DeleteDialog />`.
import { effect } from "nsh";
import { t } from "nsh/i18n";
import type { SessionSummary } from "../data/contract";
import { can } from "../data/permissions";
import { store } from "../data/store";
import { ConfirmDialogWeight } from "../weights/books/confirm-dialog";
import {
  cancelConfirm,
  confirmQuestionState,
  confirmRequest,
  deleteTarget,
  genericConfirmRequest,
  pendingDeleteId,
  requestConfirm,
  setDeleteRequest,
  setSessionDeleteTarget,
  type ConfirmRequest,
} from "../weights/books/confirm-question-state";

export type { ConfirmRequest };
export { cancelConfirm, confirmRequest, pendingDeleteId, requestConfirm };

/** The delete entry is owner-bound and needs `session.delete`. A row that
 * names another account as its owner is never deletable here. */
export function canDeleteSession(row: SessionSummary): boolean {
  if (!can("session.delete")) return false;
  if (!row.ownerAccountId) return row.sharedWithMe !== true;
  const me = store.identity()?.accountId;
  if (!me || row.ownerAccountId !== me) return false;
  return can("session.delete", { relation: "owner" });
}

/** The session delete instance — a list row's delete entry. */
export const requestDelete = (sessionId: string, title: string) => {
  setSessionDeleteTarget(
    { sessionId, title },
    {
      title: "删除会话？",
      description: `「${title}」及其消息将被删除，此操作不可撤销。`,
      confirmLabel: "删除",
      cancelLabel: "取消",
      destructive: true,
      onConfirm: () => {
        void store.deleteSession(sessionId);
      },
    },
  );
};

/** The one confirmation at the app root. The delete question (raised by
 * `requestDelete`) is the live path and keeps its original testID/labels; a
 * generic `requestConfirm` question renders through the same Weight. */
export function DeleteDialog() {
  effect(() => {
    // Subscribe to the question kind's machine state so the rendered dialog
    // re-renders when the question opens/changes.
    void confirmQuestionState();
  });
  const question = () => confirmQuestionState();
  const deleting = () => (question() === "session" ? deleteTarget() : null);
  const generic = () => (question() === "generic" ? genericConfirmRequest() : null);
  return (
    <ConfirmDialogWeight
      testID={question() === "session" ? "delete-session-dialog" : "confirm-dialog"}
      open={question() !== "closed"}
      title={question() === "session" ? t("workspace.delete.title") : (generic()?.title ?? "")}
      description={
        question() === "session"
          ? t("workspace.delete.description", { title: deleting()?.title ?? "" })
          : generic()?.description
      }
      confirmLabel={question() === "session" ? t("workspace.delete.confirm") : generic()?.confirmLabel}
      cancelLabel={question() === "session" ? t("workspace.delete.cancel") : (generic()?.cancelLabel ?? "取消")}
      destructive={question() === "session" || (generic()?.destructive ?? false)}
      onConfirm={() => {
        // Close first, then act: the question is answered before its action
        // runs, so an action that raises the next question (or fails) cannot
        // land behind a still-open previous dialog.
        const item = deleting();
        const request = generic();
        cancelConfirm();
        if (item) {
          void store.deleteSession(item.sessionId);
          return;
        }
        request?.onConfirm();
      }}
      onCancel={cancelConfirm}
    />
  );
}

/** Interim compatibility alias for the pending session delete (a list row
 * marks its own row while the question is up). */
export const deleteRequest: {
  (): { sessionId: string; title: string } | null;
  set: (value: null) => void;
} = Object.assign(() => deleteTarget(), {
  set: (value: null) => {
    if (value !== null) return;
    cancelConfirm();
  },
});
