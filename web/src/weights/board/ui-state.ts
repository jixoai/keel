// Board Weight transient UI state (issue #717, Keel-Weight).
//
// Every module-level value here is a *transient input* (a typed draft, a
// cursor index, a query bookkeeping token, the focus-scope flag), not a
// rendered face: the visible faces are derived by the board Weight machines
// (`web/src/weights/board/*.machine.ts`) through their controllers. The
// overlay open/closed flags and the open dialog are machine-owned
// (`overlay-state.ts`, `dialog-state.ts`), never signals here.
//
// The file lives inside `web/src/weights/board/` so the composition lint scans
// it honestly; each remaining signal carries the doctrine's sanctioned inline
// `allow-weight-bare-signal` exemption with its reason (docs/UI-COMPOSITION.md §6).
import { signal } from "nsh";
import type { BoardQuery } from "../../data/board";
import { filterSheet, resetOverlays } from "./overlay-state";
import { resetDialog } from "./dialog-state";

/** The NewTask sheet's fields. */
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskChannel = signal("");
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskText = signal("");
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskLabelKey = signal("");
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskLabelValue = signal("");
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskFor = signal<string | null>(null);
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskClaim = signal(false);
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskLease = signal(900);
// ui-composition: allow-weight-bare-signal transient new-task draft input; the visible face is the board.new-task machine state
export const newTaskNeeds = signal<string[]>([]);

/** The create-channel sheet's path draft and the pending channel switch. */
// ui-composition: allow-weight-bare-signal transient channel create draft; the sheet's open/closed face is the board.sheet machine state
export const newChannelPath = signal("");
// ui-composition: allow-weight-bare-signal transient queued channel switch payload; applied after the sheet closes (not a face)
export const channelSwitchPending = signal<string | null>(null);
// ui-composition: allow-weight-bare-signal transient channel rename draft; the rename sheet's face is the board.channel machine state
export const channelRenameDraft = signal("");
// ui-composition: allow-weight-bare-signal transient channel owner picker draft; the owners sheet's face is the board.channel machine state
export const channelOwnerDraft = signal("");

/** Automation creation sheets' drafts. */
// ui-composition: allow-weight-bare-signal transient watcher create draft; the sheet's open/closed face is the board.sheet machine state
export const newWatcherChannel = signal("");
// ui-composition: allow-weight-bare-signal transient watcher create draft; the sheet's open/closed face is the board.sheet machine state
export const newWatcherText = signal("");
// ui-composition: allow-weight-bare-signal transient watcher create draft; the sheet's open/closed face is the board.sheet machine state
export const newWatcherTypes = signal("message.posted");
// ui-composition: allow-weight-bare-signal transient schedule create draft; the sheet's open/closed face is the board.sheet machine state
export const newScheduleChannel = signal("");
// ui-composition: allow-weight-bare-signal transient schedule create draft; the sheet's open/closed face is the board.sheet machine state
export const newScheduleText = signal("");
// ui-composition: allow-weight-bare-signal transient schedule create draft; the sheet's open/closed face is the board.sheet machine state
export const newScheduleEvery = signal(3600);

/** Diagnostic count of live sheet Escape bindings (the terminal hint exposes it
 * as an accessibility value so the bind/unbind lifecycle is testable). */
// ui-composition: allow-weight-bare-signal diagnostic bind-count exposed to the terminal hint; not a rendered face
export const filterEscapeBindings = signal(0);
let escapeBindingCount = 0;
export const trackFilterEscape = (delta: 1 | -1): void => {
  escapeBindingCount = Math.max(0, escapeBindingCount + delta);
  filterEscapeBindings.set(escapeBindingCount);
};
/** The query to restore after the Filters sheet closes (transient restore
 * payload; the sheet's open/closed face is the board.sheet machine). */
// ui-composition: allow-weight-bare-signal transient Filters close restore payload; not a face
export const filterCloseQuery = signal<BoardQuery | null>(null);
/** The query the address held when the sheet opened. */
// ui-composition: allow-weight-bare-signal transient Filters open baseline payload; not a face
export const filterOpenQuery = signal<BoardQuery | null>(null);
/** The serialized queue search last delivered to the board runtime (slice B2).
 * Deliberately NOT cleared by `resetBoardUi()` (see the Work→Board Project link
 * regression note in git history). */
