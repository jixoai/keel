// Settings IA acceptance (#145/#161, S2-B #528, #672 tree nav): groups →
// sections → one page, the section routes rendered through the real shell (the
// `/settings/<section>` URL table itself is pinned by `src/data/route.test.ts`;
// the TUI host cannot play `host.handlers`), permission face, phone one-column
// layout, and the two-level navigation tree (dock at ≥1280, inline home and
// left drawer sheet below 1280; no page-internal tab strip, no flat settings
// `secondaryNav` column).
//
// The fixture transport answers the reads; the page under test is the real
// App, SettingsScreen and SettingsFrame. Locale is pinned to zh-CN so the
// assertions read the product copy rather than the test machine's language.
import { expect, open, test } from "nsh/test";
import { openSettings } from "./shell-test-helpers";
import {
  backToSettingsHome,
  openSettingsGroup,
  openSettingsSection,
  settingsGroupLabel,
  settingsNavTree,
  settingsSectionLabel,
  settingsTreeGroup,
  settingsTreeGroupRow,
  settingsTreeSection,
  settingsTreeSectionRow,
} from "./settings-test-helpers";
import { SETTINGS_GROUPS, SETTINGS_SECTIONS } from "./settings-nav";
import type { SettingsSection } from "./settings-nav";
import { contrastRatio } from "../ui/kit";
import { setLocale } from "nsh/i18n";
import appSourceUrl from "../../App.tsx?url";
import settingsSourceUrl from "../weights/settings/screen.tsx?url";
import updatePanelSourceUrl from "../weights/settings/update-panel.tsx?url";

/** The real shell with no embedding handlers. The TUI host cannot play an
 * embedding app's `host.handlers` (`ERR_NSH_UNSUPPORTED`), so every case
 * navigates through the shell's own settings door and the tree's rows
 * (fixture launch params, which the TUI host does play, carry the state
 * switches). */
const openShell = async (width: number, extraParams: Record<string, unknown> = {}) => {
  setLocale("zh-CN");
  return open("../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, ...extraParams } },
  });
};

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

/** Whether a testID exists in the layout tree (a zero-size marker view is not
 * a press target, so `layout()` skips it; the tree still carries the node). */
const hasNode = (app: Awaited<ReturnType<typeof open>>, testID: string): boolean => {
  type Node = { testID?: string; children?: Node[] };
  const walk = (nodes: Node[]): boolean =>
    nodes.some((node) => node.testID === testID || walk(node.children ?? []));
  return walk(app.layoutTree() as unknown as Node[]);
};

test("TUI: 1280 设置首页——树列 + 内容，树列出 6 个一级分组，能力不是一级", async () => {
  const app = await openShellAt(null, 1280);
  await app.waitFor("id:settings-home");
  // The docked tree column is the page's own leading column inside the card;
  // the flat shell secondary column is no longer used for settings.
  expect(app.shows("id:settings-nav")).toBe(true);
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-nav-tree")).toBe(true);
  expect(app.shows(settingsNavTree())).toBe(true);
  const tree = app.accessibility("id:settings-nav-tree");
  expect(tree?.role).toBe("tree");
  // All six groups are tree rows with their localised accessible labels.
  for (const group of SETTINGS_GROUPS) {
    const row = app.accessibility(`id:settings-nav-tree >> role:treeitem[${settingsGroupLabel(group.id)}]`);
    expect({ group: group.id, exists: row !== null }).toEqual({ group: group.id, exists: true });
    expect({ group: group.id, role: row?.role }).toEqual({ group: group.id, role: "treeitem" });
  }
  // The default-expanded group (models) shows its one section nested under it;
  // the other groups are collapsed.
  expect(app.shows(settingsTreeSection("models"))).toBe(true);
  expect(app.shows(settingsTreeSection("plugins"))).toBe(false);
  expect(app.accessibility(settingsTreeGroup("models"))?.expanded).toBe(true);
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
  expect(app.accessibility(settingsTreeGroup("models"))?.level).toBe(1);
  expect(app.accessibility(settingsTreeSection("models"))?.level).toBe(2);
  // 能力 is a section, never a first-level row; the home still carries the
  // group map as its landing at ≥1280.
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  const text = app.texts().join("\n");
  expect(text).toContain("账号与安全");
  expect(text).toContain("模型与 Provider");
  expect(text).toContain("技能与插件");
  expect(text).toContain("部署与诊断");
  // No page-internal section tabs anywhere.
  expect(app.shows("id:settings-section-tabs")).toBe(false);

  // Pressing a collapsed group expands it without navigating; its sections
  // appear nested under the group.
  await app.press(settingsTreeGroupRow("skills"));
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
  expect(app.shows(settingsTreeSection("skills"))).toBe(true);
  expect(app.shows(settingsTreeSection("plugins"))).toBe(true);
  expect(app.shows("id:settings-home")).toBe(true);
  // The expanded set is persisted per device.
  expect(app.storage()["keel:settings:nav-expanded-groups"]).toContain("skills");

  // Press a section row: the content becomes that section; the breadcrumb
  // names the group and the section.
  await app.press(settingsTreeSectionRow("plugins"));
  await app.waitFor("id:settings-plugins");
  expect(app.shows("id:settings-home")).toBe(false);
  expect(app.accessibility(settingsTreeSection("plugins"))?.selected).toBe(true);
  // The active row keeps its current check (its testID is on the inner row
  // content; shows() only matches visible views, so assert layout presence).
  expect(hasNode(app, "settings-nav-current-section-plugins")).toBe(true);
  expect(app.texts()).toContain("插件");
  expect(app.texts()).toContain("技能与插件");
  // The tree stays docked beside the content on the section page.
  expect(app.shows("id:settings-nav")).toBe(true);

  // A second section of the same group opens without collapsing the group.
  await app.press(settingsTreeSectionRow("skills"));
  await app.waitFor("id:settings-skills");
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
  expect(hasNode(app, "settings-nav-current-section-skills")).toBe(true);

  // Collapsing the group hides its sections; the owning group then carries the
  // current marker of its active section.
  await app.press(settingsTreeGroupRow("skills"));
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
  expect(app.shows(settingsTreeSection("plugins"))).toBe(false);
  expect(hasNode(app, "settings-nav-current-group-skills")).toBe(true);

  // Back to the home keeps every section reachable through the tree.
  await app.press("id:settings-home-button");
  await app.waitFor("id:settings-home");
  expect(app.shows("id:settings-group-models")).toBe(true);
}, 60_000);

