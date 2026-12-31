// The update client model: parser, progress math and the small operation
// state machine the Settings → About card drives.
import { expect, test } from "nsh/test";
import {
  applyKeelUpdate,
  checkForUpdates,
  parseUpdateStatus,
  resetUpdateState,
  saveUpdateSettings,
  setUpdateStatus,
  updateBusy,
  updateChannelDraft,
  updateError,
  updateIsBusyState,
  updateIsSettled,
  updateManifestDraft,
  updateMirrorDraft,
  updateProgressPercent,
  updateStatus,
  updateVersionLine,
  type UpdateApi,
  type UpdateStatus,
} from "./update";

const statusOf = (overrides: Partial<UpdateStatus> = {}): UpdateStatus => ({
  ...parseUpdateStatus({}),
  ...overrides,
});

class FakeUpdateApi implements UpdateApi {
  calls: string[] = [];
  status: UpdateStatus = statusOf({ state: "idle", current: "0.7.1" });
  checked: UpdateStatus = statusOf({
    state: "available",
    current: "0.7.1",
    latest: "0.8.0",
    notes: "release notes",
    canInstall: true,
    updateAvailable: true,
    mirrorUrl: "https://gh-proxy.com",
    manifestUrl: "https://example.com/latest.json",
  });
  applied: UpdateStatus = statusOf({
    state: "restart-required",
    current: "0.7.1",
    latest: "0.8.0",
    canInstall: true,
    updateAvailable: true,
    staged: true,
    installed: true,
    restartRequired: true,
    progress: { received: 10, total: 10, percent: 100 },
  });
  saved: { mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }[] = [];
  progressCalls = 0;

  async updateStatus(): Promise<UpdateStatus> {
    this.calls.push("status");
    this.progressCalls += 1;
    return this.status;
  }

  async checkUpdate(): Promise<UpdateStatus> {
    this.calls.push("check");
    return this.checked;
  }

  async applyUpdate(): Promise<UpdateStatus> {
    this.calls.push("apply");
    return this.applied;
  }

  async saveUpdateSettings(settings: { mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }): Promise<UpdateStatus> {
    this.calls.push("save");
    this.saved.push(settings);
    return statusOf({
      state: "idle",
      current: "0.7.1",
      mirrorUrl: settings.mirrorUrl ?? "",
      manifestUrl: settings.manifestUrl ?? "",
      channel: settings.channel === "alpha" ? "alpha" : "stable",
    });
  }
}

test("parseUpdateStatus: malformed documents degrade to idle and drop bad rows", () => {
  resetUpdateState();
  const empty = parseUpdateStatus({ state: "flying", assets: "nope", progress: { percent: -8 } });
  expect(empty.state).toBe("idle");
  expect(empty.current).toBe("");
  expect(empty.assets).toEqual([]);
  expect(empty.progress).toBe(null);

  const parsed = parseUpdateStatus({
    state: "available",
    current: " 0.7.1 ",
    latest: "0.8.0",
    notes: "notes",
    updateAvailable: true,
    canInstall: true,
    assets: [
      { name: "keel.tar.gz", url: "https://example.com/keel.tar.gz", size: 42.9 },
      { name: "" },
      { name: 7 },
    ],
    progress: { received: 5, total: 10, percent: 150 },
  });
  expect(parsed.state).toBe("available");
  expect(parsed.current).toBe(" 0.7.1 ");
  expect(parsed.assets).toEqual([{ name: "keel.tar.gz", url: "https://example.com/keel.tar.gz", size: 42 }]);
  expect(parsed.progress).toEqual({ received: 5, total: 10, percent: 100 });
});

test("progress and status helpers: percent, busy and version line", () => {
  const downloading = statusOf({ state: "downloading", current: "1.0.0", progress: { received: 25, total: 100, percent: 25 } });
  expect(updateProgressPercent(downloading)).toBe(25);
  expect(updateIsBusyState(downloading)).toBe(true);
  expect(updateIsSettled(downloading)).toBe(false);
  const available = statusOf({ state: "available", current: "1.0.0", latest: "1.1.0" });
  expect(updateIsSettled(available)).toBe(true);
  expect(updateVersionLine(available, "9.9.9")).toBe("当前 1.0.0 → 最新 1.1.0");
  expect(updateVersionLine(null, "9.9.9")).toBe("当前版本 9.9.9");
});

test("checkForUpdates records the status, notes, mirror and clears busy", async () => {
  resetUpdateState();
  const api = new FakeUpdateApi();
  const status = await checkForUpdates(api);
  expect(status.state).toBe("available");
  expect(updateStatus()?.latest).toBe("0.8.0");
  expect(updateStatus()?.notes).toBe("release notes");
  expect(updateMirrorDraft()).toBe("https://gh-proxy.com");
  expect(updateManifestDraft()).toBe("https://example.com/latest.json");
  expect(updateBusy()).toBe(false);
  expect(updateError()).toBe(null);
  expect(api.calls).toEqual(["check"]);
});

