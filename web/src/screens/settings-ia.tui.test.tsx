// Settings IA acceptance (#145/#161, S2-B #528): groups → sections → one page,
// the section routes rendered through the real shell (the `/settings/<section>`
// URL table itself is pinned by `src/data/route.test.ts`; the TUI host cannot
// play `host.handlers`), permission face, phone one-column layout, and the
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
import { SETTINGS_GROUPS } from "./settings-nav";
import type { SettingsSection } from "./settings-nav";
import { contrastRatio } from "../ui/kit";
import { setLocale } from "nsh/i18n";
import appSourceUrl from "../../App.tsx?url";

/** The real shell with no embedding handlers. The TUI host cannot play an
 * embedding app's `host.handlers` (`ERR_NSH_TEST_UNSUPPORTED`), so every case
 * navigates through the shell's own settings door and group/section controls
 * (fixture launch params, which the TUI host does play, carry the state
 * switches). The `/settings/<section>` deep-link table itself is pinned by
 * `src/data/route.test.ts`; these cases pin the rendered pages those routes
 * open. */
const openShell = async (width: number, extraParams: Record<string, unknown> = {}) => {
  setLocale("zh-CN");
  return open("../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, ...extraParams } },
  });
};

/** Open settings through the real shell and land on the section named by the
 * shell's own navigation (not a `keel.route` handler). */
const openShellAt = async (
  section: SettingsSection | null,
  width: number,
  extraParams: Record<string, unknown> = {},
) => {
  const app = await openShell(width, extraParams);
  await app.waitFor("id:native-shell");
  await openSettings(app);
  if (section === null) {
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");
  } else {
    await openSettingsSection(app, section);
  }
  return app;
};

test("TUI: 设置首页是二级导航——六个分组，分组打开第一节；能力不在首页一级", async () => {
  const app = await openShellAt(null, 1280);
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

test("TUI: 关于页——从部署与诊断进入关于页，不落在首页（深链表见 route.test）", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  expect(app.shows(settingsSecondaryGroup("deployment"))).toBe(true);
  expect(app.shows("id:settings-section-about")).toBe(true);
  const text = app.texts().join("\n");
  expect(text).toContain("版本");
  expect(text).toContain("构建");
  // The page is its own address: navigating to it did not land on the home
  // (the `/settings/about` deep-link mapping is pinned by route.test.ts).
  // The breadcrumb names the section, and the body is the about page.
  expect(app.shows("id:settings-about")).toBe(true);
  expect(app.shows("id:settings-home")).toBe(false);
});

test("TUI: 能力页是部署诊断的只读二级页，不再是设置一级分区", async () => {
  const app = await openShellAt("capabilities", 1280);
  await app.waitFor("id:settings-capabilities");
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  expect(app.shows(settingsSecondaryGroup("deployment"))).toBe(true);
  expect(app.texts().join("\n")).toContain("（只读）");
});

test("TUI: 模型页空态——没有 Provider 时给出下一步，不伪造卡片", async () => {
  const app = await openShellAt("models", 1280, { fixtureEmptyProviders: true });
  await app.waitFor("id:providers-empty");
  expect(app.texts().join("\n")).toContain("还没有 Provider");
});

test("TUI: 权限不足的二级页显示权限面，而不是空白或报错", async () => {
  const app = await openShellAt("models", 1280, { denyModelRead: true });
  await app.waitFor("id:settings-section-permission");
  const text = app.texts().join("\n");
  expect(text).toContain("没有权限访问这个页面");
  expect(text).toContain("model.read");
  expect(app.shows("id:settings-current")).toBe(false);
});

test("TUI: 390 为单列——首页分组打开一节后可返回首页与工作区", async () => {
  const app = await openShell(390);
  await app.waitFor("id:native-shell");
  await openSettings(app);
  // The settings door lands on the remembered section; go home first.
  if (!app.shows("id:settings-home")) await backToSettingsHome(app);
  await app.waitFor("id:settings-home");
  // The phone layout hides the shell's secondary column; the content home is
  // the only group navigation.
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-content-card")).toBe(false);
  const content = app.layout("id:settings-content");
  expect(content).not.toBeNull();
  // The TUI engine lays out on an 8px cell grid, so 390 reports 392.
  expect(content!.width).toBeLessThanOrEqual(392.5);

  await openSettingsGroup(app, "models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-back-section")).toBe(true);
  // One column: the shell's nav column is not mounted beside the page.
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  // A one-section group has no tab strip at any width: the breadcrumb and the
  // page title are the only two “Model access” labels.
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  expect(app.shows("id:settings-section-models")).toBe(false);
  expect(app.texts().filter((text) => text === "模型接入").length).toBe(2);

  await app.press("id:settings-back-section");
  await app.waitFor("id:settings-home");
  await app.press("id:settings-back-workspace");
  await app.waitFor("id:work-mode-sessions");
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
  // Models is one section: no single-pill tab row.
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  await openSettingsGroup(app, "skills");
  await app.waitFor("id:settings-section-plugins");
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  expect(app.shows(settingsSecondaryGroup("skills"))).toBe(true);
}, 30_000);