test("TUI: 关于页——从树进入关于页，不落在首页（真实路由入口见 /settings/secrets 用例）", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  expect(app.shows(settingsTreeGroup("deployment"))).toBe(true);
  expect(hasNode(app, "settings-nav-current-section-about")).toBe(true);
  const text = app.texts().join("\n");
  expect(text).toContain("版本");
  expect(text).toContain("构建");
  expect(app.shows("id:settings-about")).toBe(true);
  expect(app.shows("id:settings-home")).toBe(false);
  // The about page belongs to the deployment group, which the deep link must
  // have revealed.
  expect(app.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(true);
}, 30_000);

test("TUI: 能力页是部署诊断的只读二级页，不再是设置一级分区", async () => {
  const app = await openShellAt("capabilities", 1280);
  await app.waitFor("id:settings-capabilities");
  expect(app.shows("id:settings-group-capabilities")).toBe(false);
  expect(app.shows(settingsTreeGroup("deployment"))).toBe(true);
  expect(app.texts().join("\n")).toContain("（只读）");
}, 30_000);

test("TUI: 模型页空态——没有 Provider 时给出下一步，不伪造卡片", async () => {
  const app = await openShellAt("models", 1280, { fixtureEmptyProviders: true });
  await app.waitFor("id:providers-empty");
  expect(app.texts().join("\n")).toContain("还没有 Provider");
});

test("TUI: 权限不足的二级页显示权限面，树行带锁标记且仍可按下", async () => {
  const app = await openShellAt("models", 1280, { denyModelRead: true });
  await app.waitFor("id:settings-section-permission");
  const text = app.texts().join("\n");
  expect(text).toContain("没有权限访问这个页面");
  expect(text).toContain("model.read");
  expect(app.shows("id:settings-current")).toBe(false);
  // The tree row is present and marked locked, not hidden or faked as open;
  // pressing it keeps showing the page-level permission face.
  expect(hasNode(app, "settings-nav-locked-models")).toBe(true);
  await app.press(settingsTreeSectionRow("models"));
  expect(hasNode(app, "settings-nav-locked-models")).toBe(true);
  expect(app.shows("id:settings-section-permission")).toBe(true);
  expect(app.shows("id:settings-current")).toBe(false);
  // A section without a permission key is not marked locked.
  expect(hasNode(app, "settings-nav-locked-account")).toBe(false);
}, 30_000);

