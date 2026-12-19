// TUI acceptance for the Open Intelligent plugin (change
// keel-open-intelligent-plugin, tasks 2.3-2.5 and 3.5).
//
// The whole app on the terminal host: the Plugins page must show the builtin
// catalog entry with no inventory enable step, opening it must render the
// catalog's terminal view (not hand the address to a browser), and the five
// key controls plus the five-state vocabulary must be readable as native
// views.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

afterEach(() => setLocale(null));
const zhCN = () => setLocale("zh-CN");

const openApp = () => {
  zhCN();
  return open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};

const openAppWithPluginFixtures = () => {
  zhCN();
  return open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, plugins: true } },
  });
};

/** The phone's primary navigation keeps four entries + 更多 (issue #381);
 * Settings is the overflow entry. */
const openSettings = async (app: Awaited<ReturnType<typeof open>>) => {
  // Four entries: settings is the fourth tab, not an overflow item.
  if (app.shows("id:books-tab-settings")) {
    await app.press("id:books-tab-settings");
    return;
  }
  if (!app.shows("id:books-mobile-settings")) {
    await app.press("id:books-more");
    await app.waitFor("id:books-mobile-settings");
  }
  await app.press("id:books-mobile-settings");
};

const openPlugins = async () => {
  const app = await openApp();
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  else if (app.shows("id:settings-home-button")) await app.press("id:settings-home-button");
  await app.press("id:settings-group-skills");
  await app.press("id:settings-section-plugins");
  await app.press("label:打开插件页");
  await app.waitFor("text:已装插件");
  return app;
};

test("TUI: 插件页默认显示内置组件库，打开后渲染终端目录", async () => {
  const app = await openPlugins();
  expect(app.texts()).toContain("Open Intelligent 组件库");
  expect(app.shows("id:plugins-open-intelligent")).toBe(true);

  await app.press("id:open-intelligent-open");
  await app.waitFor("id:open-intelligent-catalog");
  // The terminal view is explicit about its reduced surface.
  expect(app.texts()).toContain("终端视图");
  // The complete inventory is present. All upstream entries are ported since
  // 0ab5d27, so the files section lists their names, not "(blocked)" rows.
  expect(app.texts()).toContain("完整清单");
  expect(app.texts().join("\n")).toContain("FileInput · ImageCropper · Preferences");
  expect(app.texts().join("\n")).toContain("55 / 55 ported");
  expect(app.texts().join("\n")).not.toContain("(blocked)");
  // The five faces are all named.
  for (const face of ["加载", "空", "错", "权限不足", "成功"]) {
    expect(app.texts()).toContain(face);
  }
});

test("TUI: 关键组件 Button/Input/Tabs/DataTable 原生渲染", async () => {
  const app = await openPlugins();
  await app.press("id:open-intelligent-open");
  await app.waitFor("id:open-intelligent-catalog");

  // Button variants and states.
  expect(app.texts()).toContain("Solid");
  expect(app.texts()).toContain("Secondary");
  expect(app.texts()).toContain("Saving");
  expect(app.texts()).toContain("Disabled");
  // Input states (placeholders are not text; the accessible name is).
  expect(app.shows("label:Project name")).toBe(true);
  expect(app.shows("label:Invalid email")).toBe(true);
  expect(app.shows("label:Disabled field")).toBe(true);
  // DataTable cells.
  expect(app.texts()).toContain("api-gateway");
  expect(app.texts()).toContain("us-east-1");
  // Tabs: the selected panel and a real switch.
  expect(app.texts()).toContain("Overview panel");
  await app.press("label:Activity");
  await app.waitFor("text:Activity panel");
  expect(app.texts()).toContain("Activity panel");
});

test("TUI: 会话/插件页原路径不被内置入口挤掉", async () => {
  const app = await openPlugins();
  // The server inventory keeps its own cards and the existing plugin flow.
  expect(app.texts()).toContain("Keel Team");
  expect(app.texts()).toContain("Demo Workflow");
  await app.press("label:返回工作区");
  await app.waitFor("text:发布准备周报");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:composer-input");
});

test("TUI: 服务端 data / unavailable / failed 路由仍走原兜底", async () => {
  const app = await openAppWithPluginFixtures();
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  else if (app.shows("id:settings-home-button")) await app.press("id:settings-home-button");
  await app.press("id:settings-group-skills");
  await app.press("id:settings-section-plugins");
  await app.press("label:打开插件页");
  await app.waitFor("text:已装插件");

  // Three server plugins declare keel.ui.route, but none is a runnable native
  // route on the terminal: data is a navigation payload, web-only is
  // target-unavailable, and the chunk fails to load. Each must keep the
  // terminal's browser hand-off instead of opening a broken in-app route.
  for (const id of ["test-route-data", "test-route-web-only", "test-route-failed"]) {
    await app.press(`id:plugin-open-${id}`);
    await app.waitFor("text:已装插件");
    expect(app.shows("id:plugins-back")).toBe(false);
    expect(app.shows("id:open-intelligent-catalog")).toBe(false);
  }
  await app.waitFor("text:/已在浏览器中打开|没有应用能打开|无法打开/");
});

test("TUI: loading 路由显示装载面，不显示失败面", async () => {
  const app = await openAppWithPluginFixtures();
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  else if (app.shows("id:settings-home-button")) await app.press("id:settings-home-button");
  await app.press("id:settings-group-skills");
  await app.press("id:settings-section-plugins");
  await app.press("label:打开插件页");
  await app.waitFor("text:已装插件");

  // Loading counts as in-app by policy, so the route host must draw its
  // loading face — never the plugin failure face.
  await app.press("id:plugin-open-test-route-loading");
  await app.waitFor("text:正在装载 Test loading route…");
  expect(app.shows("id:plugins-back")).toBe(true);
  expect(app.texts().join("\n")).not.toContain("插件贡献失败");
});

test("TUI: [data, chunk] 多路由选择 chunk，而不是 data 失败面", async () => {
  const app = await openAppWithPluginFixtures();
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  else if (app.shows("id:settings-home-button")) await app.press("id:settings-home-button");
  await app.press("id:settings-group-skills");
  await app.press("id:settings-section-plugins");
  await app.press("label:打开插件页");
  await app.waitFor("text:已装插件");

  // The entry and the route host share selectInAppRoute: data is skipped and
  // the chunk is the page, so the route opens the chunk card instead of a
  // failure face. The fixture chunk names itself from the contribution title.
  await app.press("id:plugin-open-test-route-data-then-chunk");
  await app.waitFor("text:Test chunk route");
  expect(app.shows("id:plugins-back")).toBe(true);
  expect(app.texts().join("\n")).toContain("form=chunk");
  expect(app.texts().join("\n")).not.toContain("插件贡献失败");
  expect(app.texts().join("\n")).not.toContain("ERR_NOT_FOUND");
});
