// The Settings › 更新 card's operations (issue #717). The card's UI and its
// state (including the native-updater capability fact and the advanced
// disclosure) are the SettingsUpdateWeight; this data module holds no signals
// and only runs the real host/Keel operations the Weight's port invokes.
import { errorMessageOf } from "./http";
import { store } from "./store";
import {
  applyKeelUpdate,
  checkForUpdates,
  loadUpdateStatus,
  saveUpdateSettings,
  setUpdateStatus,
  updateBusy,
  updateError,
  updateStatus,
} from "./update";
import {
  nshApplyUpdate,
  nshCheckForUpdate,
  nshUpdateStatus,
  nshUpdaterAvailable,
} from "./update-nsh";

/** Controller-owned capability flag: whether the native NSH updater is in
 * charge (a native host whose app declares `updater`). The Keel API is the
 * fallback everywhere else. */
export interface UpdateNativeFlag {
  readonly get: () => boolean;
  readonly set: (value: boolean) => void;
}

/** Load the update status once the permission answer arrives. A native NSH
 * host with an `updater` declaration wins; every other host uses the Keel
 * API. */
export async function loadUpdateCard(native: UpdateNativeFlag): Promise<void> {
  try {
    const usesNative = await nshUpdaterAvailable();
    native.set(usesNative);
    if (usesNative) {
      const nativeStatus = await nshUpdateStatus();
      if (nativeStatus) {
        setUpdateStatus(nativeStatus);
        return;
      }
    }
    await loadUpdateStatus(store.updateApi());
  } catch (error) {
    updateError.set(errorMessageOf(error));
  }
}

/** Check for a new release (native updater when present, else the Keel API). */
export function checkUpdateCard(native: UpdateNativeFlag): void {
  if (native.get()) {
    updateBusy.set(true);
    updateError.set(null);
    void (async () => {
      try {
        const nativeStatus = await nshCheckForUpdate();
        if (nativeStatus) {
          setUpdateStatus(nativeStatus);
          return;
        }
        native.set(false);
        await checkForUpdates(store.updateApi());
      } catch (error) {
        updateError.set(errorMessageOf(error));
      } finally {
        updateBusy.set(false);
      }
    })();
    return;
  }
  void checkForUpdates(store.updateApi()).catch(() => {
    /* the update store records the readable message */
  });
}

/** Download and install the available release. */
export function installUpdateCard(native: UpdateNativeFlag): void {
  if (native.get()) {
    updateBusy.set(true);
    updateError.set(null);
    void (async () => {
      try {
        const current = updateStatus();
        if (current) {
          updateStatus.set({ ...current, state: "downloading", progress: { received: 0, percent: 0 } });
        }
        const nativeStatus = await nshApplyUpdate((progress) => {
          const now = updateStatus();
          if (now) updateStatus.set({ ...now, state: "downloading", progress });
        });
        setUpdateStatus(nativeStatus);
      } catch (error) {
        updateError.set(errorMessageOf(error));
      } finally {
        updateBusy.set(false);
      }
    })();
    return;
  }
  void applyKeelUpdate(store.updateApi()).catch(() => {
    /* the update store records the readable message */
  });
}

/** Save the mirror/manifest drafts and re-check. */
export function saveUpdateCardSettings(native: UpdateNativeFlag): void {
  if (native.get()) return;
  void saveUpdateSettings(store.updateApi())
    .then(() => checkForUpdates(store.updateApi()))
    .catch(() => {
      /* the update store records the readable message */
    });
}
