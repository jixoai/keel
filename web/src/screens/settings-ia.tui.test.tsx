// Settings IA acceptance (#145/#161, S2-B #528): groups → sections → one page,
// the URL deep links, permission face, phone one-column layout, and the
// declared S2-B layout (the shell's groups secondary column + content tabs;
// no group/section rails and no glass content card).
//
// The fixture transport answers the reads; the page under test is the real
// App, SettingsScreen and SettingsFrame. Locale is pinned to zh-CN so the
// assertions read the product copy rather than the test machine's language.
// Settings groups are addressed through the shell's secondary column on
// desktop and through the content's group cards on a phone
// (`settings-test-helpers.ts`).
import { expect, open, test } from "nsh/test";
import { openSettings } from "./shell-test-helpers";
import {
  backToSettingsHome,
  openSettingsGroup,
  openSettingsSection,
  settingsGroupLabel,
  settingsSecondaryGroup,
} from "./settings-test-helpers";
import { setLocale } from "nsh/i18n";

const openSettingsAt = async (
  path: string,
  width: number,
  storage?: Record<string, string>,
  extraParams: Record<string, unknown> = {},
) => {
  try {
    return await open("../../App.tsx", {
      width,
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      ...(storage ? { storage } : {}),
      host: {
        params: { fixture: true, ...extraParams },
        handlers: {
          "keel.info": { origin: "http://settings.fixture" },
          "keel.route": { path },
        },
      },
    });
  } catch (error) {
    // The TUI host cannot play an embedding app's `host.handlers`; the
    // deep-link table is exercised on the headless engine (the suite this file
    // runs in by default) and the navigation itself by the TUI cases.
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
};

/** The real shell with no embedding handlers: the TUI host can play this, so
 * the 768 layout has a rendered assertion in the CI shard run, not only on the
 * headless engine. */
const openShell = async (width: number) => {
  setLocale("zh-CN");
  return open("../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};

test("TUI: 设置首页是二级导航——六个分组，分组打开第一节；能力不在首页一级", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings", 1280);
  if (!app) return;
  await app.waitFor("id:settings-home");
  expect(app.shows("id:native-secondary-nav")).toBe(true);
  for (const group of ["account", "models", "skills", "team", "appearance", "deployment"] as const) {
    expect(app.shows(settingsSecondaryGroup(group))).toBe(true);
  }
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  const text = app.texts().join("\n");
  expect(text).toContain("账号与安全");
  expect(text).toContain("模型与 Provider");
  expect(text).toContain("技能与插件");
  expect(text).toContain("部署与诊断");

  // A group opens its first section, not a scroll of every component.
  await openSettingsGroup(app, "skills");
  await app.waitFor("id:settings-skills");
  expect(app.shows("id:settings-section-plugins")).toBe(true);
  await app.press("id:settings-section-plugins");
  await app.waitFor("id:settings-plugins");
  // The breadcrumb names the group and the page.
  expect(app.texts()).toContain("插件");
  expect(app.texts()).toContain("技能与插件");

  // Back to the home keeps every section reachable.
  await app.press("id:settings-home-button");
  await app.waitFor("id:settings-home");
  expect(app.shows("id:settings-group-models")).toBe(true);
});

test("TUI: 深链 /settings/about 直接打开部署与诊断里的关于页", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/about", 1280);
  if (!app) return;
  await app.waitFor("id:settings-about");
  expect(app.shows(settingsSecondaryGroup("deployment"))).toBe(true);
  expect(app.shows("id:settings-section-about")).toBe(true);
  const text = app.texts().join("\n");
  expect(text).toContain("版本");
  expect(text).toContain("构建");
  // The page is its own address: the deep link did not land on the home.
  // The breadcrumb names the section, and the body is the about page.
  expect(app.shows("id:settings-about")).toBe(true);
  expect(app.shows("id:settings-home")).toBe(false);
});

test("TUI: 能力页是部署诊断的只读二级页，不再是设置一级分区", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/capabilities", 1280);
  if (!app) return;
  await app.waitFor("id:settings-capabilities");
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  expect(app.shows(settingsSecondaryGroup("deployment"))).toBe(true);
  expect(app.texts().join("\n")).toContain("（只读）");
});

test("TUI: 模型页空态——没有 Provider 时给出下一步，不伪造卡片", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 1280, undefined, {
    fixtureEmptyProviders: true,
  });
  if (!app) return;
  await app.waitFor("id:providers-empty");
  expect(app.texts().join("\n")).toContain("还没有 Provider");
});

