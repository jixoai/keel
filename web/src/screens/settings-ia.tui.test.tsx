// Settings IA acceptance (#145/#161): groups → sections → one page, the URL
// deep links, permission face, phone one-column layout, and the #147 split's
// restored/keyboard-persisted widths.
//
// The fixture transport answers the reads; the page under test is the real
// App, SettingsScreen and SettingsFrame. Locale is pinned to zh-CN so the
// assertions read the product copy rather than the test machine's language.
import { expect, open, test } from "nsh/test";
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
  for (const group of ["account", "models", "skills", "team", "appearance", "deployment"]) {
    expect(app.shows(`id:settings-group-${group}`)).toBe(true);
  }
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  const text = app.texts().join("\n");
  expect(text).toContain("账号与安全");
  expect(text).toContain("模型与 Provider");
  expect(text).toContain("技能与插件");
  expect(text).toContain("部署与诊断");

  // A group opens its first section, not a scroll of every component.
  await app.press("id:settings-group-skills");
  await app.waitFor("id:settings-section-skills");
  expect(app.shows("id:settings-section-plugins")).toBe(true);
  await app.press("id:settings-section-plugins");
  await app.waitFor("id:settings-plugins");
  // The breadcrumb names the group and the page.
  expect(app.texts()).toContain("插件");
  expect(app.texts()).toContain("技能与插件");

  // Back to the home keeps every section reachable.
  await app.press("id:settings-home-button");
  await app.waitFor("id:settings-home");
});

test("TUI: 深链 /settings/about 直接打开部署与诊断里的关于页", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/about", 1280);
  if (!app) return;
  await app.waitFor("id:settings-about");
  expect(app.shows("id:settings-group-deployment")).toBe(true);
  expect(app.shows("id:settings-section-about")).toBe(true);
  const text = app.texts().join("\n");
  expect(text).toContain("版本");
  expect(text).toContain("构建");
  // The page is its own address: the deep link did not land on the home.
  // The breadcrumb names the section, and the body is the about page.
  expect(app.shows("id:settings-about")).toBe(true);
});

test("TUI: 能力页是部署诊断的只读二级页，不再是设置一级分区", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/capabilities", 1280);
  if (!app) return;
  await app.waitFor("id:settings-capabilities");
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  expect(app.shows("id:settings-group-deployment")).toBe(true);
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
  expect(app.shows("id:settings-groups")).toBe(false);
  const card = app.layout("id:settings-content-card");
  expect(card).not.toBeNull();
  expect(card!.width).toBeLessThanOrEqual(390.5);

  await app.press("id:settings-group-models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-back-section")).toBe(true);
  // One column: the nav rail is not mounted beside the page.
  expect(app.shows("id:settings-groups")).toBe(false);

  await app.press("id:settings-back-section");
  await app.waitFor("id:settings-home");
  await app.press("id:settings-back-workspace");
  await app.waitFor("id:work-mode-sessions");
});

test("TUI: 768 是分组栏 + 页签（不是三栏），页签可切换二级页", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 768);
  if (!app) return;
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-groups")).toBe(true);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  await app.press("id:settings-group-skills");
  await app.waitFor("id:settings-section-plugins");
  await app.press("id:settings-section-plugins");
  await app.waitFor("id:settings-plugins");
});

test("TUI: 768 从真实壳进入设置——分组栏 + 页签，不是三栏", async () => {
  const app = await openShell(768);
  await app.waitFor("id:keel-system-bar");
  if (app.shows("id:books-mobile-settings")) {
    await app.press("id:books-mobile-settings");
  } else {
    // A narrow desktop starts with the primary list collapsed (issue #381):
    // the system bar's toggle opens it, then Settings is its footer entry.
    if (!app.shows("id:books-settings")) {
      await app.press("id:system-bar-primary-nav");
      await app.waitFor("id:books-rail");
    }
    await app.press("id:books-settings");
  }
  await app.waitFor("id:settings-page");
  if (app.shows("id:settings-back-section")) await app.press("id:settings-back-section");
  else if (app.shows("id:settings-home-button")) await app.press("id:settings-home-button");
  await app.press("id:settings-group-models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-groups")).toBe(true);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  await app.press("id:settings-group-skills");
  await app.waitFor("id:settings-section-plugins");
}, 30_000);

test("TUI: 1280 设置首页不重复二级栏，打开分组后才进入三栏", async () => {
  setLocale("zh-CN");
  const app = await openShell(1280);
  await app.waitFor("id:books-settings");
  await app.press("id:books-settings");
  await app.waitFor("id:settings-current");
  // The workspace entry lands on the remembered/default section; go home.
  await app.press("id:settings-home-button");
  await app.waitFor("id:settings-home");
  expect(app.shows("id:settings-groups")).toBe(true);
  // The home owns the group list; a second section rail beside it only
  // repeated the same six groups (DESIGN/UI-V3 §0.1 A3).
  expect(app.shows("id:settings-sections")).toBe(false);
  await app.press("id:settings-home-group-models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-sections")).toBe(true);
  expect(app.shows("id:settings-home")).toBe(false);
});

test("TUI: 三栏宽度恢复自 Storage，键盘步进写回宽度键", async () => {
  setLocale("zh-CN");
  const app = await openSettingsAt("/settings/models", 1280, {
    "keel:pane:left-nav-width-px": "244",
    "keel:pane:secondary-nav-width-px": "320",
  });
  if (!app) return;
  await app.waitFor("id:settings-current");
  // The #147 container restores each column before the first drag.
  expect(app.layout("id:settings-groups")?.width).toBe(244);
  expect(app.layout("id:settings-sections")?.width).toBe(320);

  // The grip is the keyboard path; Right is the 16px step, persisted.
  await app.press("id:pane-grip-0");
  await app.keyboard.press("ArrowRight");
  await app.waitUntil(
    () => app.storage()["keel:pane:left-nav-width-px"] === "260",
    { timeout: 3000 },
  );
  expect(app.layout("id:settings-groups")?.width).toBe(260);
  expect(app.layout("id:settings-sections")?.width).toBe(320);
});