test("TUI: 390 为单列——首页是同一棵树，进入分区可返回首页与工作区", async () => {
  const app = await openShell(390);
  await app.waitFor("id:native-shell");
  await openSettings(app);
  if (!app.shows("id:settings-home")) await backToSettingsHome(app);
  await app.waitFor("id:settings-home");
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-content-card")).toBe(false);
  // The phone band has no docked column; the home is the single-column tree.
  expect(app.shows("id:settings-nav")).toBe(false);
  expect(app.shows("id:settings-nav-sheet")).toBe(false);
  expect(app.shows("id:settings-home-nav")).toBe(true);
  expect(app.shows("id:settings-nav-tree")).toBe(true);
  expect(app.accessibility(settingsTreeGroup("models"))?.role).toBe("treeitem");
  const content = app.layout("id:settings-content");
  expect(content).not.toBeNull();
  expect(content!.width).toBeLessThanOrEqual(392.5);

  await app.press(settingsTreeGroupRow("models"));
  if (!app.shows(settingsTreeSectionRow("models"))) await app.press(settingsTreeGroupRow("models"));
  await app.press(settingsTreeSectionRow("models"));
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-back-section")).toBe(true);
  // One column: the shell's nav column is not mounted beside the page, and no
  // page-internal section tabs exist.
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  expect(app.shows("id:settings-section-models")).toBe(false);
  // The drawer is the same tree opened from the breadcrumb's nav action.
  expect(app.shows("id:settings-nav-button")).toBe(true);
  await app.press("id:settings-nav-button");
  await app.waitFor("id:settings-nav-sheet");
  expect(app.shows("id:settings-nav-tree")).toBe(true);
  expect(app.shows("id:settings-nav-sheet")).toBe(true);
  // Press a section inside the drawer: the drawer closes and the content moves.
  await app.press(settingsTreeGroupRow("account"));
  await app.press(settingsTreeSectionRow("account"));
  await app.waitFor("id:settings-account");
  expect(app.shows("id:settings-nav-sheet")).toBe(false);
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  expect(app.texts().filter((text) => text === "模型接入").length).toBeLessThanOrEqual(2);

  await app.press("id:settings-back-section");
  await app.waitFor("id:settings-home");
  await app.press("id:settings-back-workspace");
  await app.waitFor("id:work-mode-sessions");
}, 60_000);

test("TUI: 768/1024 从真实壳进入设置——首页单列树，分区页抽屉，无三栏", async () => {
  for (const width of [768, 1024]) {
    const app = await openShell(width);
    await app.waitFor("id:native-shell", { timeout: 30_000 });
    expect(app.shows("id:native-sidebar")).toBe(true);
    await openSettings(app);
    await app.waitFor("id:settings-page");
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");
    // The shell's secondary column is never the settings nav; the narrow card
    // is too tight for a docked tree, so the home is the inline tree.
    expect(`${width}:secondary:${app.shows("id:native-secondary-nav")}`).toBe(`${width}:secondary:false`);
    expect(`${width}:docked:${app.shows("id:settings-nav")}`).toBe(`${width}:docked:false`);
    expect(`${width}:homeNav:${app.shows("id:settings-home-nav")}`).toBe(`${width}:homeNav:true`);
    expect(`${width}:tree:${app.shows("id:settings-nav-tree")}`).toBe(`${width}:tree:true`);
    expect(`${width}:tabs:${app.shows("id:settings-section-tabs")}`).toBe(`${width}:tabs:false`);
    // Open a section from the inline tree: the section page shows the nav
    // action; the drawer holds the same tree and closes on a section press.
    await app.press(settingsTreeGroupRow("skills"));
    expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
    await app.press(settingsTreeSectionRow("plugins"));
    await app.waitFor("id:settings-plugins");
    expect(`${width}:navButton:${app.shows("id:settings-nav-button")}`).toBe(`${width}:navButton:true`);
    expect(`${width}:bodyTabs:${app.shows("id:settings-section-tabs")}`).toBe(`${width}:bodyTabs:false`);
    await app.press("id:settings-nav-button");
    await app.waitFor("id:settings-nav-sheet");
    expect(`${width}:sheetTree:${app.shows(settingsTreeSectionRow("skills"))}`).toBe(`${width}:sheetTree:true`);
    await app.press(settingsTreeGroupRow("appearance"));
    await app.press(settingsTreeSectionRow("general"));
    await app.waitFor("id:settings-general");
    expect(`${width}:sheetClosed:${app.shows("id:settings-nav-sheet")}`).toBe(`${width}:sheetClosed:false`);
    expect(`${width}:old rails:${app.shows("id:settings-groups") || app.shows("id:settings-sections") || app.shows("id:settings-split") || app.shows("id:settings-content-card")}`).toBe(`${width}:old rails:false`);
  }
}, 90_000);

test("TUI: 1280 声明布局——全局侧栏 + 卡片内树列 + 内容，旧 rail/卡片/页签删除", async () => {
  const app = await openShell(1280);
  await app.waitFor("id:native-shell");
  await openSettings(app);
  await app.waitFor("id:settings-page");
  await openSettingsSection(app, "models");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:native-sidebar")).toBe(true);
  expect(app.shows("id:native-secondary-nav")).toBe(false);
  expect(app.shows("id:settings-nav")).toBe(true);
  expect(app.shows("id:settings-nav-tree")).toBe(true);
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  expect(app.shows("id:settings-groups")).toBe(false);
  expect(app.shows("id:settings-sections")).toBe(false);
  expect(app.shows("id:settings-split")).toBe(false);
  expect(app.shows("id:settings-content-card")).toBe(false);
  const nav = app.layout("id:settings-nav");
  const content = app.layout("id:settings-content");
  const card = app.layout("id:native-canvas");
  expect(nav).not.toBeNull();
  expect(content).not.toBeNull();
  expect(card).not.toBeNull();
  // The docked tree column is inside the card and sits left of the content.
  expect(nav!.x).toBeGreaterThanOrEqual(card!.x - 0.5);
  expect(nav!.x + nav!.width).toBeLessThanOrEqual(content!.x + 0.5);
  expect(content!.x + content!.width).toBeLessThanOrEqual(card!.x + card!.width + 0.5);
  expect(content!.width).toBeGreaterThan(0);
  for (const group of SETTINGS_GROUPS) {
    expect(app.shows(settingsTreeGroup(group.id))).toBe(true);
  }
  await openSettingsGroup(app, "appearance");
  await app.waitFor("id:settings-appearance");
  expect(app.accessibility(settingsTreeGroup("appearance"))?.expanded).toBe(true);
  expect(app.shows("id:settings-section-tabs")).toBe(false);
  await backToSettingsHome(app);
  expect(app.shows("id:settings-nav")).toBe(true);
}, 60_000);

