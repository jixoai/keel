// Machine-backed visibility stores for the board's overlay sheets (issue
// #717, Keel-Weight). Every overlay's open/closed face is a state of
// `sheet.machine` driven through a `createWeightController`; the component no
// longer holds a bare signal for it. Keyed overlays keep the row/channel key
// as payload next to the machine state (the state signal makes readers
// reactive; `key()` returns it only while open).
import { createWeightController } from "./runtime";
import { machine as sheetMachine, type BoardSheetEvent, type BoardSheetState } from "./sheet.machine";

export type SheetStore = {
  readonly open: () => boolean;
  readonly show: () => void;
  readonly hide: () => void;
};

export type KeyedSheetStore = {
  readonly open: () => boolean;
  readonly key: () => string | null;
  readonly show: (key: string) => void;
  readonly hide: () => void;
};

export function createSheetStore(): SheetStore {
  const controller = createWeightController<BoardSheetState, BoardSheetEvent>(sheetMachine);
  return {
    open: () => controller.state() === "open",
    show: () => {
      if (controller.state() === "closed") controller.dispatch({ type: "open" });
      else {
        // Re-open forces a reactive tick (the state signal only notifies on a
        // changed value); the machine still owns the state.
        controller.dispatch({ type: "close" });
        controller.dispatch({ type: "open" });
      }
    },
    hide: () => {
      if (controller.state() === "open") controller.dispatch({ type: "close" });
    },
  };
}

export function createKeyedSheetStore(): KeyedSheetStore {
  const controller = createWeightController<BoardSheetState, BoardSheetEvent>(sheetMachine);
  let payload: string | null = null;
  return {
    open: () => controller.state() === "open",
    key: () => (controller.state() === "open" ? payload : null),
    show: (next) => {
      if (controller.state() === "open") controller.dispatch({ type: "close" });
      payload = next;
      controller.dispatch({ type: "open" });
    },
    hide: () => {
      payload = null;
      if (controller.state() === "open") controller.dispatch({ type: "close" });
    },
  };
}

// One store per overlay (one board surface per engine).
export const newTaskSheet = createSheetStore();
export const newChannelSheet = createSheetStore();
export const channelManageSheet = createSheetStore();
export const filterSheet = createSheetStore();
export const newWatcherSheet = createSheetStore();
export const newScheduleSheet = createSheetStore();
export const syncSwitchConfirmSheet = createSheetStore();
export const syncInboxSheet = createKeyedSheetStore();
export const scheduleCancelSheet = createKeyedSheetStore();
export const watcherSheet = createKeyedSheetStore();
export const channelRenameSheet = createKeyedSheetStore();
export const channelOwnersSheet = createKeyedSheetStore();

export function resetOverlays(): void {
  for (const store of [
    newTaskSheet,
    newChannelSheet,
    channelManageSheet,
    filterSheet,
    newWatcherSheet,
    newScheduleSheet,
    syncSwitchConfirmSheet,
    syncInboxSheet,
    scheduleCancelSheet,
    watcherSheet,
    channelRenameSheet,
    channelOwnersSheet,
  ]) {
    store.hide();
  }
}
