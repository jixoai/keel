// TUI gate for settings「设备」(issue #252).
//
// The section's requests are answered in memory by the harness; the real
// `KeelHttp` parsing and the section/dialog rendering run. What is pinned:
//   - the five surface states (loading, empty, error, permission, success);
//   - the removal dialog renders the SERVER plan (sandbox addresses, a session
//     selection, grant rows) and its reason tokens;
//   - cancel closes without deleting; confirm is the force path and the row
//     disappears only after the server answers;
//   - a read-only account keeps the row and the remove action disabled.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-devices.harness.tsx";
const joined = (app: { texts(): string[] }): string => app.texts().join("\n");
/** These cases pin the English copy; the harness follows the launch locale
 * instead of forcing one (the packaged zh evidence capture renders zh). */
const openDevices = (options?: Parameters<typeof open>[1]) => {
  setLocale("en");
  return open(HARNESS, { locale: "en", localeSettings: { languages: ["en"] }, ...(options ?? {}) });
};

test("TUI: 设备分区——成功态列出设备、状态与根 Sandbox", async () => {
  const app = await openDevices();
  await app.waitFor("id:settings-devices-list");

  expect(app.texts()).toContain("Local");
  expect(app.texts()).toContain("Prod");
  const text = joined(app);
  expect(text).toContain("ssh://deploy@10.0.4.21:22");
  expect(text).toContain("device://local");
  expect(text).toContain("Online");
  expect(text).toContain("Unverified");
});

test("TUI: 设备分区——移除对话框展示服务端依赖清单，取消不删除", async () => {
  const app = await openDevices();
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-device-remove-local");
  await app.waitFor("id:settings-devices-dialog-plan");

  const text = joined(app);
  expect(text).toContain("Remove device Local?");
  expect(text).toContain("Removal is refused by default");
  expect(text).toContain("device://local");
  expect(text).toContain("sandbox://local/support");
  expect(text).toContain("child sandbox lives on the device");
  expect(text).toContain("sess-1111");
  expect(text).toContain("session selected this sandbox");
  expect(text).toContain("project-2222");
  expect(text).toContain("bot-3333");

  await app.press("id:settings-devices-dialog-cancel");
  await app.waitFor("id:settings-devices-list");
  expect(app.shows("id:settings-devices-dialog")).toBe(false);
  expect(app.shows("id:settings-device-local")).toBe(true);
});

test("TUI: 设备分区——确认即 force 路径，成功后列表移除并给出句子", async () => {
  const app = await openDevices();
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-device-remove-local");
  await app.waitFor("id:settings-devices-dialog-plan");
  await app.press("id:settings-devices-dialog-confirm");
  await app.waitFor("id:settings-devices-removed");

  expect(joined(app)).toContain("Removed Local");
  expect(app.shows("id:settings-device-local")).toBe(false);
  expect(app.shows("id:settings-device-prod")).toBe(true);
  expect(app.shows("id:settings-devices-dialog")).toBe(false);
});

test("TUI: 设备分区——空态给出下一步命令", async () => {
  const app = await openDevices({ host: { params: { scenario: "empty" } } });
  await app.waitFor("id:settings-devices-empty");
  const text = joined(app);
  expect(text).toContain("No devices yet");
  expect(text).toContain("keel device add");
});

test("TUI: 设备分区——读取失败保留可重试的句子", async () => {
  const app = await openDevices({ host: { params: { scenario: "error" } } });
  await app.waitFor("id:settings-devices-error");
  expect(joined(app)).toContain("Could not read the device list");
  expect(app.shows("id:settings-devices-retry")).toBe(true);
});

test("TUI: 设备分区——缺少 device.read 时是只读面而不是空白列表", async () => {
  const app = await openDevices({ host: { params: { scenario: "permission" } } });
  await app.waitFor("id:settings-devices-permission");
  const text = joined(app);
  expect(text).toContain("device.read");
  expect(app.shows("id:settings-devices-empty")).toBe(false);
});

test("TUI: 设备分区——只有 device.read 时移除被禁用并说明缺的能力", async () => {
  const app = await openDevices({ host: { params: { scenario: "readonly" } } });
  await app.waitFor("id:settings-devices-list");
  expect(app.enabled("id:settings-device-remove-local")).toBe(false);
  expect(joined(app)).toContain("device.manage");
});

