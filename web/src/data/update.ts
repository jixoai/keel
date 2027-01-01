// The update surface's client model (Settings → About → 更新).
//
// The wire shape is the Go selfupdate.Status JSON. This module owns the
// defensive parser, the module-level signals the settings page reads, and the
// small operation state machine (check / apply-with-progress / save settings).
// The NSH-native adapter lives in update-nsh.ts; it returns the same shape.
import { signal } from "nsh";

export type UpdateChannel = "stable" | "alpha";

export type UpdateState =
  | "idle"
  | "checking"
  | "available"
  | "up-to-date"
  | "downloading"
  | "verifying"
  | "staging"
  | "installing"
  | "staged"
  | "restart-required"
  | "error";

export interface UpdateAsset {
  name: string;
  url?: string;
  size?: number;
}

export interface UpdateProgress {
  received: number;
  total?: number;
  percent: number;
}

export interface UpdateStatus {
  state: UpdateState;
  current: string;
  latest: string;
  channel: UpdateChannel;
  prerelease: boolean;
  notes: string;
  assets: UpdateAsset[];
  canInstall: boolean;
  updateAvailable: boolean;
  mirrorUrl: string;
  manifestUrl: string;
  progress: UpdateProgress | null;
  staged: boolean;
  installed: boolean;
  restartRequired: boolean;
  error: string;
  checkedAt: string | null;
}

/** The four routes the Keel local product exposes. */
export interface UpdateApi {
  updateStatus(): Promise<UpdateStatus>;
  checkUpdate(): Promise<UpdateStatus>;
  applyUpdate(): Promise<UpdateStatus>;
  saveUpdateSettings(settings: { mirrorUrl?: string; manifestUrl?: string; channel?: UpdateChannel }): Promise<UpdateStatus>;
}

const STATES: UpdateState[] = [
  "idle",
  "checking",
  "available",
  "up-to-date",
  "downloading",
  "verifying",
  "staging",
  "installing",
  "staged",
  "restart-required",
  "error",
];

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const text = (value: unknown): string => (typeof value === "string" ? value : "");
const bool = (value: unknown): boolean => value === true;
const count = (value: unknown): number =>
  typeof value === "number" && Number.isFinite(value) && value >= 0 ? Math.floor(value) : 0;

/** `unknown` → a status safe to render. Unknown states and malformed blocks
 * degrade to idle/empty instead of throwing. */
export function parseUpdateStatus(raw: unknown): UpdateStatus {
  const body = asRecord(raw);
  const state = STATES.includes(body.state as UpdateState) ? (body.state as UpdateState) : "idle";
  const assets: UpdateAsset[] = [];
  if (Array.isArray(body.assets)) {
    for (const entry of body.assets) {
      const asset = asRecord(entry);
      const name = text(asset.name);
      if (!name) continue;
      const item: UpdateAsset = { name };
      if (text(asset.url)) item.url = text(asset.url);
      const size = count(asset.size);
      if (size > 0) item.size = size;
      assets.push(item);
    }
  }
  const progressBody = body.progress ? asRecord(body.progress) : null;
  const progress =
    progressBody && (count(progressBody.received) > 0 || count(progressBody.percent) > 0)
      ? {
          received: count(progressBody.received),
          ...(count(progressBody.total) > 0 ? { total: count(progressBody.total) } : {}),
          percent: Math.min(100, count(progressBody.percent)),
        }
      : null;
  return {
    state,
    current: text(body.current),
    latest: text(body.latest),
    channel: body.channel === "alpha" ? "alpha" : "stable",
    prerelease: bool(body.prerelease),
    notes: text(body.notes),
    assets,
    canInstall: bool(body.canInstall),
    updateAvailable: bool(body.updateAvailable),
    mirrorUrl: text(body.mirrorUrl),
    manifestUrl: text(body.manifestUrl),
    progress,
    staged: bool(body.staged),
    installed: bool(body.installed),
    restartRequired: bool(body.restartRequired),
    error: text(body.error),
    checkedAt: text(body.checkedAt) || null,
  };
}

export const EMPTY_UPDATE_STATUS: UpdateStatus = parseUpdateStatus({});

/** Does this state mean the manager is still working? */
export function updateIsBusyState(status: UpdateStatus | null): boolean {
  if (!status) return false;
  return (
    status.state === "checking" ||
    status.state === "downloading" ||
    status.state === "verifying" ||
    status.state === "staging" ||
    status.state === "installing"
  );
}

/** Does this state require no more polling? */
export function updateIsSettled(status: UpdateStatus | null): boolean {
  if (!status) return true;
  return !updateIsBusyState(status);
}

/** The progress a client shows while downloading. A server-reported percent
 * wins; received/total is the fallback when the total is known. */
export function updateProgressPercent(status: UpdateStatus | null): number {
  if (!status?.progress) return 0;
  const progress = status.progress;
  if (progress.total && progress.total > 0) {
    return Math.max(0, Math.min(100, Math.round((progress.received / progress.total) * 100)));
  }
  return Math.max(0, Math.min(100, progress.percent));
}

/** Is this a prerelease version? The rule the Go manager applies to a tag:
 * a `-` after the optional leading `v` marks a prerelease (`0.41.0-alpha.2`).
 * The native adapter derives the status' `prerelease` from the version it
 * reports instead of assuming false. */
