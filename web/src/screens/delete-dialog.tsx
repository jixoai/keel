// The one confirmation the app asks: a page raises a question, the kit's
// `AlertDialog` draws it through the Dialog Weight (`confirm-dialog.tsx`),
// whose pure `dialog.machine.ts` owns the open/busy/failed/closed lifecycle.
// This file owns the *question*: title, description, the two labels and the
// one action. Mounted once at the app root: `<DeleteDialog />`.
import { t } from "nsh/i18n";
import { signal } from "nsh";
import type { SessionSummary } from "../data/contract";
import { can } from "../data/permissions";
import { store } from "../data/store";
import { ConfirmDialogWeight } from "../weights/books/confirm-dialog";

/** One confirmation: the question, its explanation, the two labels (defaults
 * when absent) and the single action the confirm runs. */
export type ConfirmRequest = {
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  destructive: boolean;
  onConfirm: () => void;
};

/** The question a confirmation is showing, if any — the one source of truth
 * for the dialog. Every closer (confirm, cancel, Escape, backdrop) clears it. */
export const confirmRequest = signal<ConfirmRequest | null>(null);

/** The session a delete question is about, if any. Written by `requestDelete`
 * only, so every other question leaves it null. */
const sessionUnderConfirm = signal<{ sessionId: string; title: string } | null>(null);

/** The session a delete dialog is waiting on, if any. */
export const pendingDeleteId = () => sessionUnderConfirm()?.sessionId ?? null;

/** Ask the one confirmation. Each page brings its own action and its own
 * business: the dialog never knows what a confirm *does*, only that it closes
 * and then runs it. */
export const requestConfirm = (request: ConfirmRequest) => {
  sessionUnderConfirm.set(null);
  confirmRequest.set(request);
};

/** Dismiss without acting: the cancel button, Escape, the backdrop. */
export const cancelConfirm = () => {
  sessionUnderConfirm.set(null);
  confirmRequest.set(null);
};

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
  sessionUnderConfirm.set({ sessionId, title });
  confirmRequest.set({
    title: "删除会话？",
    description: `「${title}」及其消息将被删除，此操作不可撤销。`,
    confirmLabel: "删除",
    cancelLabel: "取消",
    destructive: true,
    onConfirm: () => {
      void store.deleteSession(sessionId);
    },
  });
};

/** The one confirmation at the app root. The delete question (raised by
 * `requestDelete`) is the live path and keeps its original testID/labels; a
 * generic `requestConfirm` question renders through the same Weight. */
export function DeleteDialog() {
  const deleting = () => sessionUnderConfirm();
  const generic = () => confirmRequest();
  return (
    <ConfirmDialogWeight
      testID={deleting() !== null ? "delete-session-dialog" : "confirm-dialog"}
      open={deleting() !== null || generic() !== null}
      title={deleting() !== null ? t("workspace.delete.title") : (generic()?.title ?? "")}
      description={
        deleting() !== null
          ? t("workspace.delete.description", { title: deleting()!.title })
          : generic()?.description
      }
      confirmLabel={deleting() !== null ? t("workspace.delete.confirm") : generic()?.confirmLabel}
      cancelLabel={deleting() !== null ? t("workspace.delete.cancel") : (generic()?.cancelLabel ?? "取消")}
      destructive={deleting() !== null || (generic()?.destructive ?? false)}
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
} = Object.assign(() => sessionUnderConfirm(), {
  set: (value: null) => {
    if (value !== null) return;
    cancelConfirm();
  },
});