let queryNotice = "";
export const boardQueryNotice = (): string => queryNotice;
export const setBoardQueryNotice = (search: string): void => {
  queryNotice = search;
};

/** Close the Filters sheet while remembering the query to restore. */
export const requestFilterSheetClose = (query: BoardQuery): void => {
  if (!filterSheet.open()) return;
  if (filterCloseQuery() === null) filterCloseQuery.set(query);
  filterSheet.hide();
};

/** Read and clear the pending restore. */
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
/** Re-run the Project filter resolution (the Board filter's retry token). */
// ui-composition: allow-weight-bare-signal transient Project filter retry token; the resolver lives in the page route effect
export const projectFilterRetry = signal(0);
// ui-composition: allow-weight-bare-signal transient reply draft input; the composer's face is the board.composer machine state
export const replyDraft = signal("");
// ui-composition: allow-weight-bare-signal transient queue keyboard cursor index; rows and faces come from the board.queue machine
export const queueCursor = signal(0);

/** Dialog drafts. Module-level so a refresh keeps what the reader typed; the
 * dialog resets them when it opens for a new task/kind. */
// ui-composition: allow-weight-bare-signal transient complete-dialog draft input; the dialog face is the board.dialog machine state
export const completeResult = signal("");
// ui-composition: allow-weight-bare-signal transient fail-dialog draft input; the dialog face is the board.dialog machine state
export const failReason = signal("");
// ui-composition: allow-weight-bare-signal transient block-dialog draft input; the dialog face is the board.dialog machine state
export const blockKind = signal("needs_input");
// ui-composition: allow-weight-bare-signal transient block-dialog draft input; the dialog face is the board.dialog machine state
export const blockReason = signal("");
// ui-composition: allow-weight-bare-signal transient unblock-dialog draft input; the dialog face is the board.dialog machine state
export const unblockNote = signal("");
// ui-composition: allow-weight-bare-signal transient cancel-dialog draft input; the dialog face is the board.dialog machine state
export const cancelReason = signal("");
// ui-composition: allow-weight-bare-signal transient assign-dialog draft input; the dialog face is the board.dialog machine state
export const assignTarget = signal<string | null>(null);
// ui-composition: allow-weight-bare-signal transient needs-dialog draft input; the dialog face is the board.dialog machine state
export const needsQuery = signal("");
// ui-composition: allow-weight-bare-signal transient needs-dialog draft input; the dialog face is the board.dialog machine state
export const needsPicked = signal<string[]>([]);

export function resetBoardUi(): void {
  newTaskChannel.set("");
  newTaskText.set("");
  newTaskLabelKey.set("");
  newTaskLabelValue.set("");
  newTaskFor.set(null);
  newTaskClaim.set(false);
  newTaskLease.set(900);
  newTaskNeeds.set([]);
  newChannelPath.set("");
  channelSwitchPending.set(null);
  channelRenameDraft.set("");
  channelOwnerDraft.set("");
  newWatcherChannel.set("");
  newWatcherText.set("");
  newWatcherTypes.set("message.posted");
  newScheduleChannel.set("");
  newScheduleText.set("");
  newScheduleEvery.set(3600);
  filterCloseQuery.set(null);
  projectFilterRetry.set(0);
  replyDraft.set("");
  queueCursor.set(0);
  completeResult.set("");
  failReason.set("");
  blockKind.set("needs_input");
  blockReason.set("");
  unblockNote.set("");
  cancelReason.set("");
  assignTarget.set(null);
  needsQuery.set("");
  needsPicked.set([]);
  resetOverlays();
  resetDialog();
}

// ---- focus scope ----------------------------------------------------------
/** Whether the board surface owns the keyboard focus (set by `BoardSurface`'s
 * root focus events). Queue keys only fire while it is true, so a sibling
 * ChatView in the same engine keeps its own keys. */
// ui-composition: allow-weight-bare-signal transient focus-scope flag; not a rendered face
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