export function isPrereleaseVersion(version: string): boolean {
  return version.trim().replace(/^v/, "").includes("-");
}

/** One readable line for the version pair. */
export function updateVersionLine(status: UpdateStatus | null, fallbackCurrent: string): string {
  const current = status?.current || fallbackCurrent || "—";
  if (!status?.latest) return `当前版本 ${current}`;
  return `当前 ${current} → 最新 ${status.latest}`;
}

export const updateStatus = signal<UpdateStatus | null>(null);
export const updateBusy = signal(false);
export const updateError = signal<string | null>(null);
export const updateMirrorDraft = signal("");
export const updateManifestDraft = signal("");
/** The selected lane for the card. Session-scoped only: the NSH native
 * updater has no persistence API for a channel, so a native reload starts
 * back on `stable` even after a native session switched to `alpha` (the Keel
 * API path persists `channel` on the server in `update.json`). Keel has no
 * native `updater` block in `web/nsh.json` today, so the Keel API is the only
 * live path; see the README's known limitations. */
export const updateChannelDraft = signal<UpdateChannel>("stable");

/** Record a status answer and its editable mirror/manifest values. */
export function setUpdateStatus(raw: unknown): UpdateStatus {
  const parsed = parseUpdateStatus(raw);
  updateStatus.set(parsed);
  updateMirrorDraft.set(parsed.mirrorUrl);
  updateManifestDraft.set(parsed.manifestUrl);
  updateChannelDraft.set(parsed.channel);
  updateError.set(parsed.error || null);
  return parsed;
}

export function resetUpdateState(): void {
  updateStatus.set(null);
  updateBusy.set(false);
  updateError.set(null);
  updateMirrorDraft.set("");
  updateManifestDraft.set("");
  updateChannelDraft.set("stable");
}

function messageOf(error: unknown): string {
  if (error instanceof Error && error.message) return error.message;
  return String(error);
}

async function runOperation(api: UpdateApi, call: () => Promise<UpdateStatus>): Promise<UpdateStatus> {
  updateBusy.set(true);
  updateError.set(null);
  try {
    const status = setUpdateStatus(await call());
    if (status.state === "error" && status.error) updateError.set(status.error);
    return status;
  } catch (error) {
    updateError.set(messageOf(error));
    throw error;
  } finally {
    updateBusy.set(false);
  }
}

export function loadUpdateStatus(api: UpdateApi): Promise<UpdateStatus> {
  return runOperation(api, () => api.updateStatus());
}

export function checkForUpdates(api: UpdateApi): Promise<UpdateStatus> {
  return runOperation(api, () => api.checkUpdate());
}

/** The native adapter's sentinel `manifestUrl` (the updater reads the signed
 * `updater` block of nsh.json, there is no URL to edit). It is not a manifest
 * address and the Keel API's `ValidateManifestURL` rejects it (only absolute
 * URLs or empty pass, 400), so a save treats it as empty instead of sending
 * it. */
const NATIVE_MANIFEST_SENTINEL = "nsh";

/** The manifest draft to send in a PUT: trimmed; the native sentinel counts
 * as "no manifest" (empty string = default release page). */
export function manifestDraftForSave(raw: string): string {
  const trimmed = raw.trim();
  return trimmed === NATIVE_MANIFEST_SENTINEL ? "" : trimmed;
}

/** Save the two address fields and the channel as one settings write. Omitted
 * fields keep the server's current value. */
export function saveUpdateSettings(api: UpdateApi): Promise<UpdateStatus> {
  const mirror = updateMirrorDraft().trim();
  const manifest = manifestDraftForSave(updateManifestDraft());
  const channel = updateChannelDraft();
  return runOperation(api, () =>
    api.saveUpdateSettings({
      ...(mirror ? { mirrorUrl: mirror } : { mirrorUrl: "" }),
      ...(manifest ? { manifestUrl: manifest } : { manifestUrl: "" }),
      channel,
    }),
  );
}

/** Apply, polling the bounded progress snapshot while the request is in
 * flight. If the host exits to relaunch and the request drops after a poll saw
 * restart-required, that final state is the answer, not an error. */
export function applyKeelUpdate(
  api: UpdateApi,
  options?: { pollMs?: number; onStatus?: (status: UpdateStatus) => void },
): Promise<UpdateStatus> {
  const pollMs = options?.pollMs ?? 800;
  updateBusy.set(true);
  updateError.set(null);
  let last: UpdateStatus | null = updateStatus();
  let polling = true;
  let timer: ReturnType<typeof setTimeout> | null = null;
  const poll = async (): Promise<void> => {
    if (!polling) return;
    try {
      last = setUpdateStatus(await api.updateStatus());
      options?.onStatus?.(last);
    } catch {
      // The server may already be down for relaunch; the terminal status from
      // the last successful poll wins.
    }
    if (polling && !updateIsSettled(last)) {
      timer = setTimeout(() => void poll(), pollMs);
    }
  };
  timer = setTimeout(() => void poll(), pollMs);
  return (async () => {
    try {
      const status = setUpdateStatus(await api.applyUpdate());
      options?.onStatus?.(status);
      return status;
    } catch (error) {
      if (last?.restartRequired) return last;
      updateError.set(messageOf(error));
      throw error;
    } finally {
      polling = false;
      if (timer) clearTimeout(timer);
      updateBusy.set(false);
    }
  })();
}
