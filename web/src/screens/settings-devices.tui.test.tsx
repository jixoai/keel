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

const HARNESS = "./settings-devices.harness.tsx";
const joined = (app: { texts(): string[] }): string => app.texts().join("\n");

test("TUI: 设备分区——成功态列出设备、状态与根 Sandbox", async () => {
  const app = await open(HARNESS);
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
  const app = await open(HARNESS);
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
  const app = await open(HARNESS);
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
  const app = await open(HARNESS, { host: { params: { scenario: "empty" } } });
  await app.waitFor("id:settings-devices-empty");
  const text = joined(app);
  expect(text).toContain("No devices yet");
  expect(text).toContain("keel device add");
});

test("TUI: 设备分区——读取失败保留可重试的句子", async () => {
  const app = await open(HARNESS, { host: { params: { scenario: "error" } } });
  await app.waitFor("id:settings-devices-error");
  expect(joined(app)).toContain("Could not read the device list");
  expect(app.shows("id:settings-devices-retry")).toBe(true);
});

test("TUI: 设备分区——缺少 device.read 时是只读面而不是空白列表", async () => {
  const app = await open(HARNESS, { host: { params: { scenario: "permission" } } });
  await app.waitFor("id:settings-devices-permission");
  const text = joined(app);
  expect(text).toContain("device.read");
  expect(app.shows("id:settings-devices-empty")).toBe(false);
});

test("TUI: 设备分区——只有 device.read 时移除被禁用并说明缺的能力", async () => {
  const app = await open(HARNESS, { host: { params: { scenario: "readonly" } } });
  await app.waitFor("id:settings-devices-list");
  expect(app.enabled("id:settings-device-remove-local")).toBe(false);
  expect(joined(app)).toContain("device.manage");
});

test("TUI: 设备分区——依赖清单读取失败时对话框可重试，确认不执行", async () => {
  const app = await open(HARNESS, { host: { params: { scenario: "dialog-error" } } });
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
  const app = await open(HARNESS, { host: { params: { scenario: "refused" } } });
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
  const app = await open(HARNESS, { host: { params: { scenario: "slow" } } });
  await app.waitFor("id:settings-devices-loading");
  expect(joined(app)).toContain("Reading devices");
  await app.waitFor("id:settings-devices-list", { timeout: 10_000 });
});
