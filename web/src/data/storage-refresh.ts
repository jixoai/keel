// The Settings › Storage section's refresh schedule (change
// keel-storage-mounts, Slice 7 UI).
//
// There is no storage SSE route in this slice (it lands later), so the section
// polls while it is open and the app is in use. Everything here is scheduling
// only: the read itself is `store.refreshStorage()` (one coalesced function),
// and swapping this scheduler for an SSE subscription later touches this file
// and its caller, nothing else.
//
// Rules:
//   - a poll tick while the app is not `lifecycle() === "active"` is skipped
//     (a hidden page does not hammer the deployment);
//   - the page re-reads when the app comes back to the foreground, and after a
//     system wake (`wakeCount()`), because timers and connections may not have
//     survived either;
//   - the section's own entry load is the settings page's load (so the harness
//     can mount the section alone and load explicitly).
import { cleanup, effect, lifecycle, wakeCount } from "nsh";
import { store } from "./store";

/** How often the open section re-reads the topology. */
export const STORAGE_POLL_MS = 10_000;

/** The last lifecycle word the scheduler saw. Module-level so a remount does
 * not treat its first render as "returned to the foreground". */
let lastLifecycle: string | null = null;

/** Install the schedule. Called once from the section's render (NSH effects
 * run on mount and stop with the component). */
export function useStorageAutoRefresh(): void {
  // Foreground return: re-read once, not on the first mount (the entry load
  // already covers that).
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

  // The poll. One interval for the section's life; a tick outside the
  // foreground is a no-op.
  effect(() => {
    const timer = setInterval(() => {
      if (lifecycle() !== "active") return;
      void store.refreshStorage();
    }, STORAGE_POLL_MS);
    cleanup(() => clearInterval(timer));
  });
}
