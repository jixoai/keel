// The Settings › Storage section's refresh schedule (change
// keel-storage-mounts, Slice 7 UI + the SSE tail).
//
// Two ways to keep the page current, in preference order:
//
//   1. the SSE tail (`GET /v1/storage/events`): one stream while the section is
//      visible. A `snapshot` frame applies the projections directly; a
//      `storage` fact re-reads them through the one coalesced
//      `store.refreshStorage()`. The facts only say *what moved*, so the page
//      never draws a row from an event.
//   2. the fallback read schedule (10s while the app is `active`): the fallback
//      for a deployment that reports no `storage.events`, refuses the tail
//      (403), or whose stream keeps failing. While the stream is live the
//      scheduled read does not run.
//
// Scheduling only: the read is `store.refreshStorage()` and the stream is
// `store.storageStream()`, both isolated in the store. The rules:
//   - while the app is not `lifecycle() === "active"` the stream is closed and
//     the fallback read skipped (a hidden page does not hold a server
//     subscription or hammer the deployment);
//   - the page re-reads when the app comes back to the foreground and after a
//     system wake (`wakeCount()`), because timers and connections may not have
//     survived either;
//   - the section's own entry load is this file's `loadStorageSection` (the
//     settings page calls it too), so mounting the section standalone works.
import { cleanup, effect, lifecycle, wakeCount } from "nsh";
import { can } from "./capabilities";
import { store } from "./store";
import type { StorageStreamOfflineReason } from "./storage-admin";

/** How often the open section schedules a fallback topology read. */
export const STORAGE_POLL_MS = 10_000;

/** The last lifecycle word the scheduler saw. Module-level so a remount does
 * not treat its first render as "returned to the foreground". */
let lastLifecycle: string | null = null;

/** The open stream's stop function; `null` when the tail is not running. A
 * second install (a remount) stops the previous stream first. */
let streamStop: (() => void) | null = null;

const visible = (): boolean => lifecycle() === "active";

/** Should this page tail the topology? Three facts decide it, passed in so the
 * rule is pure and testable:
 *   - the page is visible (a hidden page never holds a subscription);
 *   - the deployment advertises `storage.events` (super-admin and both halves
 *     of the seam);
 *   - the stream has not already given up this visit (`offline`: a 403, an
 *     unwired deployment, or the bounded retries spent). */
export function storageStreamWanted(visible: boolean, eventsOn: boolean, gaveUp: boolean): boolean {
  return visible && eventsOn && !gaveUp;
}

/** Start the tail if the deployment serves it; stop it otherwise. Idempotent —
 * a scheduler tick can call this on every render without leaking a stream. */
function syncStream(): void {
  const wanted = storageStreamWanted(
    visible(),
    can("storage.events"),
    store.storageStreamOffline() !== null,
  );
  if (wanted && streamStop === null) {
    streamStop = store.storageStream();
    return;
  }
  if (!wanted && streamStop !== null) {
    streamStop();
    streamStop = null;
  }
}

/** Install the schedule. Called once from the section's render (NSH effects
 * run on mount and stop with the component). */
export function useStorageAutoRefresh(): void {
  // Foreground return: re-read once, not on the first mount (the entry load
  // already covers that). The tail itself is opened/closed by the visibility
  // effect below, which also reads `lifecycle()`.
  effect(() => {
    const state = lifecycle();
    const previous = lastLifecycle;
    lastLifecycle = state;
    if (state !== "active" || previous === null || previous === "active") return;
    void store.refreshStorage();
  });

  // A wake may have outlived the connection/timers: read again.
  effect(() => {
    const wakes = wakeCount();
    if (wakes > 0) void store.refreshStorage();
  });

  // The tail, opened once the deployment has told us it serves it
  // (`storage.events`) and the section is visible. The effect re-runs on the
  // capability, the visibility and the stream's offline verdict, so a hidden
  // page never holds a subscription and a stream that gave up stays down; reads continue on fallback.
  effect(() => {
    const eventsOn = can("storage.events");
    const offline = store.storageStreamOffline();
    const state = lifecycle();
    void eventsOn;
    void offline;
    void state;
    syncStream();
  });

  // The fallback read schedule. One interval for the section's life; a tick outside the
  // foreground is a no-op, and a tick while the tail is live is skipped (the
  // stream already pushes every change).
  effect(() => {
    const timer = setInterval(() => {
      if (!visible()) return;
      if (store.storageLive()) return;
      void store.refreshStorage();
    }, STORAGE_POLL_MS);
    cleanup(() => clearInterval(timer));
  });

  // The section unmounts: close the stream so the deployment's subscription
  // slot is released immediately, not when the browser collects it.
  cleanup(() => {
    if (streamStop === null) return;
    streamStop();
    streamStop = null;
  });
}

/** The section's entry load: one coalesced read of mounts + engines + bindings
 * (the settings page calls this when the section opens).
 *
 * A transient give-up is cleared here so re-opening the page tries the tail
 * again. A `permission`/`unsupported` verdict is a deployment/caller fact that
 * will not change within the session: those stay off and scheduled reads keep
 * the page current. */
export function loadStorageSection(): void {
  if (entryLoadClears(store.storageStreamOffline())) store.storageStreamOffline.set(null);
  void store.refreshStorage();
}

/** Does the section's entry load clear this offline verdict? Only the retry
 * budget's own `failed` is worth another attempt. */
export function entryLoadClears(reason: StorageStreamOfflineReason | null): boolean {
  return reason === "failed";
}

/** Tests/evidence: forget the scheduler's module-level state. */
export function resetStorageSchedulerForTest(): void {
  lastLifecycle = null;
  if (streamStop !== null) {
    streamStop();
    streamStop = null;
  }
}