test("TUI: 1280 全部展开——树列在列内滚动，最末分区（关于）可达", async () => {
  // All six groups expanded: 6 groups + 14 sections = 20 rows × 44 = 892 px
  // plus frame padding exceeds the 832 px nav column, so sg Tree's own list
  // scrolls and the last section (关于) is reachable by scrolling the tree,
  // without the column growing past the card (the P1 find of review #678).
  setLocale("zh-CN");
  const app = await open("../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:settings:nav-expanded-groups": JSON.stringify(SETTINGS_GROUPS.map((group) => group.id)) },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await openSettings(app);
  if (!app.shows("id:settings-home")) await backToSettingsHome(app);
  await app.waitFor("id:settings-home");
  // All six groups are expanded except the direct team group (its row IS the
  // destination, so it has no child rows). Read the tree by level: level 1 is
  // the groups, level 2 the nested sections of the folder groups (#713).
  const treeNode = app.accessibility("id:settings-nav-tree");
  const level1 = (treeNode?.children ?? []).filter((node) => node.role === "treeitem" && node.level === 1);
  const level2 = (treeNode?.children ?? []).filter((node) => node.role === "treeitem" && node.level === 2);
  expect(level1.length).toBe(SETTINGS_GROUPS.length);
  const folders = level1.filter((node) => node.expanded === true);
  expect(folders.length).toBe(SETTINGS_GROUPS.length - 1);
  expect(level2.length).toBe(SETTINGS_SECTIONS.length - 1);
  const card = app.layout("id:native-canvas")!;
  const nav = app.layout("id:settings-nav")!;
  const tree = app.layout("id:settings-nav-tree")!;
  expect(nav).not.toBeNull();
  expect(tree).not.toBeNull();
  // The docked column stays inside the card's height: the tree does not spill
  // past the nav column; the column shows exactly its own scroll pane.
  expect(nav.y).toBeGreaterThanOrEqual(card.y - 0.5);
  expect(nav.y + nav.height).toBeLessThanOrEqual(card.y + card.height + 0.5);
  expect(tree.y).toBeGreaterThanOrEqual(nav.y - 0.5);
  expect(tree.y + tree.height).toBeLessThanOrEqual(nav.y + nav.height + 0.5);
  // Scroll the tree's list to its end, then press the last section (关于).
  const aboutRow = () => app.layout(settingsTreeSectionRow("about"));
  for (let i = 0; i < 40; i += 1) {
    const row = aboutRow();
    if (row && !row.clipped) break;
    // sg Tree scrolls its own list viewport (role=tree); the test scrolls it.
    await app.scroll("id:settings-nav-tree", 200);
  }
  const about = aboutRow();
  expect(about).not.toBeNull();
  expect(about!.clipped).toBe(false);
  await app.press(settingsTreeSectionRow("about"));
  await app.waitFor("id:settings-about", { timeout: 15_000 });
  expect(app.shows("id:settings-about")).toBe(true);
  expect(app.accessibility(settingsTreeSection("about"))?.selected).toBe(true);
  // Pressing a section does not change the page's own scroll position on the
  // tree: the about row stays reachable after the section opens.
  expect(app.shows("id:settings-nav")).toBe(true);
}, 60_000);

test("TUI: 390 英文设置面包屑只保留分组与分区，返回键仍在卡片内可点", async () => {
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
    if (!app.shows("id:settings-home")) await backToSettingsHome(app);
    await app.waitFor("id:settings-home");
    if (!app.shows(settingsTreeSectionRow("models"))) await app.press(settingsTreeGroupRow("models"));
    await app.press(settingsTreeSectionRow("models"));
    await app.waitFor("id:settings-current");
    const crumb = (text: string) => app.shows(`id:settings-breadcrumb >> text:${text}`);
    expect(crumb("Models & providers")).toBe(true);
    expect(crumb("Model access")).toBe(true);
    expect(crumb("Settings")).toBe(false);
    expect(app.shows("id:settings-back-section")).toBe(true);
    const back = app.layout("id:settings-back-section");
    const card = app.layout("id:native-canvas");
    expect(back).toBeDefined();
    expect(card).toBeDefined();
    expect(back!.x).toBeGreaterThanOrEqual(card!.x);
    expect(back!.x + back!.width).toBeLessThanOrEqual(card!.x + card!.width);
    await app.press("id:settings-back-section");
    await app.waitFor("id:settings-home");
  } finally {
    setLocale("zh-CN");
  }
}, 60_000);