test("TUI: 1280 声明布局——全局侧栏 + 分组二级列 + 内容，旧 rail/卡片删除", async () => {
  const app = await openShell(1280);
  await app.waitFor("id:native-shell");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  await openSettingsSection(app, "models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:native-sidebar")).toBe(true);
  expect(app.shows("id:native-secondary-nav")).toBe(true);
  expect(app.shows(settingsSecondaryGroup("models"))).toBe(true);
  // Models is one section: no single-pill tab row.
  expect(app.shows("id:settings-section-tabs")).toBe(false);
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
  expect(app.shows("id:settings-section-tabs")).toBe(true);
  await backToSettingsHome(app);
  expect(app.shows("id:native-secondary-nav")).toBe(true);
}, 30_000);

test("TUI: 390 英文设置面包屑只保留分组与分区，返回键仍在卡片内可点", async () => {
  // #602 slice 1: inside the 374 px floating card the English three-crumb
  // band squeezed the Back control out; the phone breadcrumb now drops the
  // duplicate root crumb (the shell toolbar already titles the page
  // "Settings") and keeps group > section.
  setLocale("en");
  try {
    const app = await open("../../App.tsx", {
      width: 390,
      height: 844,
      locale: "en",
      localeSettings: { languages: ["en"] },
      host: { params: { fixture: true } },
    });
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    await openSettings(app);
    await app.waitFor("id:settings-page");
    await openSettingsGroup(app, "models");
    await app.waitFor("id:settings-current");
    const crumb = (text: string) => app.shows(`id:settings-breadcrumb >> text:${text}`);
    expect(crumb("Models & providers")).toBe(true);
    expect(crumb("Model access")).toBe(true);
    // The root crumb is dropped on the phone band; the shell toolbar title
    // still names the page.
    expect(crumb("Settings")).toBe(false);
    expect(app.shows("id:settings-back-section")).toBe(true);
    const back = app.layout("id:settings-back-section");
    const card = app.layout("id:native-canvas");
    expect(back).toBeDefined();
    expect(card).toBeDefined();
    expect(back!.x).toBeGreaterThanOrEqual(card!.x);
    expect(back!.x + back!.width).toBeLessThanOrEqual(card!.x + card!.width);
    // The back control still navigates home.
    await app.press("id:settings-back-section");
    await app.waitFor("id:settings-home");
  } finally {
    setLocale("zh-CN");
  }
}, 60_000);

// ---- #602 slice 2: settings secondary nav inside the floating card -------

/** Read the shell's six groups rows and their accessible selected state. */
const secondaryState = (app: Awaited<ReturnType<typeof open>>) => {
  const nav = app.accessibility("id:native-secondary-nav");
  return {
    nav,
    rows: (nav?.children ?? []).map((row) => ({
      label: row.label ?? "",
      role: row.role ?? "",
      selected: row.selected,
      disabled: row.disabled,
    })),
    selected: (nav?.children ?? []).filter((row) => row.selected).map((row) => row.label ?? ""),
  };
};

