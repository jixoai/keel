// Real page/composite render tests for the second slice (#717): each wrapper
// mounts the production screen over the real fixture/store seams and drives the
// state the manifest declares. The assertions read real screen testIDs/copy;
// a fake bitmap or static mock would fail these.
import { expect, open, test } from "nsh/test";

const HOST = "../../preview-app.tsx";
const page = (previewEntry: string, previewState = "default", previewVariant?: string) =>
  open(HOST, {
    width: 1280,
    height: 1000,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { previewEntry, previewState, ...(previewVariant ? { previewVariant } : {}) } },
  });

test("page preview: SettingsScreen renders the real settings screen and its loading/empty/error/denied faces", async () => {
  const normal = await page("SettingsScreen", "default", "models");
  await normal.waitFor("id:preview-page-settings-screen", { timeout: 30_000 });
  expect(normal.shows("id:preview-page-settings-screen")).toBe(true);
  expect(normal.texts().join("\n")).toContain("设置");
  const loading = await page("SettingsScreen", "loading", "models");
  await loading.waitFor("id:preview-page-settings-screen", { timeout: 30_000 });
  expect(loading.shows("id:preview-page-settings-screen")).toBe(true);
  const empty = await page("SettingsScreen", "empty", "models");
  await empty.waitFor("id:preview-page-settings-screen", { timeout: 30_000 });
  expect(empty.shows("id:preview-page-settings-screen")).toBe(true);
  const error = await page("SettingsScreen", "error", "models");
  await error.waitFor("id:preview-page-settings-screen", { timeout: 30_000 });
  await error.waitUntil(() => error.texts().join("\n").includes("无法连接服务"), { timeout: 10_000 });
  expect(error.texts().join("\n")).toContain("无法连接服务");
  const denied = await page("SettingsScreen", "permission-denied", "models");
  await denied.waitFor("id:preview-page-settings-screen", { timeout: 30_000 });
  await denied.waitFor("id:settings-section-permission", { timeout: 10_000 });
  expect(denied.shows("id:settings-section-permission")).toBe(true);
  expect(denied.texts().join("\n")).not.toContain("无法连接服务");
});

test("page preview: BoardPage renders real board views and the empty/error/denied/disabled faces", async () => {
  const queue = await page("BoardPage", "default", "queue");
  await queue.waitFor("id:preview-page-board", { timeout: 30_000 });
  expect(queue.shows("id:preview-page-board")).toBe(true);
  expect(queue.texts().join("\n")).toContain("上线新的渠道对账任务");
  expect(queue.texts().join("\n")).toContain("#798");
  const task = await page("BoardPage", "default", "task");
  await task.waitFor("id:preview-page-board", { timeout: 30_000 });
  expect(task.texts().join("\n")).toContain("798");
  for (const state of ["loading", "empty", "error", "permission-denied", "disabled"]) {
    const app = await page("BoardPage", state, "queue");
    await app.waitFor("id:preview-page-board", { timeout: 30_000 });
    expect(`${state}:${app.shows("id:preview-page-board")}`).toBe(`${state}:true`);
  }
});

test("page preview: PluginsScreen renders real plugins and the empty/error/403 faces", async () => {
  const normal = await page("PluginsScreen", "default", "aggregate");
  await normal.waitFor("id:preview-page-plugins", { timeout: 30_000 });
  expect(normal.shows("id:preview-page-plugins")).toBe(true);
  const loading = await page("PluginsScreen", "loading", "aggregate");
  await loading.waitFor("id:preview-page-plugins", { timeout: 30_000 });
  const empty = await page("PluginsScreen", "empty", "aggregate");
  await empty.waitFor("id:preview-page-plugins", { timeout: 30_000 });
  const error = await page("PluginsScreen", "error", "aggregate");
  await error.waitFor("id:preview-page-plugins", { timeout: 30_000 });
  expect(error.texts().join("\n")).toContain("插件清单读取失败（示例错误）");
  const denied = await page("PluginsScreen", "permission-denied", "aggregate");
  await denied.waitFor("id:preview-page-plugins", { timeout: 30_000 });
  expect(denied.texts().join("\n")).toContain("没有权限读取插件。需要 plugin.read 权限");
});

test("page preview: AuthGate renders real login states (default/loading/empty/disabled/error/denied)", async () => {
  for (const state of ["default", "loading", "empty", "disabled", "error", "permission-denied"]) {
    const app = await page("AuthGate", state, "no-variants");
    await app.waitFor("id:preview-page-auth-gate", { timeout: 30_000 });
    expect(`${state}:${app.shows("id:preview-page-auth-gate")}`).toBe(`${state}:true`);
  }
  const offline = await page("AuthGate", "error", "no-variants");
  await offline.waitFor("id:preview-page-auth-gate", { timeout: 30_000 });
  expect(offline.texts().join("\n")).toContain("无法连接 Keel 服务（示例错误）");
});

test("page preview: CommandPalette / WorkspacePage / AttachmentRow / TeamsChapter render real screens", async () => {
  const palette = await page("CommandPalette", "default", "default");
  await palette.waitFor("id:preview-page-palette", { timeout: 30_000 });
  expect(palette.shows("id:preview-page-palette")).toBe(true);
  const paletteEmpty = await page("CommandPalette", "empty", "default");
  await paletteEmpty.waitFor("id:preview-page-palette", { timeout: 30_000 });
  const workspace = await page("WorkspacePage", "default", "workspace");
  await workspace.waitFor("id:preview-page-workspace", { timeout: 30_000 });
  expect(workspace.shows("id:workspace-content")).toBe(true);
  const attachment = await page("AttachmentRow", "default", "image");
  await attachment.waitFor("id:preview-page-attachment", { timeout: 30_000 });
  expect(attachment.shows("id:preview-page-attachment")).toBe(true);
  const teams = await page("TeamsChapter", "default", "index");
  await teams.waitFor("id:preview-page-teams", { timeout: 30_000 });
  expect(teams.shows("id:preview-page-teams")).toBe(true);
});