// ---- #672: keyboard, persistence, deep link reveal -------------------------

test("TUI: 树键盘——上下移动光标、左右展开/收起、Enter 进入分区", async () => {
  const app = await openShellAt(null, 1280);
  await app.waitFor("id:settings-home");
  // Focus the tree by pressing the group row, then drive it with the keys.
  await app.press(settingsTreeGroupRow("account"));
  expect(app.accessibility(settingsTreeGroup("account"))?.expanded).toBe(true);
  await app.press(settingsTreeGroupRow("account"));
  expect(app.accessibility(settingsTreeGroup("account"))?.expanded).toBe(false);
  // Pressing a row gives the tree the keyboard focus; Down moves the cursor
  // from the active destination row to the next shown row.
  const tree = app.accessibility("id:settings-nav-tree");
  expect(tree?.role).toBe("tree");
  // Collapse everything so the rows are the six groups in order, then walk.
  await app.press(settingsTreeGroupRow("models"));
  expect(app.accessibility(settingsTreeGroup("models"))?.expanded).toBe(false);
  // Home selects the first enabled row (账号与安全).
  await app.keyboard.press("home");
  expect(app.accessibility(settingsTreeGroup("account"))?.selected).toBe(true);
  await app.keyboard.press("down");
  expect(app.accessibility(settingsTreeGroup("models"))?.selected).toBe(true);
  // Up returns the cursor to the previous shown row (账号与安全).
  await app.keyboard.press("up");
  expect(app.accessibility(settingsTreeGroup("account"))?.selected).toBe(true);
  await app.keyboard.press("down");
  expect(app.accessibility(settingsTreeGroup("models"))?.selected).toBe(true);
  // Right on a collapsed folder expands it (without selecting a child yet).
  await app.keyboard.press("right");
  expect(app.accessibility(settingsTreeGroup("models"))?.expanded).toBe(true);
  // Down moves into its child (模型接入); Enter opens the leaf.
  await app.keyboard.press("down");
  expect(app.accessibility(settingsTreeSection("models"))?.selected).toBe(true);
  await app.keyboard.press("enter");
  await app.waitFor("id:settings-current");
  expect(app.shows("id:settings-home")).toBe(false);
  // Left collapses the expanded group and moves to the parent.
  await app.keyboard.press("home");
  await app.keyboard.press("down");
  await app.keyboard.press("left");
  expect(app.accessibility(settingsTreeGroup("models"))?.expanded).toBe(false);
  // Space toggles the focused folder back open.
  await app.keyboard.press("space");
  expect(app.accessibility(settingsTreeGroup("models"))?.expanded).toBe(true);
}, 60_000);