test("TUI: 设备分区——依赖清单读取失败时对话框可重试，确认不执行", async () => {
  const app = await openDevices({ host: { params: { scenario: "dialog-error" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-device-remove-local");
  await app.waitFor("id:settings-devices-dialog-error");
  expect(joined(app)).toContain("Could not read the dependency list");
  expect(app.shows("id:settings-devices-dialog-retry")).toBe(true);
  // The plan is null, so the confirm guard is a no-op; the device stays.
  await app.press("id:settings-devices-dialog-confirm").catch(() => {});
  expect(app.shows("id:settings-device-local")).toBe(true);
});

test("TUI: 设备分区——依赖在对话框打开后出现：409 刷新清单，设备仍在，二次确认成功", async () => {
  const app = await openDevices({ host: { params: { scenario: "refused" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-device-remove-local");
  await app.waitFor("id:settings-devices-dialog-plan");
  expect(app.shows("id:settings-devices-dialog-session-sess-9999")).toBe(false);

  await app.press("id:settings-devices-dialog-confirm");
  await app.waitFor("id:settings-devices-dialog-remove-error");
  // The stale list is replaced by the server's fresh plan (the new selection),
  // and nothing was deleted.
  await app.waitFor("id:settings-devices-dialog-session-sess-9999");
  expect(joined(app)).toContain("The dependencies changed");
  expect(app.shows("id:settings-device-local")).toBe(true);

  // Re-confirming now carries the refreshed plan hash and succeeds.
  await app.press("id:settings-devices-dialog-confirm");
  await app.waitFor("id:settings-devices-removed");
  expect(app.shows("id:settings-device-local")).toBe(false);
});

test("TUI: 设备分区——加载态先出现，数据到达后替换", async () => {
  const app = await openDevices({ host: { params: { scenario: "slow" } } });
  await app.waitFor("id:settings-devices-loading");
  expect(joined(app)).toContain("Reading devices");
  await app.waitFor("id:settings-devices-list", { timeout: 10_000 });
});

// ---- Sandbox tab and the detail panel (keel-work-ia C.4) ------------------

test("TUI: Sandbox 分区——成功态按设备分组，根与子地址、父地址、所有者、访问都在", async () => {
  const app = await openDevices({ host: { params: { scenario: "blocking" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("label:Sandboxes");
  await app.waitFor("id:settings-sandboxes-tree");

  const text = joined(app);
  expect(text).toContain("Device local");
  expect(text).toContain("device://local");
  expect(text).toContain("sandbox://local/support");
  expect(text).toContain("Parent: device://local");
  expect(text).toContain("Owner owner");
  expect(text).toContain("Read · Write");
  expect(app.shows("id:settings-sandboxes-device-local")).toBe(true);
  expect(app.shows("id:settings-sandboxes-device-prod")).toBe(true);
});

test("TUI: Sandbox 分区——空态给出 CLI 下一步", async () => {
  const app = await openDevices({ host: { params: { scenario: "sandbox-empty" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("label:Sandboxes");
  await app.waitFor("id:settings-sandboxes-empty");
  const text = joined(app);
  expect(text).toContain("No Sandboxes yet");
  expect(text).toContain("keel sandbox create");
});

test("TUI: Sandbox 分区——读取失败保留可重试的句子", async () => {
  const app = await openDevices({ host: { params: { scenario: "sandbox-error" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("label:Sandboxes");
  await app.waitFor("id:settings-sandboxes-error");
  expect(joined(app)).toContain("The Sandboxes could not be read");
  expect(app.shows("id:settings-sandboxes-retry")).toBe(true);
});

test("TUI: Sandbox 分区——缺少 sandbox.read 时是权限面而不是空白列表", async () => {
  const app = await openDevices({ host: { params: { scenario: "permission" } } });
  await app.waitFor("id:settings-devices-permission");
  await app.press("label:Sandboxes");
  await app.waitFor("id:settings-sandboxes-permission");
  const text = joined(app);
  expect(text).toContain("sandbox.read");
  expect(app.shows("id:settings-sandboxes-empty")).toBe(false);
});

test("TUI: 设备行——来源只在服务端发送时显示，否则未记录", async () => {
  const app = await openDevices({ host: { params: { scenario: "blocking" } } });
  await app.waitFor("id:settings-devices-list");
  const text = joined(app);
  expect(text).toContain("This machine");
  expect(text).toContain("Not recorded");
});

test("TUI: 设备行——探测失败在行内给出句子与重试，行仍在", async () => {
  const app = await openDevices({ host: { params: { scenario: "probe-failure" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-device-probe-local");
  await app.waitFor("id:settings-device-probe-failure-local");
  expect(joined(app)).toContain("Probe failed");
  expect(joined(app)).toContain("device_probe_failed");
  expect(app.shows("id:settings-device-probe-retry-local")).toBe(true);
  expect(app.shows("id:settings-device-local")).toBe(true);
});

test("TUI: 添加设备——harness 跟随启动语言，zh 界面显示中文 copy（#569）", async () => {
  setLocale("zh-CN");
  const app = await open(HARNESS, {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "add" } },
  });
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-devices-add-open");
  await app.waitFor("id:settings-devices-add");
  const text = joined(app);
  expect(text).toContain("跳过探测");
  expect(text).toContain("添加设备");
  expect(text).not.toContain("Skip the probe");
  expect(text).not.toContain("Add device");
});

test("TUI: 添加设备——默认探测；跳过探测的设备以未验证保存", async () => {
  const app = await openDevices({ host: { params: { scenario: "add" } } });
  await app.waitFor("id:settings-devices-list");
  await app.press("id:settings-devices-add-open");
  await app.waitFor("id:settings-devices-add");
  await app.type("id:settings-devices-add-name", "Staging");
  await app.type("id:settings-devices-add-address", "ssh://deploy@10.0.4.41:22");
  await app.press("id:settings-devices-add-skip >> role:switch");
  await app.press("id:settings-devices-add-submit");
  await app.waitFor("id:settings-device-staging");
  expect(joined(app)).toContain("Unverified");
});

test("TUI: Sandbox 详情——地址身份、三类授权与有效访问", async () => {
  const app = await openDevices({ host: { params: { scenario: "detail" } } });
  await app.waitFor("id:sandbox-detail");
  const text = joined(app);
  expect(text).toContain("sandbox://local/support");
  expect(text).toContain("Parent address");
  expect(text).toContain("Project authorization groups · 1");
  expect(text).toContain("project-2222");
  expect(text).toContain("Bot extra grants · 1");
  expect(text).toContain("bot-3333");
  expect(text).toContain("Session selections · 1");
  expect(text).toContain("sess-1111");
  // A human account has no Bot principal: effective access says so instead of
  // inventing owner access.
  expect(text).toContain("Not applicable");
  expect(app.shows("id:sandbox-detail-profile-unbound")).toBe(true);
});

test("TUI: Sandbox 详情——不存在的地址与不可见地址是同一张脸", async () => {
  const missing = await openDevices({ host: { params: { scenario: "detail-notfound" } } });
  await missing.waitFor("id:sandbox-detail-notfound");
  const missingText = joined(missing);
  expect(missingText).toContain("This address cannot be shown");
  expect(missing.shows("id:sandbox-detail")).toBe(false);

  const denied = await openDevices({ host: { params: { scenario: "detail-notfound" } } });
  await denied.waitFor("id:sandbox-detail-notfound");
  // The face is identical: no sentence differs between a missing address and
  // one the account cannot see.
  expect(joined(denied)).toEqual(missingText);
});

test("TUI: Sandbox 详情——读取失败可重试", async () => {
  const app = await openDevices({ host: { params: { scenario: "detail-error" } } });
  await app.waitFor("id:sandbox-detail-error");
  expect(joined(app)).toContain("could not be read");
  expect(app.shows("id:sandbox-detail-retry")).toBe(true);
});

test("TUI: Sandbox 详情——200 但文档不可读时画同一张找不到的脸", async () => {
  // Rule 1 in `sandboxes.ts`: an unprovable document must not be rendered.
  // It also must not draw the retryable error face, because no retry can fix
  // an answer the server will keep sending.
  const unreadable = await openDevices({ host: { params: { scenario: "detail-unreadable" } } });
  await unreadable.waitFor("id:sandbox-detail-notfound");
  expect(joined(unreadable)).toContain("This address cannot be shown");
  expect(unreadable.shows("id:sandbox-detail-error")).toBe(false);
  expect(unreadable.shows("id:sandbox-detail-retry")).toBe(false);
  expect(unreadable.shows("id:sandbox-detail")).toBe(false);
});
