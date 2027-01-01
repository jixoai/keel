// The update client model: parser, progress math and the small operation
// state machine the Settings → About card drives.
import { expect, test } from "nsh/test";
import {
  applyKeelUpdate,
  checkForUpdates,
  isPrereleaseVersion,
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
import { nshCheckForUpdate, nshUpdateStatus, nshUpdaterAvailable, setNshUpdaterForTest } from "./update-nsh";
import { FixtureClient } from "./fixture";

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

// ---- native adapter + fixture channel wiring -------------------------------

test("isPrereleaseVersion: the Go tag rule (`-` after an optional leading v)", () => {
  expect(isPrereleaseVersion("0.41.0-alpha.2")).toBe(true);
  expect(isPrereleaseVersion("v1.2.3-rc1")).toBe(true);
  expect(isPrereleaseVersion("0.40.0")).toBe(false);
  expect(isPrereleaseVersion(" v0.40.0 ")).toBe(false);
  expect(isPrereleaseVersion("")).toBe(false);
});

test("fixture: the selected channel round-trips through save/status/check/apply", async () => {
  const client = new FixtureClient();
  const initial = await client.updateStatus();
  expect(initial.channel).toBe("stable");
  expect(initial.prerelease).toBe(false);

  const saved = await client.saveUpdateSettings({ channel: "alpha" });
  expect(saved.channel).toBe("alpha");
  expect(saved.prerelease).toBe(false);
  expect((await client.updateStatus()).channel).toBe("alpha");
  expect((await client.checkUpdate()).channel).toBe("alpha");
  expect((await client.applyUpdate()).channel).toBe("alpha");

  // Omitted fields keep the stored channel (the server's PUT semantics).
  expect((await client.saveUpdateSettings({})).channel).toBe("alpha");
  expect((await client.saveUpdateSettings({ mirrorUrl: "https://gh-proxy.com" })).channel).toBe("alpha");

  expect((await client.saveUpdateSettings({ channel: "stable" })).channel).toBe("stable");
  expect((await client.updateStatus()).channel).toBe("stable");
});

test("nsh adapter: the selected channel is forwarded to checkForUpdate and reported", async () => {
  const calls: Array<{ locale?: string | null; channel?: string | null } | undefined> = [];
  const update = {
    version: "0.42.0-alpha.3",
    notes: "alpha notes",
    url: "https://example.com/keel-alpha.tar.gz",
    canInstall: true,
    shell: false,
  };
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async (options) => {
      calls.push(options);
      return options?.channel === "alpha" ? update : null;
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    expect(await nshUpdaterAvailable()).toBe(true);

    const alpha = await nshCheckForUpdate("alpha");
    expect(calls[0]).toEqual({ locale: "zh-CN", channel: "alpha" });
    expect(alpha?.channel).toBe("alpha");
    expect(alpha?.prerelease).toBe(true);
    expect(alpha?.state).toBe("available");
    expect(alpha?.latest).toBe("0.42.0-alpha.3");
    expect(alpha?.canInstall).toBe(true);

    const stable = await nshCheckForUpdate("stable");
    expect(calls[1]).toEqual({ locale: "zh-CN", channel: "stable" });
    expect(stable?.channel).toBe("stable");
    expect(stable?.prerelease).toBe(false);
    expect(stable?.state).toBe("up-to-date");
    expect(stable?.latest).toBe("0.41.0");

    // The adapter's status load forwards the lane too (not a hardcoded stable).
    const loaded = await nshUpdateStatus("alpha");
    expect(calls[2]).toEqual({ locale: "zh-CN", channel: "alpha" });
    expect(loaded?.channel).toBe("alpha");
  } finally {
    setNshUpdaterForTest(null);
  }
});

test("nsh adapter: a channel the package does not declare rejects (never silently stable)", async () => {
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async (options) => {
      if (options?.channel === "alpha") {
        throw new Error('channel "alpha": the package declares no such channel (`"updater": { "channels" }`)');
      }
      return null;
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    let message = "";
    try {
      await nshCheckForUpdate("alpha");
    } catch (error) {
      message = error instanceof Error ? error.message : String(error);
    }
    expect(message).toContain("declares no such channel");
    // The status load degrades to null so the caller falls back to the Keel API.
    expect(await nshUpdateStatus("alpha")).toBe(null);
  } finally {
    setNshUpdaterForTest(null);
  }
});

test("nsh adapter: without a native updater the web fallback stays intact", async () => {
  setNshUpdaterForTest(null);
  expect(await nshUpdaterAvailable()).toBe(false);
  expect(await nshCheckForUpdate("alpha")).toBe(null);
  expect(await nshUpdateStatus("alpha")).toBe(null);
});

test("update-card: a native save forwards the selected channel instead of swallowing it", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  const seen: Array<string | null | undefined> = [];
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async (options) => {
      seen.push(options?.channel);
      return options?.channel === "alpha"
        ? { version: "0.42.0-alpha.3", notes: "", url: "https://example.com/a.tar.gz", canInstall: true, shell: false }
        : null;
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    resetUpdateState();
    updateChannelDraft.set("alpha");
    const native = { value: true, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    saveUpdateCardSettings(native);
    for (let i = 0; i < 50 && updateBusy(); i += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    expect(seen).toEqual(["alpha"]);
    expect(native.value).toBe(true);
    expect(updateStatus()?.channel).toBe("alpha");
    expect(updateStatus()?.prerelease).toBe(true);
    expect(updateStatus()?.latest).toBe("0.42.0-alpha.3");
  } finally {
    setNshUpdaterForTest(null);
  }
});

test("update-card: a native save with no native answer falls back to the Keel API", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  const { store } = await import("./store");
  setNshUpdaterForTest(async () => null);
  try {
    resetUpdateState();
    let saved: { channel?: "stable" | "alpha" } | null = null;
    store.setUpdateTransport({
      updateStatus: async () => statusOf({ state: "idle", channel: "stable" }),
      checkUpdate: async () => statusOf({ state: "available", channel: "alpha", latest: "0.42.0-alpha.3", prerelease: true, updateAvailable: true }),
      applyUpdate: async () => statusOf({ state: "idle" }),
      saveUpdateSettings: async (settings) => {
        saved = settings;
        return statusOf({ state: "idle", channel: settings.channel === "alpha" ? "alpha" : "stable" });
      },
    });
    updateChannelDraft.set("alpha");
    const native = { value: true, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    saveUpdateCardSettings(native);
    for (let i = 0; i < 100 && (updateBusy() || saved === null); i += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    expect(saved).toEqual({ mirrorUrl: "", manifestUrl: "", channel: "alpha" });
    expect(native.value).toBe(false);
    expect(updateStatus()?.channel).toBe("alpha");
  } finally {
    setNshUpdaterForTest(null);
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});

test("update-card: load and check forward the selected channel on the native path", async () => {
  const { checkUpdateCard, loadUpdateCard } = await import("./update-card");
  const seen: Array<string | null | undefined> = [];
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async (options) => {
      seen.push(options?.channel);
      return options?.channel === "alpha"
        ? { version: "0.42.0-alpha.3", notes: "alpha notes", url: "https://example.com/a.tar.gz", canInstall: true, shell: false }
        : null;
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    resetUpdateState();
    updateChannelDraft.set("alpha");
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    await loadUpdateCard(native);
    expect(seen).toEqual(["alpha"]);
    expect(native.value).toBe(true);
    expect(updateStatus()?.channel).toBe("alpha");
    expect(updateStatus()?.prerelease).toBe(true);
    expect(updateStatus()?.latest).toBe("0.42.0-alpha.3");

    updateChannelDraft.set("stable");
    checkUpdateCard(native);
    for (let i = 0; i < 50 && (updateBusy() || seen.length < 2); i += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    expect(seen[1]).toBe("stable");
    // The stable check answers "no update": the status records the stable lane
    // and the current version, not the previous alpha answer.
    expect(updateStatus()?.channel).toBe("stable");
    expect(updateStatus()?.prerelease).toBe(false);
    expect(updateStatus()?.state).toBe("up-to-date");
  } finally {
    setNshUpdaterForTest(null);
  }
});

test("update-card: a web save sends channel in the PUT payload and re-checks (calls save then check)", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  const { store } = await import("./store");
  const calls: string[] = [];
  const saved: Array<{ mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }> = [];
  const api: UpdateApi = {
    updateStatus: async () => statusOf({ state: "idle", channel: "stable" }),
    checkUpdate: async () => {
      calls.push("check");
      return statusOf({
        state: "available",
        channel: "alpha",
        latest: "0.42.0-alpha.3",
        prerelease: true,
        updateAvailable: true,
      });
    },
    applyUpdate: async () => statusOf({ state: "idle" }),
    saveUpdateSettings: async (settings) => {
      calls.push("save");
      saved.push(settings);
      return statusOf({ state: "idle", channel: settings.channel === "alpha" ? "alpha" : "stable" });
    },
  };
  store.setUpdateTransport(api);
  try {
    resetUpdateState();
    updateChannelDraft.set("alpha");
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    saveUpdateCardSettings(native);
    for (let i = 0; i < 50 && (updateBusy() || updateStatus()?.channel !== "alpha"); i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    expect(calls).toEqual(["save", "check"]);
    expect(saved).toEqual([{ mirrorUrl: "", manifestUrl: "", channel: "alpha" }]);
    expect(updateStatus()?.channel).toBe("alpha");
    expect(updateStatus()?.prerelease).toBe(true);
  } finally {
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});

test("update-card: a failed save restores the visible channel draft and keeps the error", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  const { store } = await import("./store");
  const api: UpdateApi = {
    updateStatus: async () => statusOf({ state: "idle", channel: "stable" }),
    checkUpdate: async () => statusOf({ state: "idle", channel: "stable" }),
    applyUpdate: async () => statusOf({ state: "idle" }),
    saveUpdateSettings: async () => {
      throw new Error("PUT failed: channel rejected");
    },
  };
  store.setUpdateTransport(api);
  try {
    resetUpdateState();
    // A status is known (stable); the user optimistically picks alpha, the
    // PUT rejects: the draft goes back to the confirmed lane, the error stays.
    setUpdateStatus({ state: "idle", channel: "stable", current: "0.41.0" });
    updateChannelDraft.set("alpha");
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    saveUpdateCardSettings(native);
    for (let i = 0; i < 50 && updateError() === null; i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    expect(updateError()).toBe("PUT failed: channel rejected");
    expect(updateChannelDraft()).toBe("stable");
    expect(updateStatus()?.channel).toBe("stable");
  } finally {
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});

test("update-card: a failed check restores the visible channel draft (web path)", async () => {
  const { checkUpdateCard } = await import("./update-card");
  const { store } = await import("./store");
  const api: UpdateApi = {
    updateStatus: async () => statusOf({ state: "idle", channel: "stable" }),
    checkUpdate: async () => {
      throw new Error("check unreachable");
    },
    applyUpdate: async () => statusOf({ state: "idle" }),
    saveUpdateSettings: async (settings) => statusOf({ state: "idle", channel: settings.channel ?? "stable" }),
  };
  store.setUpdateTransport(api);
  try {
    resetUpdateState();
    setUpdateStatus({ state: "idle", channel: "stable", current: "0.41.0" });
    updateChannelDraft.set("alpha");
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    checkUpdateCard(native);
    for (let i = 0; i < 50 && updateError() === null; i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    expect(updateError()).toBe("check unreachable");
    expect(updateChannelDraft()).toBe("stable");
  } finally {
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});

test("update-card: a native save whose native check rejects restores the draft and keeps the error", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async (options) => {
      if (options?.channel === "alpha") throw new Error('channel "alpha": the package declares no such channel');
      return null;
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    resetUpdateState();
    setUpdateStatus({ state: "idle", channel: "stable", current: "0.41.0" });
    updateChannelDraft.set("alpha");
    const native = { value: true, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    saveUpdateCardSettings(native);
    for (let i = 0; i < 50 && updateError() === null; i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    expect(updateError()).toContain("declares no such channel");
    expect(updateChannelDraft()).toBe("stable");
    // The native flag stays on: the host still has an updater, the selected
    // channel was just refused.
    expect(native.value).toBe(true);
  } finally {
    setNshUpdaterForTest(null);
    resetUpdateState();
  }
});

test("native fallback: the 'nsh' manifest sentinel is sent as empty, never as a manifest URL", async () => {
  const { saveUpdateCardSettings } = await import("./update-card");
  const { loadUpdateCard } = await import("./update-card");
  const { store } = await import("./store");
  const saved: Array<{ mirrorUrl?: string; manifestUrl?: string; channel?: "stable" | "alpha" }> = [];
  const api: UpdateApi = {
    updateStatus: async () => statusOf({ state: "idle", channel: "stable", current: "0.41.0" }),
    checkUpdate: async () => statusOf({ state: "idle", channel: "alpha", current: "0.41.0" }),
    applyUpdate: async () => statusOf({ state: "idle" }),
    saveUpdateSettings: async (settings) => {
      saved.push(settings);
      return statusOf({ state: "idle", channel: settings.channel === "alpha" ? "alpha" : "stable" });
    },
  };
  store.setUpdateTransport(api);
  // 1) A native status load writes the adapter's sentinel manifestUrl ("nsh")
  //    into the manifest draft (setUpdateStatus copies status.manifestUrl).
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async () => null,
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    resetUpdateState();
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    await loadUpdateCard(native);
    expect(native.value).toBe(true);
    expect(updateManifestDraft()).toBe("nsh");
    expect(updateStatus()?.manifestUrl).toBe("nsh");

    // 2) Now the native check returns null (the app stopped declaring an
    //    updater): the save falls back to the Keel API and must not PUT the
    //    "nsh" sentinel (ValidateManifestURL only accepts absolute URLs/empty).
    setNshUpdaterForTest(async () => null);
    updateChannelDraft.set("alpha");
    saveUpdateCardSettings(native);
    for (let i = 0; i < 100 && (updateBusy() || saved.length === 0); i += 1) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    expect(saved.length).toBe(1);
    expect(saved[0]).toEqual({ mirrorUrl: "", manifestUrl: "", channel: "alpha" });
    expect(native.value).toBe(false);
    expect(updateStatus()?.channel).toBe("alpha");
  } finally {
    setNshUpdaterForTest(null);
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});

test("update-card: load falls back to the Keel API symmetrically when the native status answers null", async () => {
  const { loadUpdateCard } = await import("./update-card");
  const { store } = await import("./store");
  let statusCalls = 0;
  const api: UpdateApi = {
    updateStatus: async () => {
      statusCalls += 1;
      return statusOf({ state: "idle", channel: "stable", current: "0.41.0" });
    },
    checkUpdate: async () => statusOf({ state: "idle" }),
    applyUpdate: async () => statusOf({ state: "idle" }),
    saveUpdateSettings: async (settings) => statusOf({ state: "idle", channel: settings.channel ?? "stable" }),
  };
  store.setUpdateTransport(api);
  // The module reports an updater (shellInfo has a version) but the status
  // check fails (nshUpdateStatus swallows the rejection as null): the flag
  // must not stay on, or later check/save would keep taking the dead native path.
  setNshUpdaterForTest(async () => ({
    shellInfo: () => ({ version: "0.41.0", build: 53, nshVersion: "0.11.1", packages: false }),
    checkForUpdate: async () => {
      throw new Error("native check failed");
    },
    downloadUpdate: async () => {},
    installAndRestart: async () => {},
  }));
  try {
    resetUpdateState();
    const native = { value: false, get() { return this.value; }, set(next: boolean) { this.value = next; } };
    await loadUpdateCard(native);
    expect(statusCalls).toBe(1);
    expect(native.value).toBe(false);
    expect(updateStatus()?.current).toBe("0.41.0");
  } finally {
    setNshUpdaterForTest(null);
    store.setUpdateTransport(null);
    resetUpdateState();
  }
});