test("TUI: 权限不足的二级页显示权限面，而不是空白或报错", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 1280, undefined, { denyModelRead: true });
  if (!app) return;
  await app.waitFor("id:settings-section-permission");
  const text = app.texts().join("\n");
  expect(text).toContain("没有权限访问这个页面");
  expect(text).toContain("model.read");
  expect(app.shows("id:settings-current")).toBe(false);
});

test("TUI: 390 为单列——首页分组打开一节后可返回首页与工作区", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings", 390);
  if (!app) return;
  await app.waitFor("id:settings-home");
  // The phone layout hides the shell's secondary column; the content home is
  // the only group navigation.
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-content-card")).toBe(false);
  const content = app.layout("id:settings-content");
  expect(content).not.toBeNull();
  expect(content!.width).toBeLessThanOrEqual(390.5);

  await app.press("id:settings-group-models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-back-section")).toBe(true);
  // One column: the shell's nav column is not mounted beside the page.
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  // A one-section group has no second tab strip on a phone: the breadcrumb
  // and the page title are the only two “Model access” labels.
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  expect(app.shows("id:settings-section-models")).toBe(false);
  expect(app.texts().filter((text) => text === "模型接入").length).toBe(2);

  await app.press("id:settings-back-section");
  await app.waitFor("id:settings-home");
  await app.press("id:settings-back-workspace");
  await app.waitFor("id:work-mode-sessions");
});

test("TUI: 768 是 shell 分组列 + 内容页签，页签可切换二级页", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 768);
  if (!app) return;
  await app.waitFor("id:settings-current");
  // At 768 NativeShell is no longer the phone layout: the groups live in its
  // secondary column, and the content owns the section tabs. There is no
  // separate group rail or section rail.
  expect(app.shows("id:native-secondary-nav")).toBe(true);
  expect(app.shows(settingsSecondaryGroup("models"))).toBe(true);
  expect(app.shows("id:settings-groups")).toBe(false);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  await openSettingsGroup(app, "skills");
  await app.waitFor("id:settings-section-plugins");
  await app.press("id:settings-section-plugins");
  await app.waitFor("id:settings-plugins");
});

test("TUI: 768 从真实壳进入设置——shell 分组列 + 内容页签，不是三栏", async () => {
  const app = await openShell(768);
  await app.waitFor("id:native-shell");
  // 768 is a full native sidebar; Settings is the last group/item.
  expect(app.shows("id:native-sidebar")).toBe(true);
  await openSettings(app);
  await app.waitFor("id:settings-page");
  // The shell's secondary column starts on the home, with the last visited
  // group highlighted; the content also carries every group card.
  expect(app.shows("id:native-secondary-nav")).toBe(true);
  expect(app.shows(settingsSecondaryGroup("models"))).toBe(true);
  await openSettingsSection(app, "models");
  await app.waitFor("id:settings-current");
  expect(app.shows(settingsSecondaryGroup("models"))).toBe(true);
  expect(app.shows("id:settings-groups")).toBe(false);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  await openSettingsGroup(app, "skills");
  await app.waitFor("id:settings-section-plugins");
  expect(app.shows(settingsSecondaryGroup("skills"))).toBe(true);
}, 30_000);

test("TUI: 1280 声明布局——全局侧栏 + 分组二级列 + 页签内容，旧 rail/卡片删除", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 1280);
  if (!app) return;
  await app.waitFor("id:settings-current");
  expect(app.shows("id:native-sidebar")).toBe(true);
  expect(app.shows("id:native-secondary-nav")).toBe(true);
  expect(app.shows(settingsSecondaryGroup("models"))).toBe(true);
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  // The old group rail, section rail, three-column split and glass card are
  // gone; the content owns the reading column.
  expect(app.shows("id:settings-groups")).toBe(false);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-split")).toBe(false);
  expect(app.shows("id:settings-content-card")).toBe(false);
  const content = app.layout("id:settings-content");
  expect(content).not.toBeNull();
  expect(content!.width).toBeGreaterThan(0);
  // Every group's localized label is present in the shell column, and the
  // group press still lands on its first section.
  for (const group of ["account", "models", "skills", "team", "appearance", "deployment"] as const) {
    expect(settingsGroupLabel(group).length).toBeGreaterThan(0);
    expect(app.shows(settingsSecondaryGroup(group))).toBe(true);
  }
  await openSettingsGroup(app, "appearance");
  await app.waitFor("id:settings-appearance");
  await backToSettingsHome(app);
  expect(app.shows("id:native-secondary-nav")).toBe(true);
});