test("TUI: 二级导航在浮层卡片内——1440/1280/1024/768 六组、点击切内容、选中态保持", async () => {
  for (const width of [1440, 1280, 1024, 768]) {
    const app = await openShell(width);
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    await openSettings(app);
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");

    // The floating card and its chrome exist; the settings page is fill with
    // no outer shell scroll; the secondary column is mounted inside the card
    // (not floatingPanels.right, which would render native-panel-right).
    expect(`${width}:canvas:${app.shows("id:native-canvas")}`).toBe(`${width}:canvas:true`);
    expect(`${width}:fill:${app.shows("id:native-shell-fill")}`).toBe(`${width}:fill:true`);
    expect(`${width}:outerscroll:${app.shows("id:native-shell-scroll")}`).toBe(`${width}:outerscroll:false`);
    expect(`${width}:panelright:${app.shows("id:native-panel-right")}`).toBe(`${width}:panelright:false`);
    expect(`${width}:panelbottom:${app.shows("id:native-panel-bottom")}`).toBe(`${width}:panelbottom:false`);
    expect(`${width}:secondary:${app.shows("id:native-secondary-nav")}`).toBe(`${width}:secondary:true`);

    const card = app.layout("id:native-canvas");
    const secondary = app.layout("id:native-secondary-nav");
    const content = app.layout("id:settings-content");
    expect(`${width}:card:${!!card}`).toBe(`${width}:card:true`);
    expect(`${width}:secondary_layout:${!!secondary}`).toBe(`${width}:secondary_layout:true`);
    // The secondary column's frame sits inside the card's frame.
    expect(`${width}:secondaryInCard:${secondary!.x >= card!.x && secondary!.x + secondary!.width <= card!.x + card!.width + 0.5}`).toBe(`${width}:secondaryInCard:true`);
    // The content starts at/right of the secondary column inside the card.
    expect(`${width}:contentInCard:${content!.x >= secondary!.x && content!.x + content!.width <= card!.x + card!.width + 0.5}`).toBe(`${width}:contentInCard:true`);

    // Six groups, localized labels, one selected row on the home (the last
    // visited group; models is the default landing section).
    const initial = secondaryState(app);
    expect(`${width}:navRole:${initial.nav?.role}`).toBe(`${width}:navRole:navigation`);
    expect(`${width}:rowCount:${initial.rows.length}`).toBe(`${width}:rowCount:6`);
    for (const group of SETTINGS_GROUPS) {
      expect(`${width}:row:${group.id}:${initial.rows.some((row) => row.label === settingsGroupLabel(group.id))}`).toBe(`${width}:row:${group.id}:true`);
    }
    expect(`${width}:allButtons:${initial.rows.every((row) => row.role === "button")}`).toBe(`${width}:allButtons:true`);
    expect(`${width}:selectedCount:${initial.selected.length}`).toBe(`${width}:selectedCount:1`);
    expect(`${width}:homeSelected:${initial.selected[0] === settingsGroupLabel("models")}`).toBe(`${width}:homeSelected:true`);

    // Press a group row: the settings content changes (a real body mounts)
    // and the selected state moves to that row; the nav stays in the card.
    const homeText = app.texts().join("\n");
    await app.press(settingsSecondaryGroup("appearance"));
    await app.waitFor("id:settings-appearance");
    const pressed = secondaryState(app);
    expect(`${width}:pressedSelected:${pressed.selected.length === 1 && pressed.selected[0] === settingsGroupLabel("appearance")}`).toBe(`${width}:pressedSelected:true`);
    expect(`${width}:stillInCard:${app.shows("id:native-secondary-nav") && app.layout("id:native-secondary-nav")!.x >= app.layout("id:native-canvas")!.x}`).toBe(`${width}:stillInCard:true`);
    expect(`${width}:body:${app.shows("id:settings-appearance")}`).toBe(`${width}:body:true`);
    expect(`${width}:contentChanged:${!app.texts().join("\n").includes("当前登录的账号，以及这台部署持有的密钥。") && app.texts().join("\n") !== homeText}`).toBe(`${width}:contentChanged:true`);
    expect(`${width}:tabs:${app.shows("id:settings-section-tabs")}`).toBe(`${width}:tabs:true`);
    // The content column is the single inner scroll (no second content scroll
    // beside it in the card is asserted by the web suite; here the page stays
    // inside the card and the width stays positive).
    expect(`${width}:contentWidth:${app.layout("id:settings-content")!.width > 0}`).toBe(`${width}:contentWidth:true`);

    // A second press (same group's second section tab) keeps the group
    // selected and changes the body again.
    const bodyText = app.texts().join("\n");
    await app.press("id:settings-section-general");
    await app.waitFor("id:settings-general");
    const again = secondaryState(app);
    expect(`${width}:tabSelected:${again.selected[0] === settingsGroupLabel("appearance")}`).toBe(`${width}:tabSelected:true`);
    expect(`${width}:tabBody:${!app.texts().join("\n").includes("主题跟随系统，或固定为浅色 / 深色；选择会被记住，下次启动照此显示。") && app.texts().join("\n") !== bodyText}`).toBe(`${width}:tabBody:true`);
  }
}, 180_000);

