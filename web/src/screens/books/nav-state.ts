// The primary list's collapsed state (issue #381 item 2, Fig 3).
//
// One device preference, kept under this build's own key (alpha: no old key is
// migrated). The list is expanded until the reader collapses it; the system
// bar's toggle then hides it entirely and restores it, and the choice survives
// a relaunch. A narrow desktop keeps the list open at its 168px floor (see
// `primaryNavNarrow`) instead of hiding every entry. A phone never reads the
// preference (its bar is the primary navigation there).
import { signal, Storage } from "nsh";

/** This build's key only. */
export const PRIMARY_NAV_COLLAPSED_STORAGE_KEY = "keel:shell:primary-nav-collapsed";

/** `null`: follow the viewport's default; `true` / `false`: the reader chose. */
export const primaryNavPreference = signal<boolean | null>(null);

let restored = false;

/** The drawn state: the reader's choice, expanded until they make one. */
export function primaryNavCollapsedNow(): boolean {
  return primaryNavPreference() === true;
}

/** Read the stored choice once per launch. Safe to call from more than one
 * shell; the first call wins. */
export function restorePrimaryNavCollapsed(): void {
  if (restored) return;
  restored = true;
  void (async () => {
    try {
      const stored = await Storage.getItem(PRIMARY_NAV_COLLAPSED_STORAGE_KEY);
      if (stored === "1" || stored === "0") primaryNavPreference.set(stored === "1");
    } catch {
      /* a host without storage keeps the automatic default */
    }
  })();
}

/** Commit the reader's choice and keep it for the next launch. */
export function setPrimaryNavCollapsed(next: boolean): void {
  primaryNavPreference.set(next);
  void Storage.setItem(PRIMARY_NAV_COLLAPSED_STORAGE_KEY, next ? "1" : "0").catch(() => {
    /* storage is a preference, never a correctness fact */
  });
}

/** Flip from whatever is drawn. */
export function togglePrimaryNavCollapsed(): void {
  setPrimaryNavCollapsed(!primaryNavCollapsedNow());
}
