// The board screens' shared UI state: one open dialog, the queue's cursor row,
// the reply draft and the two sheets. Module-level so a refresh does not throw
// away text the reader typed; `resetBoardUi()` runs when the route leaves.
import { signal } from "nsh";
import type { BoardQuery } from "./board";

/** The one task dialog open. `taskId` names the row; the task itself is read
 * live from the cache so the copy never freezes a stale title. */
export type BoardDialogKind =
  | "complete"
  | "fail"
  | "block"
  | "unblock"
  | "reopen"
  | "assign"
  | "needs"
  | "cancel"
  | "release"
  | "access"
  | "shortcuts";

export interface BoardDialogState {
  kind: BoardDialogKind;
  taskId?: string;
}

export const boardDialog = signal<BoardDialogState | null>(null);
export const newTaskOpen = signal(false);
/** The create-channel sheet. A fresh board has no channel to host a task, so
 * the zero-channel empty state opens this instead of dead-ending (issue #146). */
export const newChannelOpen = signal(false);
export const newChannelPath = signal("");
/** Channel management (issue #187): the list sheet, one rename draft and the
 * owner drawer. All are board.manage-gated in the page. */
export const channelManageOpen = signal(false);
/** The channel a sheet switch chose. The address moves after the sheet's
 * close has removed its history entry, not in the closing turn (review
 * P1-B). */
export const channelSwitchPending = signal<string | null>(null);
export const channelRenamePath = signal<string | null>(null);
export const channelRenameDraft = signal("");
export const channelOwnersPath = signal<string | null>(null);
export const channelOwnerDraft = signal("");
/** Automation creation sheets. */
export const newWatcherOpen = signal(false);
export const newWatcherChannel = signal("");
export const newWatcherText = signal("");
export const newWatcherTypes = signal("message.posted");
export const newScheduleOpen = signal(false);
export const newScheduleChannel = signal("");
export const newScheduleText = signal("");
export const newScheduleEvery = signal(3600);
export const filterSheetOpen = signal(false);
/** Diagnostic count of live sheet Escape bindings (the terminal hint exposes it
 * as an accessibility value so the bind/unbind lifecycle is testable). */
export const filterEscapeBindings = signal(0);
let escapeBindingCount = 0;
export const trackFilterEscape = (delta: 1 | -1): void => {
  escapeBindingCount = Math.max(0, escapeBindingCount + delta);
  filterEscapeBindings.set(escapeBindingCount);
};
/** The query to restore after the Filters sheet closes. NSH gives the sheet a
 * history entry and pops it on close; an address written while it was open can
 * be the entry that pop removes, which used to revert a filter chosen in the
 * sheet the moment Done/backdrop closed it. Every close path (the sheet's own
 * Escape/backdrop, the Done button and the page Escape) goes through
 * `requestFilterSheetClose`, so no path can skip the restore. */
export const filterCloseQuery = signal<BoardQuery | null>(null);
/** The query the address held when the sheet opened: the value the overlay's
 * history pop restores. The close restore only re-applies over that value, so a
 * filter the user picks right after closing is not overwritten. */
export const filterOpenQuery = signal<BoardQuery | null>(null);
/** The serialized queue search last delivered to the board runtime (slice B2).
 * `applyBoardQuery` notifies synchronously and `BoardSurface` observes
 * out-of-band `boardStore.query()` changes (a channel switch from the manage
 * sheet, an embed's `initialQuery`); sharing the last delivered search keeps
 * one change from firing two notifications.
 *
 * Deliberately NOT cleared by `resetBoardUi()`: the app route effect calls
 * `resetBoardUi()` on a task-id route change and then applies the parsed
 * query, and `BoardSurface`'s mount baseline writes the search it opens with.
 * Clearing it inside a reset makes the observation see a spurious change and
 * write the URL with the transient query — the Work→Board Project link
 * regression (work-navigation.test.tsx). Mount only (re)baselines it. */
let queryNotice = "";
export const boardQueryNotice = (): string => queryNotice;
export const setBoardQueryNotice = (search: string): void => {
  queryNotice = search;
};

/** Close the Filters sheet while remembering the query to restore. The first
 * close wins: a second close signal from the native overlay must not overwrite
 * the query with a value the overlay's history pop already reverted. */
export const requestFilterSheetClose = (query: BoardQuery): void => {
  if (!filterSheetOpen()) return;
  if (filterCloseQuery() === null) filterCloseQuery.set(query);
  filterSheetOpen.set(false);
};

/** Read and clear the pending restore (the sheet's `onClose` uses it after the
 * overlay's own history pop settles). */
