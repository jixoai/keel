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
  updateChannelDraft,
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

/** A failed save leaves the stored channel where it was: restore the visible
 * draft from the last known status so the card does not claim a lane the
 * host did not accept. */
function restoreChannelDraft(): void {
  updateChannelDraft.set(updateStatus()?.channel ?? "stable");
}

/** Load the update status once the permission answer arrives. A native NSH
 * host with an `updater` declaration wins; every other host uses the Keel
 * API. The native check asks for the channel the card last showed. */
export async function loadUpdateCard(native: UpdateNativeFlag): Promise<void> {
  try {
    const usesNative = await nshUpdaterAvailable();
    native.set(usesNative);
    if (usesNative) {
      const nativeStatus = await nshUpdateStatus(updateChannelDraft());
      if (nativeStatus) {
        setUpdateStatus(nativeStatus);
        return;
      }
      // `nshUpdateStatus` answered null (the native check failed or the host
      // stopped declaring an updater): the native flag must not stay on, or
      // the later check/save would keep taking the dead native path.
      native.set(false);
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
    const channel = updateChannelDraft();
    void (async () => {
      try {
        const nativeStatus = await nshCheckForUpdate(channel);
        if (nativeStatus) {
          setUpdateStatus(nativeStatus);
          return;
        }
        native.set(false);
        restoreChannelDraft();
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
    restoreChannelDraft();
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

/** Save the mirror/manifest drafts and the channel, then re-check.
 *
 * The native adapter has no mirror/manifest write (its source is the signed
 * `updater` block of nsh.json), but it does own the channel: a native save
 * runs the check for the selected lane and records its answer instead of
 * swallowing the switch. A null native check (the app stopped declaring an
 * `updater`) falls back to the Keel API like `checkUpdateCard`. */
export function saveUpdateCardSettings(native: UpdateNativeFlag): void {
  if (native.get()) {
    updateBusy.set(true);
    updateError.set(null);
    const channel = updateChannelDraft();
    void (async () => {
      try {
        const nativeStatus = await nshCheckForUpdate(channel);
        if (nativeStatus) {
          setUpdateStatus(nativeStatus);
          return;
        }
        native.set(false);
        // No native updater after all: persist the selected lane through the
        // Keel API (the draft is the user's intended channel) and re-check.
        await saveUpdateSettings(store.updateApi());
        await checkForUpdates(store.updateApi());
      } catch (error) {
        updateError.set(errorMessageOf(error));
        restoreChannelDraft();
      } finally {
        updateBusy.set(false);
      }
    })();
    return;
  }
  void saveUpdateSettings(store.updateApi())
    .then(() => checkForUpdates(store.updateApi()))
    .catch(() => {
      /* the update store records the readable message */
      restoreChannelDraft();
    });
}