test("TUI: 二级导航在 ≤767 手机带隐藏，内容内分组首页仍可进组与返回", async () => {
  // The shell's phone band is <=767 (singleColumn); the TUI host lays out on
  // an 8px cell grid, so 767 rounds to 768 there and the 767 boundary itself
  // is pinned by the web suite (`settings-nav-floating.web.test.tsx`). 390,
  // 640 and 759 are the phone-band TUI widths.
  for (const width of [390, 640, 759]) {
    const app = await openShell(width);
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    await openSettings(app);
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");
    expect(`${width}:secondary:${app.shows("id:native-secondary-nav")}`).toBe(`${width}:secondary:false`);
    expect(`${width}:canvas:${app.shows("id:native-canvas")}`).toBe(`${width}:canvas:true`);
    expect(`${width}:fill:${app.shows("id:native-shell-fill")}`).toBe(`${width}:fill:true`);
    expect(`${width}:mobile:${app.shows("id:native-mobile-nav")}`).toBe(`${width}:mobile:true`);
    // The in-content home carries every group card.
    for (const group of SETTINGS_GROUPS) {
      expect(`${width}:groupCard:${group.id}:${app.shows(`id:settings-group-${group.id}`)}`).toBe(`${width}:groupCard:${group.id}:true`);
    }
    // The content column fits the floating card (card content width: 376 TUI
    // cells at 390 on the 8px grid, measured; the ≤392.5 bound of the 390 case
    // stays card-content-relative).
    const card = app.layout("id:native-canvas");
    const content = app.layout("id:settings-content");
    expect(`${width}:card:${!!card}`).toBe(`${width}:card:true`);
    expect(`${width}:contentInCard:${content!.x >= card!.x && content!.x + content!.width <= card!.x + card!.width + 0.5}`).toBe(`${width}:contentInCard:true`);
    if (width === 390) {
      expect(`390:contentWidth:${Math.abs(content!.width - 376) <= 0.5}`).toBe("390:contentWidth:true");
      expect(`390:contentWidthBound:${content!.width <= 392.5}`).toBe("390:contentWidthBound:true");
    }

    // Open a group from the content home, land in the section, return home
    // and to the workspace: the phone path stays in-content.
    await app.press("id:settings-group-appearance");
    await app.waitFor("id:settings-appearance");
    expect(`${width}:stillNoSecondary:${app.shows("id:native-secondary-nav")}`).toBe(`${width}:stillNoSecondary:false`);
    expect(`${width}:tabs:${app.shows("id:settings-section-tabs")}`).toBe(`${width}:tabs:true`);
    expect(`${width}:bodyInCard:${app.layout("id:settings-appearance")!.x >= card!.x && app.layout("id:settings-appearance")!.x + app.layout("id:settings-appearance")!.width <= card!.x + card!.width + 0.5}`).toBe(`${width}:bodyInCard:true`);
    await app.press("id:settings-back-section");
    await app.waitFor("id:settings-home");
    expect(`${width}:homeBack:${app.shows("id:settings-home")}`).toBe(`${width}:homeBack:true`);
    await app.press("id:settings-back-workspace");
    await app.waitFor("id:work-mode-sessions");
  }
}, 120_000);