export const takeFilterCloseQuery = (): BoardQuery | null => {
  const kept = filterCloseQuery();
  filterCloseQuery.set(null);
  return kept;
};
/** Read and clear the query the address had when the sheet opened. */
export const takeFilterOpenQuery = (): BoardQuery | null => {
  const opened = filterOpenQuery();
  filterOpenQuery.set(null);
  return opened;
};
/** Re-run the Project filter resolution (the Board filter's retry). The
 * resolver lives in the page's route effect; this token only asks it to read
 * again. */
export const projectFilterRetry = signal(0);
export const shortcutHelpOpen = signal(false);
export const moreSheetOpen = signal(false);
export const replyDraft = signal("");
export const queueCursor = signal(0);
export const accessSheetOpen = signal(false);
export const syncInboxOpen = signal<string | null>(null);
/** The tenant sync switch's disable confirmation (issue #197). Enabling needs
 * no dialog; disabling stops external send/receive, so it asks first. */
export const syncSwitchConfirm = signal(false);
export const scheduleCancelId = signal<string | null>(null);
export const watcherSheetId = signal<string | null>(null);

/** Dialog drafts. Module-level so a refresh keeps what the reader typed; the
 * dialog resets them when it opens for a new task/kind. */
export const completeResult = signal("");
export const failReason = signal("");
export const blockKind = signal("needs_input");
export const blockReason = signal("");
export const unblockNote = signal("");
export const cancelReason = signal("");
export const assignTarget = signal<string | null>(null);
export const needsQuery = signal("");
export const needsPicked = signal<string[]>([]);

/** The NewTask sheet's fields. */
export const newTaskChannel = signal("");
export const newTaskText = signal("");
export const newTaskLabelKey = signal("");
export const newTaskLabelValue = signal("");
export const newTaskFor = signal<string | null>(null);
export const newTaskClaim = signal(false);
export const newTaskLease = signal(900);
export const newTaskNeeds = signal<string[]>([]);

export function resetBoardUi(): void {
  boardDialog.set(null);
  newTaskOpen.set(false);
  newChannelOpen.set(false);
  newChannelPath.set("");
  channelManageOpen.set(false);
  channelSwitchPending.set(null);
  channelRenamePath.set(null);
  channelRenameDraft.set("");
  channelOwnersPath.set(null);
  channelOwnerDraft.set("");
  newWatcherOpen.set(false);
  newWatcherChannel.set("");
  newWatcherText.set("");
  newWatcherTypes.set("message.posted");
  newScheduleOpen.set(false);
  newScheduleChannel.set("");
  newScheduleText.set("");
  newScheduleEvery.set(3600);
  filterSheetOpen.set(false);
  filterCloseQuery.set(null);
  projectFilterRetry.set(0);
  shortcutHelpOpen.set(false);
  moreSheetOpen.set(false);
  replyDraft.set("");
  queueCursor.set(0);
  accessSheetOpen.set(false);
  syncInboxOpen.set(null);
  syncSwitchConfirm.set(false);
  scheduleCancelId.set(null);
  watcherSheetId.set(null);
  completeResult.set("");
  failReason.set("");
  blockKind.set("needs_input");
  blockReason.set("");
  unblockNote.set("");
  cancelReason.set("");
  assignTarget.set(null);
  needsQuery.set("");
  needsPicked.set([]);
  newTaskChannel.set("");
  newTaskText.set("");
  newTaskLabelKey.set("");
  newTaskLabelValue.set("");
  newTaskFor.set(null);
  newTaskClaim.set(false);
  newTaskLease.set(900);
  newTaskNeeds.set([]);
}

export const openDialog = (kind: BoardDialogKind, taskId?: string): void => {
  boardDialog.set(taskId ? { kind, taskId } : { kind });
};

export const closeDialog = (): void => boardDialog.set(null);

// ---- focus scope (moved from screens/board/queue.tsx for the board Weight) ----
/** Whether the board surface owns the keyboard focus (set by `BoardSurface`'s
 * root focus events). Queue keys only fire while it is true, so a sibling
 * ChatView in the same engine keeps its own keys. */
export const boardSurfaceFocused = signal(false);

let boardSurfaceFocus: (() => void) | null = null;
/** `BoardSurface` registers its focus entry here so the queue hint row can
 * put the keyboard focus back on the surface root. */
export const setBoardSurfaceFocusEntry = (entry: (() => void) | null): void => {
  boardSurfaceFocus = entry;
};
export const focusBoardSurface = (): void => {
  boardSurfaceFocus?.();
};
