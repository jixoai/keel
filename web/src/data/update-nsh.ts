// Thin NSH-native update adapter.
//
// `nsh/updater` can only replace an app packaged by NSH itself: it reads the
// `updater` block of nsh.json, verifies a signed manifest and swaps the NSH
// app/package. Keel's desktop app today is a Go .app, so the native updater
// cannot replace it. This adapter is therefore used only when the code runs in
// a native NSH host whose app actually declares an updater; everywhere else
// the settings page falls back to Keel's own /v1/settings/update API.
//
// The module is imported dynamically, behind the `nsh/desktop` availability
// guard, so the web build never evaluates an NSH-only module.
import { isAvailable as desktopAvailable } from "nsh/desktop";
import { parseUpdateStatus, type UpdateProgress, type UpdateStatus } from "./update";

interface NshShellInfo {
  version?: string | null;
  build?: number | null;
  nshVersion: string;
  packages: boolean;
}

interface NshAppUpdate {
  version: string;
  notes?: string | null;
  url: string;
  canInstall: boolean;
  shell: boolean;
}

interface NshUpdaterModule {
  shellInfo(): NshShellInfo;
  checkForUpdate(options?: { locale?: string | null }): Promise<NshAppUpdate | null>;
  downloadUpdate(onProgress?: ((progress: { received: number; total?: number | null }) => void) | null): Promise<void>;
  installAndRestart(): Promise<void>;
}

let loaded: NshUpdaterModule | null | undefined;
let lastCheck: UpdateStatus | null = null;

async function loadNshUpdater(): Promise<NshUpdaterModule | null> {
  if (!desktopAvailable) return null;
  if (loaded !== undefined) return loaded;
  try {
    loaded = (await import("nsh/updater")) as unknown as NshUpdaterModule;
  } catch {
    loaded = null;
  }
  return loaded;
}

function baseStatus(current: string): UpdateStatus {
  return {
    state: "idle",
    current,
    latest: "",
    channel: "stable",
    prerelease: false,
    notes: "",
    assets: [],
    canInstall: false,
    updateAvailable: false,
    mirrorUrl: "",
    manifestUrl: "nsh",
    progress: null,
    staged: false,
    installed: false,
    restartRequired: false,
    error: "",
    checkedAt: null,
  };
}

/** Is a native NSH updater in charge here? False on the web, in a terminal,
 * and in an NSH app without an `updater` declaration (which is Keel today). */
export async function nshUpdaterAvailable(): Promise<boolean> {
  const mod = await loadNshUpdater();
  if (!mod) return false;
  try {
    const shell = mod.shellInfo();
    return !!shell?.version;
  } catch {
    return false;
  }
}

/** Check through nsh/updater. `null` means "not an NSH-updatable app"; the
 * caller then uses the Keel API. A genuine check failure rejects so the page
 * can show it instead of pretending the app is current. */
export async function nshCheckForUpdate(): Promise<UpdateStatus | null> {
  const mod = await loadNshUpdater();
  if (!mod) return null;
  const shell = mod.shellInfo();
  if (!shell?.version) return null;
  const update = await mod.checkForUpdate({ locale: "zh-CN" });
  if (!update) {
    lastCheck = { ...baseStatus(shell.version), state: "up-to-date", latest: shell.version };
    return lastCheck;
  }
  lastCheck = {
    ...baseStatus(shell.version),
    state: "available",
    latest: update.version,
    notes: update.notes ?? "",
    canInstall: update.canInstall,
    updateAvailable: true,
  };
  return lastCheck;
}

/** Load the native status for the About card; up-to-date is the safe initial
 * answer when NSH has no pending update. */
export async function nshUpdateStatus(): Promise<UpdateStatus | null> {
  try {
    return await nshCheckForUpdate();
  } catch {
    return null;
  }
}

/** Download through nsh/updater and restart into it. The promise normally
 * never resolves (the app exits); the terminal status is restart-required. */
export async function nshApplyUpdate(onProgress?: (progress: UpdateProgress) => void): Promise<UpdateStatus> {
  const mod = await loadNshUpdater();
  if (!mod) throw new Error("nsh/updater is unavailable on this host");
  const status = lastCheck ?? (await nshCheckForUpdate());
  if (!status) throw new Error("this app is not packaged by NSH; use the Keel update API");
  if (status.updateAvailable && !status.canInstall) {
    throw new Error("NSH cannot install this update here; open the release URL by hand");
  }
  await mod.downloadUpdate((progress) => {
    onProgress?.({
      received: progress.received,
      ...(progress.total ? { total: progress.total } : {}),
      percent:
        progress.total && progress.total > 0
          ? Math.min(100, Math.round((progress.received / progress.total) * 100))
          : 0,
    });
  });
  try {
    await mod.installAndRestart();
  } catch {
    // The app was replaced but the restart request can fail at the very end;
    // the update is still installed, so report restart-required.
  }
  return {
    ...status,
    state: "restart-required",
    staged: true,
    installed: true,
    restartRequired: true,
    latest: status.latest || status.current,
  };
}

/** Parse a status coming back from the adapter for the shared store. */
export function nshStatus(raw: unknown): UpdateStatus {
  return parseUpdateStatus(raw);
}