test("saveUpdateSettings sends the drafts and records the answer", async () => {
  resetUpdateState();
  const api = new FakeUpdateApi();
  updateMirrorDraft.set("https://gh-proxy.com/");
  updateManifestDraft.set("https://example.com/custom.json");
  await saveUpdateSettings(api);
  expect(api.saved).toEqual([{ mirrorUrl: "https://gh-proxy.com/", manifestUrl: "https://example.com/custom.json", channel: "stable" }]);
  expect(updateStatus()?.mirrorUrl).toBe("https://gh-proxy.com/");
  expect(updateBusy()).toBe(false);

  // Clearing both fields is the explicit "back to direct/default" write.
  updateMirrorDraft.set("");
  updateManifestDraft.set("");
  await saveUpdateSettings(api);
  expect(api.saved[1]).toMatchObject({ mirrorUrl: "", manifestUrl: "" });
});

test("applyKeelUpdate polls progress and ends at restart-required", async () => {
  resetUpdateState();
  const api = new FakeUpdateApi();
  api.status = statusOf({
    state: "downloading",
    current: "0.7.1",
    latest: "0.8.0",
    canInstall: true,
    updateAvailable: true,
    progress: { received: 5, total: 10, percent: 50 },
  });
  const status = await applyKeelUpdate(api, { pollMs: 1 });
  expect(status.state).toBe("restart-required");
  expect(status.installed).toBe(true);
  expect(status.restartRequired).toBe(true);
  expect(updateStatus()?.state).toBe("restart-required");
  expect(updateBusy()).toBe(false);
  expect(updateError()).toBe(null);
  expect(api.calls).toContain("apply");
});

test("applyKeelUpdate keeps the last restart-required status when the request drops", async () => {
  resetUpdateState();
  const api = new FakeUpdateApi();
  api.status = statusOf({
    state: "restart-required",
    current: "0.7.1",
    latest: "0.8.0",
    installed: true,
    restartRequired: true,
  });
  let polls = 0;
  api.updateStatus = async () => {
    polls += 1;
    return api.status;
  };
  api.applyUpdate = async () => {
    // Let the poll observe restart-required, then model the host exit: the
    // apply request itself never answers.
    await new Promise((resolve) => setTimeout(resolve, 10));
    throw new Error("connection closed");
  };
  const status = await applyKeelUpdate(api, { pollMs: 1 });
  expect(polls).toBeGreaterThan(0);
  expect(status.state).toBe("restart-required");
  expect(updateError()).toBe(null);
  expect(updateBusy()).toBe(false);
});

test("applyKeelUpdate reports a genuine failure", async () => {
  resetUpdateState();
  const api = new FakeUpdateApi();
  api.applyUpdate = async () => {
    throw new Error("download failed");
  };
  let failed = false;
  try {
    await applyKeelUpdate(api, { pollMs: 1000 });
  } catch {
    failed = true;
  }
  expect(failed).toBe(true);
  expect(updateError()).toBe("download failed");
  expect(updateBusy()).toBe(false);
});

test("setUpdateStatus clears the prior error and fills drafts", () => {
  resetUpdateState();
  updateError.set("old");
  const parsed = setUpdateStatus({
    state: "idle",
    current: "0.7.1",
    mirrorUrl: "https://gh-proxy.com",
    manifestUrl: "https://example.com/latest.json",
  });
  expect(parsed.current).toBe("0.7.1");
  expect(updateError()).toBe(null);
  expect(updateMirrorDraft()).toBe("https://gh-proxy.com");
});

test("channel: parseUpdateStatus reads channel and prerelease; save sends the channel draft", async () => {
  resetUpdateState();
  const alphaStatus = parseUpdateStatus({ state: "available", current: "0.40.0", latest: "0.40.0-alpha.2", channel: "alpha", prerelease: true, updateAvailable: true });
  expect(alphaStatus.channel).toBe("alpha");
  expect(alphaStatus.prerelease).toBe(true);
  expect(alphaStatus.latest).toBe("0.40.0-alpha.2");
  const stableStatus = parseUpdateStatus({ state: "idle", channel: "nonsense", prerelease: "yes" });
  expect(stableStatus.channel).toBe("stable");
  expect(stableStatus.prerelease).toBe(false);

  const api = new FakeUpdateApi();
  api.checked = statusOf({ state: "available", current: "0.40.0", latest: "0.40.0-alpha.2", channel: "alpha", prerelease: true, updateAvailable: true });
  await checkForUpdates(api);
  expect(updateChannelDraft()).toBe("alpha");
  expect(updateStatus()?.channel).toBe("alpha");
  expect(updateStatus()?.prerelease).toBe(true);

  api.saved.length = 0;
  await saveUpdateSettings(api);
  expect(api.saved[0]).toEqual({ mirrorUrl: "", manifestUrl: "", channel: "alpha" });

  updateChannelDraft.set("stable");
  await saveUpdateSettings(api);
  expect(api.saved[1].channel).toBe("stable");
  resetUpdateState();
  expect(updateChannelDraft()).toBe("stable");
});