test("TUI: 设置浮层卡片明暗对比——卡片/标题/说明/选中行在浅深两色均达 WCAG AA", async () => {
  for (const scheme of ["light", "dark"] as const) {
    const app = await open("../../App.tsx", {
      width: 1280,
      height: 900,
      locale: "zh-CN",
      localeSettings: { languages: ["zh-CN"] },
      storage: { "keel:appearance": scheme },
      host: { params: { fixture: true } },
    });
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    await openSettings(app);
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");

    // The card face follows the appearance and differs between light/dark.
    const cardBg = app.viewStyle("id:native-canvas")?.backgroundColor ?? null;
    expect({ scheme, cardBg: cardBg !== null }).toEqual({ scheme, cardBg: true });
    if (scheme === "light") expect(cardBg).not.toBe("#0d0d0dff");
    if (scheme === "dark") expect(cardBg).toBe("#0d0d0dff");

    // The selected secondary row paints glass-state (not the plain row); its
    // ink clears AA on the card face, and the muted home description clears AA.
    const selectedRow = app.viewStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("models")}`);
    const plainRow = app.viewStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("account")}`);
    expect({ scheme, selected: selectedRow?.backgroundColor !== undefined }).toEqual({ scheme, selected: true });
    expect({ scheme, plain: plainRow?.backgroundColor ?? null }).toEqual({ scheme, plain: null });

    const titles: Array<[string, string]> = [
      ["nav-active", `id:native-secondary-nav >> label:${settingsGroupLabel("models")} >> text:${settingsGroupLabel("models")}`],
      ["home-title", `id:settings-group-account >> text:${settingsGroupLabel("account")}`],
      ["home-desc", `id:settings-group-account >> text:当前登录的账号，以及这台部署持有的密钥。`],
    ];
    for (const [name, selector] of titles) {
      const ink = app.spanStyle(selector)?.color ?? null;
      expect({ scheme, name, ink: ink !== null }).toEqual({ scheme, name, ink: true });
      const ratio = contrastRatio(ink!, cardBg!);
      expect({ scheme, name, aa: ratio >= 4.5, ratio: Number(ratio.toFixed(2)) }).toEqual({ scheme, name, aa: true, ratio: Number(ratio.toFixed(2)) });
    }
  }
}, 120_000);

test("TUI: 设置二级导航静态审计——secondaryNav 保持原生 slot，无 floatingPanels/UnifiedShell", async () => {
  const response = await fetch(appSourceUrl);
  const source = await response.text();
  expect(source.length).toBeGreaterThan(1000);
  // The product shell keeps the settings groups as the NativeShell's native
  // secondaryNav slot (never floatingPanels.right) and stays on the one
  // NativeShell (never UnifiedShell). Comments are stripped so a word in a
  // comment cannot satisfy the audit.
  const stripped = source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  expect(stripped).toContain("settingsSecondaryNav(activeSettingsSection(), activeSettingsGroup(), openSettingsGroup)");
  expect(stripped.includes("floatingPanels")).toBe(false);
  expect(stripped.includes("<UnifiedShell")).toBe(false);
  expect(stripped.includes("windowBackdrop")).toBe(false);
  // Exactly one NativeShell, carrying floatingCanvas as its own prop line.
  const tags = stripped.match(/<NativeShell[\s\S]*?<\/NativeShell>/g) ?? [];
  expect(tags.length).toBe(1);
  expect((stripped.match(/<NativeShell\b/g) ?? []).length).toBe(1);
  expect(/^\s*floatingCanvas\s*$/m.test(tags[0] ?? "")).toBe(true);
});