test("TUI: 设备记忆的展开集合在重新打开后保留；用户从树展开/收起都会写回 Storage", async () => {
  const app = await open("../../App.tsx", {
    width: 1280,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:settings:nav-expanded-groups": JSON.stringify(["account", "appearance"]) },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await openSettings(app);
  if (!app.shows("id:settings-home")) await backToSettingsHome(app);
  await app.waitFor("id:settings-home");
  // The stored set is restored from Storage: the two remembered groups are
  // open (the route entry at the remembered section may also reveal its owner,
  // which is `models`, the default landing stay).
  expect(app.accessibility(settingsTreeGroup("account"))?.expanded).toBe(true);
  expect(app.accessibility(settingsTreeGroup("appearance"))?.expanded).toBe(true);
  expect(app.storage()["keel:settings:nav-expanded-groups"]).toContain("account");
  expect(app.storage()["keel:settings:nav-expanded-groups"]).toContain("appearance");
  // A route entry reveals its owning group: opening a section from the tree
  // (`about` lives in `deployment`) expands that group and remembers it.
  await app.press(settingsTreeGroupRow("deployment"));
  expect(app.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(true);
  await app.press(settingsTreeSectionRow("about"));
  await app.waitFor("id:settings-about");
  expect(app.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(true);
  expect(app.storage()["keel:settings:nav-expanded-groups"]).toContain("deployment");
  // Collapse a group: the shrink is persisted too.
  await app.press(settingsTreeGroupRow("appearance"));
  expect(app.accessibility(settingsTreeGroup("appearance"))?.expanded).toBe(false);
  expect(app.storage()["keel:settings:nav-expanded-groups"]).not.toContain("appearance");
}, 60_000);

test("TUI: 路由进入 /settings/secrets 时展开归属分组并选中该分区", async () => {
  // A real route entry (not a press-first flow): the harness applies the route
  // `/settings/secrets` before the real App mounts, exactly as the page's
  // `keel.route` boot applies a deep link (route.test pins the URL table).
  // The stored expanded set is empty, so the account group only opens because
  // the route entry's section owns it.
  setLocale("zh-CN");
  const app = await open("./settings-route-entry.harness.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:settings:nav-expanded-groups": JSON.stringify([]) },
    host: { params: { fixture: true, section: "secrets" } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await app.waitFor("id:settings-page");
  await app.waitFor("id:settings-secrets", { timeout: 15_000 });
  // The route's section is selected and its owning group (account) revealed
  // even though the stored set explicitly collapsed every group.
  expect(app.accessibility(settingsTreeSection("secrets"))?.selected).toBe(true);
  expect(app.accessibility(settingsTreeGroup("account"))?.expanded).toBe(true);
  expect(app.shows(settingsTreeSectionRow("secrets"))).toBe(true);
  expect(hasNode(app, "settings-nav-current-section-secrets")).toBe(true);
  expect(app.shows("id:settings-home")).toBe(false);
}, 60_000);

test("TUI: 抽屉重开（<1280）不强制重开用户已收起的分组", async () => {
  // The drawer Sheet remounts its children on every open; the reveal key lives
  // at module scope, so reopening the drawer for the same destination must
  // not force-reopen a group the reader collapsed.
  setLocale("zh-CN");
  const app = await open("../../App.tsx", {
    width: 768,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:settings:nav-expanded-groups": JSON.stringify(["skills", "models"]) },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await openSettings(app);
  await app.waitFor("id:settings-page");
  // The door lands on the remembered section (models); open the drawer and go
  // into the skills section from the drawer.
  if (!app.shows("id:settings-nav-sheet")) {
    await app.press("id:settings-nav-button");
    await app.waitFor("id:settings-nav-sheet");
  }
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
  await app.press(settingsTreeSectionRow("plugins"));
  await app.waitFor("id:settings-plugins", { timeout: 15_000 });
  await app.waitFor("id:settings-nav-sheet", { state: "gone", timeout: 10_000 });
  // Reopen the drawer for the same section: collapse the owning group, close
  // the drawer, reopen it — the group stays collapsed.
  await app.press("id:settings-nav-button");
  await app.waitFor("id:settings-nav-sheet");
  await app.press(settingsTreeGroupRow("skills"));
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
  await app.press("label:关闭");
  await app.waitFor("id:settings-nav-sheet", { state: "gone", timeout: 10_000 });
  await app.press("id:settings-nav-button");
  await app.waitFor("id:settings-nav-sheet");
  expect(app.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
  // Expanding a different group still works in the reopened drawer.
  await app.press(settingsTreeGroupRow("appearance"));
  expect(app.accessibility(settingsTreeGroup("appearance"))?.expanded).toBe(true);
}, 60_000);

// One app per test (sg-v2.13.1 `check-test-practice`): each scheme is its
// own declared case.
for (const scheme of ["light", "dark"] as const) {
  test(`TUI: 设置树行在 ${scheme} 色达 WCAG AA，选中行与普通行可区分`, async () => {
  setLocale("zh-CN");
  const app = await open("../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:appearance": scheme, "keel:settings:nav-expanded-groups": JSON.stringify(["models", "account"]) },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await openSettings(app);
  if (!app.shows("id:settings-home")) await backToSettingsHome(app);
  await app.waitFor("id:settings-home");
  const cardBg = app.viewStyle("id:native-canvas")?.backgroundColor ?? null;
  expect({ scheme, cardBg: cardBg !== null }).toEqual({ scheme, cardBg: true });
  if (scheme === "light") expect(cardBg).not.toBe("#0d0d0dff");
  if (scheme === "dark") expect(cardBg).toBe("#0d0d0dff");
  // The active destination row (models group on the home) wears the selected
  // pane; a plain collapsed row has no fill of its own.
  const activeRow = app.viewStyle(`id:settings-nav-tree >> role:treeitem[${settingsGroupLabel("models")}]`);
  const plainRow = app.viewStyle(`id:settings-nav-tree >> role:treeitem[${settingsGroupLabel("team")}]`);
  expect({ scheme, activeFill: activeRow?.backgroundColor !== undefined }).toEqual({ scheme, activeFill: true });
  expect({ scheme, plainFill: plainRow?.backgroundColor ?? null }).toEqual({ scheme, plainFill: null });
  const titles: Array<[string, string]> = [
    ["tree-active", `id:settings-nav-tree >> role:treeitem[${settingsGroupLabel("models")}] >> text:${settingsGroupLabel("models")}`],
    ["tree-plain", `id:settings-nav-tree >> role:treeitem[${settingsGroupLabel("team")}] >> text:${settingsGroupLabel("team")}`],
    ["tree-section", `id:settings-nav-section-models >> text:${settingsSectionLabel("models")}`],
    ["home-title", `id:settings-group-account >> text:${settingsGroupLabel("account")}`],
    ["home-desc", `id:settings-group-account >> text:当前登录的账号，以及这台部署持有的密钥。`],
  ];
  for (const [name, selector] of titles) {
    const ink = app.spanStyle(selector)?.color ?? null;
    expect({ scheme, name, ink: ink !== null }).toEqual({ scheme, name, ink: true });
    const ratio = contrastRatio(ink!, cardBg!);
    expect({ scheme, name, aa: ratio >= 4.5, ratio: Number(ratio.toFixed(2)) }).toEqual({ scheme, name, aa: true, ratio: Number(ratio.toFixed(2)) });
  }
  }, 120_000);
}

test("TUI: 设置导航静态审计——树自绘、无设置 secondaryNav/页签，NativeShell 保持 floatingCanvas", async () => {
  const response = await fetch(appSourceUrl);
  const source = await response.text();
  expect(source.length).toBeGreaterThan(1000);
  // The product shell stays on the one NativeShell (never UnifiedShell, never
  // floatingPanels) and no longer maps the settings groups to the flat
  // secondaryNav slot; settings owns its two-level tree column.
  const stripped = source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  expect(stripped.includes("settingsSecondaryNav")).toBe(false);
  expect(stripped.includes("secondaryNav")).toBe(false);
  expect(stripped.includes("floatingPanels")).toBe(false);
  expect(stripped.includes("<UnifiedShell")).toBe(false);
  expect(stripped.includes("windowBackdrop")).toBe(false);
  const tags = stripped.match(/<NativeShell[\s\S]*?<\/NativeShell>/g) ?? [];
  expect(tags.length).toBe(1);
  expect((stripped.match(/<NativeShell\b/g) ?? []).length).toBe(1);
  expect(/^\s*floatingCanvas\s*$/m.test(tags[0] ?? "")).toBe(true);
});

test("TUI: 1440/1280 设置 chrome——面包屑只有一个返回/首页入口，左栏无重复「设置」标题", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  // The root breadcrumb is the home path; there is no unlabeled `panel` icon
  // button and no second back-workspace text button in the same row.
  expect(app.shows("id:settings-home-button")).toBe(true);
  expect(app.shows("id:settings-back-workspace")).toBe(false);
  const crumb = app.layout("id:settings-breadcrumb");
  expect(crumb).not.toBeNull();
  const texts = app.texts();
  // Only one visible affordance for home: the root crumb itself.
  expect(app.accessibility("id:settings-home-button")?.label).toBe("设置首页");
  // The bar-top repeated title is gone: the word is the top-bar chip, the
  // breadcrumb root, and the shell's system/设置 entries — the nav column
  // itself adds no title row.
  expect(app.layout("id:settings-nav")).not.toBeNull();
  expect(app.shows("id:settings-nav >> role:header")).toBe(false);
  // The home (no section) has its one workspace back entry.
  await app.press("id:settings-home-button");
  await app.waitFor("id:settings-home");
  expect(app.shows("id:settings-back-workspace")).toBe(true);
}, 60_000);

test("TUI: 关于页——品牌块、Key-Value 网格与诚实空态", async () => {
  const app = await openShellAt("about", 1280);
  await app.waitFor("id:settings-about");
  expect(app.shows("id:settings-about-brand")).toBe(true);
  expect(app.shows("id:settings-about-version")).toBe(true);
  expect(app.shows("id:settings-about-facts")).toBe(true);
  const text = app.texts().join("\n");
  expect(text).toContain("Keel");
  expect(text).toContain("版本");
  // No fake build badge ("构建信息未注入") or "—" placeholder rows in the
  // dev/TUI host: the local development build is named honestly when the
  // toolchain fact is absent, and missing host rows are hidden.
  expect(text).not.toContain("宿主未提供运行信息");
  expect(text).not.toContain("—");
  // The update card's description no longer leaks mirror details before the
  // disclosure is opened.
  expect(app.shows("id:settings-update")).toBe(true);
  expect(text).not.toContain("镜像地址保存在本机安装目录");
}, 60_000);

test("TUI: 折叠行——具体动作标题、说明与语义图标（原始配置文档/镜像与自定义清单）", async () => {
  const app = await openShellAt("models", 1280);
  await app.waitFor("id:settings-current");
  await app.scroll("id:settings-content", 4000);
  await app.waitFor("id:settings-advanced");
  // The row's accessible name is now the concrete action, not the bare「高级」.
  expect(app.shows("id:settings-advanced")).toBe(true);
  const texts = app.texts();
  expect(texts).toContain("原始配置文档");
  // The description is passed to the collapsed row itself.
  expect(texts.join("\n")).toContain("直接编辑整份配置");
}, 60_000);

test("TUI: 直接目的地分组行在选中时带 aria-selected（团队与权限无同名子项）", async () => {
  const app = await openShellAt("team", 1280);
  await app.waitFor("id:settings-chapters");
  const row = app.accessibility(settingsTreeGroup("team"));
  expect(row?.role).toBe("treeitem");
  expect(row?.selected).toBe(true);
  expect(row?.expanded).toBe(undefined);
  // No same-name child section row exists under the direct group.
  expect(app.shows(settingsTreeSectionRow("team"))).toBe(false);
}, 60_000);

test("TUI: 四个 Card 内折叠行使用 Collapsible variant=bare（Q7 单层边框）", async () => {
  const response = await fetch(settingsSourceUrl);
  const panelResponse = await fetch(updatePanelSourceUrl);
  // The settings page moved into the settings Weight domain (`weights/settings/screen.tsx`)
  // and the update card into its Weight panel (#717); read both layers for the
  // Card-hosted disclosure.
  const source = `${await response.text()}\n${await panelResponse.text()}`;
  expect(source.length).toBeGreaterThan(1000);
  // The four Card-hosted disclosures pass `variant="bare"` so the host Card is
  // the only face; ModelMetadataDialog keeps the framed default.
  const bare = source.match(/<Collapsible\b[^>]*\bvariant="bare"/g) ?? [];
  expect(bare.length).toBe(4);
  const sites = ["settings-advanced", "settings-models-diagnostics", "settings-plugin-diagnostics", "settings-update-advanced"];
  for (const id of sites) {
    const at = source.indexOf(`testID="${id}"`);
    expect(at).toBeGreaterThan(0);
    const start = source.lastIndexOf("<Collapsible", at);
    const snippet = start >= 0 ? source.slice(start, at) : "";
    expect({ id, bare: snippet.includes('variant="bare"') }).toEqual({ id, bare: true });
  }
  // ModelMetadataDialog's disclosure (in the dialog FieldGroup, no outer Card)
  // keeps the default framed face.
  const modelAt = source.indexOf('testID="model-advanced"');
  const modelStart = source.lastIndexOf("<Collapsible", modelAt);
  expect(source.slice(modelStart, modelAt).includes('variant="bare"')).toBe(false);
});

test("TUI: 展开组行后唯一选中面在当前分区；组行与 renderItem 内容不自绘底色", async () => {
  // #748: the Owner screenshot showed the expanded folder row wearing the
  // selected face while the current section had only a rail. Expanding by a
  // pointer press must leave the one selected face on the destination row.
  const app = await openShellAt("models", 1280);
  await app.waitFor("id:settings-current");
  await app.press(settingsTreeGroupRow("deployment"));
  await app.waitFor(settingsTreeSectionRow("about"), { timeout: 10_000 });
  await app.press(settingsTreeSectionRow("about"));
  await app.waitFor("id:settings-about");
  expect(app.accessibility(settingsTreeSection("about"))?.selected).toBe(true);
  expect(app.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
  // The selected surface belongs to sg Tree's row (`role=treeitem`); the
  // renderItem content inside it paints no fill of its own (no second layer).
  expect(app.viewStyle(settingsTreeSectionRow("about"))?.backgroundColor ?? null).toBeNull();
  expect(app.viewStyle(settingsTreeGroupRow("deployment"))?.backgroundColor ?? null).toBeNull();
  // Re-expanding the already expanded group must not move the selection to it.
  await app.press(settingsTreeGroupRow("deployment"));
  expect(app.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(false);
  expect(app.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
  // Collapsed group hint only: no selected pane on the group, the rail marks
  // the hidden current section; expanding again restores the section row.
  expect(hasNode(app, "settings-nav-current-group-deployment")).toBe(true);
  expect(app.viewStyle(settingsTreeGroupRow("deployment"))?.backgroundColor ?? null).toBeNull();
  await app.press(settingsTreeGroupRow("deployment"));
  expect(app.accessibility(settingsTreeSection("about"))?.selected).toBe(true);
  expect(app.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
}, 60_000);

test("TUI: 键盘光标仍由 sg Tree 驱动，离开目的地的光标不抢当前分区选中面", async () => {
  // #748: keyboard cursor moves stay sg Tree's; the destination selected face
  // follows the cursor while the current rail keeps naming the open section.
  const app = await openShellAt("models", 1280);
  await app.waitFor("id:settings-current");
  await app.press(settingsTreeSectionRow("models"));
  expect(app.accessibility(settingsTreeSection("models"))?.selected).toBe(true);
  await app.keyboard.press("down");
  // Down moves the selection to the next shown row (a group row: skills).
  expect(app.accessibility(settingsTreeGroup("skills"))?.selected).toBe(true);
  expect(app.accessibility(settingsTreeSection("models"))?.selected).not.toBe(true);
  // The current-destination rail still names the open section.
  expect(hasNode(app, "settings-nav-current-section-models")).toBe(true);
  await app.keyboard.press("up");
  expect(app.accessibility(settingsTreeSection("models"))?.selected).toBe(true);
}, 60_000);
