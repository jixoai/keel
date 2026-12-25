// The primary list's collapsed preference (issue #381 item 2 → S2-A #528).
//
// One device preference, kept under this build's own key (alpha: no old key is
// migrated). NativeShell owns the sidebar's collapse behavior and snapshots
// `defaultCollapsed` once at mount, so the stored value MUST be read before
// the shell's first mount: `App.tsx` gates the product shell on
// `primaryNavPreferenceRestored()`.
//
// NativeShell (sg-v1.7.0) has no `onCollapsedChange`/controlled-collapsed
// prop, so a user toggle cannot be written back in S2-A. Initial restore is
// the supported path; the write-through gap is recorded as an upstream request
// in the slice report rather than faked with a custom toggle or sidebar.
import { signal, Storage } from "nsh";

/** This build's key only. */
export const PRIMARY_NAV_COLLAPSED_STORAGE_KEY = "keel:shell:primary-nav-collapsed";

/** `null`: no stored choice; `true` / `false`: the stored choice. */
export const primaryNavPreference = signal<boolean | null>(null);

/** True once the async Storage read settled (success or failure), so the
 * shell mounts with the real `defaultCollapsed` value on its first render. */
export const primaryNavPreferenceRestored = signal(false);

let restoration: Promise<void> | null = null;

/** The stored initial state: collapsed only when the reader stored `"1"`. */
export function primaryNavCollapsedNow(): boolean {
  return primaryNavPreference() === true;
}

/** Read the stored choice once per launch, before NativeShell's first mount.
 * Safe to call from more than one place; the first read is shared. */
export function restorePrimaryNavCollapsed(): Promise<void> {
  if (restoration) return restoration;
  restoration = (async () => {
    try {
      const stored = await Storage.getItem(PRIMARY_NAV_COLLAPSED_STORAGE_KEY);
      if (stored === "1" || stored === "0") primaryNavPreference.set(stored === "1");
    } catch {
      /* a host without storage keeps the expanded default */
    } finally {
      primaryNavPreferenceRestored.set(true);
    }
  })();
  return restoration;
}
