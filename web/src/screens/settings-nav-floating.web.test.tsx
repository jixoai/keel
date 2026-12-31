// #672: the settings two-level navigation tree inside the floating card
// (browser-target geometry; change keel-settings-nav-tree).
//
// The TUI cases in `settings-ia.tui.test.tsx` pin the structure on a cell
// grid (docked tree at 1280+, inline home tree below 1280, left drawer sheet,
// keyboard, storage). This file proves the pixel facts a cell grid cannot:
//
//   · at 1440/1280 the docked `settings-nav` tree column and `settings-content`
//     sit inside the card's frame with ONE inner scroll (`settings-content`)
//     and no outer shell scroll; no card spills;
//   · at 1024/768 the section page shows the nav action + drawer sheet inside
//     the card and the home is the inline tree;
//   · at 360/390 the single-column tree fits the card; touch rows are ≥44pt;
//   · expansion/press changes the content and selection, `aria-expanded` moves,
//     the expanded set persists and reloads; no `settings-section-tabs`.
//   · light/dark card, tree ink and selected pane clear WCAG AA.
//
//   cd web && nsh test --target web src/screens/settings-nav-floating.web.test.tsx
//
// Other targets return at once: `forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED there, and their green is vacuous.
import { setLocale } from "nsh/i18n";
import { expect, open, test } from "nsh/test";
import { contrastRatio } from "../ui/kit";
import { openSettings } from "./shell-test-helpers";
import {
  backToSettingsHome,
  settingsGroupLabel,
  settingsNavTree,
  settingsSectionLabel,
  settingsTreeGroup,
  settingsTreeGroupRow,
  settingsTreeSection,
  settingsTreeSectionRow,
} from "./settings-test-helpers";
import { SETTINGS_GROUPS, SETTINGS_NAV_EXPANDED_STORAGE_KEY, settingsGroupDirectSection } from "./settings-nav";

setLocale("zh-CN");

type View = Awaited<ReturnType<typeof open>>;
type Box = { x: number; y: number; width: number; height: number; hidden: boolean; clipped: boolean };

const app = (width: number, scheme: "light" | "dark", storage: Record<string, string> = {}) =>
  open("../../App.tsx", {
    width,
    height: width <= 390 ? 844 : 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:appearance": scheme, ...storage },
    host: { params: { fixture: true } },
  });

/** Only `--target web` has a forward history and a real pixel viewport. */
async function browserTarget(view: View) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

/** An 8-digit `#rrggbbaa` colour composited over a 6-digit opaque backdrop. */
function over(fg: string, bg: string): string {
  const f = fg.replace("#", "");
  const b = bg.replace("#", "");
  if (f.length <= 6) return fg.slice(0, 7);
  const alpha = parseInt(f.slice(6, 8), 16) / 255;
  const channels = [0, 2, 4].map((index) => {
    const out = Math.round(parseInt(f.slice(index, index + 2), 16) * alpha + parseInt(b.slice(index, index + 2), 16) * (1 - alpha));
    return out.toString(16).padStart(2, "0");
  });
  return `#${channels.join("")}`;
}

const cardBox = (view: View): Box => {
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  return card!;
};

const insideCard = (box: Box, card: Box): boolean =>
  box.x >= card.x - 0.5 && box.x + box.width <= card.x + card.width + 0.5;

async function openSettingsHome(view: View): Promise<void> {
  await view.waitFor("id:native-shell", { timeout: 30_000 });
  await openSettings(view);
  if (!view.shows("id:settings-home")) await backToSettingsHome(view);
  await view.waitFor("id:settings-home");
  await view.wait(300);
}

for (const width of [1440, 1280]) {
  for (const scheme of ["light", "dark"] as const) {
    test(`WEB: ${width} ${scheme} — docked settings tree inside the floating card, one inner scroll`, async () => {
      const view = await app(width, scheme);
      if (!(await browserTarget(view))) return;
      await openSettingsHome(view);

      // Floating shell + fill content, no outer scroll, no floatingPanels.
      expect(view.shows("id:native-chrome")).toBe(true);
      expect(view.shows("id:native-canvas")).toBe(true);
      expect(view.shows("id:native-content")).toBe(true);
      expect(view.shows("id:native-shell-fill")).toBe(true);
      expect(view.shows("id:native-shell-scroll")).toBe(false);
      expect(view.shows("id:native-panel-right")).toBe(false);
      expect(view.shows("id:native-panel-bottom")).toBe(false);
      // The flat settings secondaryNav slot is not rendered any more.
      expect(view.shows("id:native-secondary-nav")).toBe(false);
      expect(view.shows("id:settings-section-tabs")).toBe(false);

      const card = cardBox(view);
      const nav = view.layout("id:settings-nav");
      const tree = view.layout("id:settings-nav-tree");
      const content = view.layout("id:settings-content");
      const page = view.layout("id:settings-page");
      const crumb = view.layout("id:settings-breadcrumb");
      const home = view.layout("id:settings-home");
      expect(nav).toBeDefined();
      expect(tree).toBeDefined();
      expect(content).toBeDefined();
      expect(page).toBeDefined();
      expect(crumb).toBeDefined();
      expect(home).toBeDefined();
      expect(insideCard(nav!, card)).toBe(true);
      expect(insideCard(tree!, card)).toBe(true);
      expect(insideCard(content!, card)).toBe(true);
      expect(insideCard(page!, card)).toBe(true);
      // The tree column is left of the reading column; the content starts at
      // the column's right edge.
      expect(nav!.x).toBeGreaterThanOrEqual(card.x - 0.5);
      expect(nav!.x + nav!.width).toBeLessThanOrEqual(content!.x + 1);
      expect(Math.abs(content!.x - (nav!.x + nav!.width))).toBeLessThanOrEqual(1);
      expect(Math.abs(nav!.width - 280)).toBeLessThanOrEqual(1);
      // Reading column: centered max-width 896, never past the content.
      expect(home!.x).toBeGreaterThanOrEqual(content!.x - 0.5);
      expect(home!.x + home!.width).toBeLessThanOrEqual(content!.x + content!.width + 0.5);

      // Six group tree items, localised labels; the default group is open and
      // its section nested under it.
      const treeNode = view.accessibility("id:settings-nav-tree");
      expect(treeNode?.role).toBe("tree");
      for (const group of SETTINGS_GROUPS) {
        const row = view.accessibility(`id:settings-nav-tree >> role:treeitem[${settingsGroupLabel(group.id)}]`);
        expect({ width, scheme, group: group.id, exists: row !== null }).toEqual({ width, scheme, group: group.id, exists: true });
        expect({ width, scheme, group: group.id, role: row?.role }).toEqual({ width, scheme, group: group.id, role: "treeitem" });
      }
      expect(view.accessibility(settingsTreeGroup("models"))?.expanded).toBe(true);
      expect(view.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
      expect(view.shows(settingsTreeSection("models"))).toBe(true);
      expect(view.shows(settingsTreeSection("plugins"))).toBe(false);
      expect(view.accessibility(settingsTreeSection("models"))?.level).toBe(2);

      // Expand a group by press: its sections appear nested, the expanded set
      // is persisted, and the content did not navigate away from the home.
      await view.press(settingsTreeGroupRow("skills"));
      await view.wait(250);
      expect(view.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
      expect(view.shows(settingsTreeSection("skills"))).toBe(true);
      expect(view.shows(settingsTreeSection("plugins"))).toBe(true);
      expect(view.shows("id:settings-home")).toBe(true);
      expect(view.storage()[SETTINGS_NAV_EXPANDED_STORAGE_KEY]?.includes("skills")).toBe(true);

      // Press a section row: the content becomes that section, the tree stays
      // docked, and the selected row is inside the card.
      const homeText = view.texts().join("\n");
      await view.press(settingsTreeSectionRow("plugins"));
      await view.waitFor("id:settings-plugins", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:settings-home")).toBe(false);
      expect(view.texts().join("\n")).not.toBe(homeText);
      expect(view.shows("id:settings-nav")).toBe(true);
      expect(view.accessibility(settingsTreeSection("plugins"))?.selected).toBe(true);
      expect(view.shows("id:settings-nav-current-section-plugins")).toBe(true);
      expect(view.shows("id:settings-section-tabs")).toBe(false);
      const pressedNav = view.layout("id:settings-nav");
      const pressedBody = view.layout("id:settings-section-body");
      expect(pressedNav).toBeDefined();
      expect(pressedBody).toBeDefined();
      expect(insideCard(pressedNav!, card)).toBe(true);
      expect(insideCard(pressedBody!, card)).toBe(true);
      expect(insideCard(view.layout("id:settings-breadcrumb")!, card)).toBe(true);

      // One inner scroll only, no card descendant spills past the card edges.
      expect(view.shows("id:native-secondary-nav-scroll")).toBe(false);
      const tree_ = view.layoutTree();
      type Node = { type: string; testID?: string; frame: { x: number; y: number; width: number; height: number }; hidden: boolean; clipped: boolean; children: Node[] };
      const findCanvas = (nodes: Node[]): Node | null => {
        for (const node of nodes) {
          if (node.testID === "native-canvas") return node;
          const found = findCanvas(node.children ?? []);
          if (found) return found;
        }
        return null;
      };
      const canvasNode = findCanvas(tree_ as unknown as Node[]);
      expect(canvasNode).toBeDefined();
      const spills: string[] = [];
      const walk = (node: Node): void => {
        for (const child of node.children ?? []) walk(child);
        if (node === canvasNode) return;
        const box = node.frame;
        if (box.width > 0 && (box.x < card.x - 1 || box.x + box.width > card.x + card.width + 1)) {
          spills.push(`${node.testID ?? node.type}:${Math.round(box.x)}+${Math.round(box.width)}`);
        }
      };
      walk(canvasNode!);
      expect({ width, scheme, cardSpills: spills }).toEqual({ width, scheme, cardSpills: [] });
    }, 120_000);
  }
}

for (const width of [1024, 768]) {
  for (const scheme of ["light", "dark"] as const) {
    test(`WEB: ${width} ${scheme} — narrow band: inline home tree, section page + left drawer sheet in the card`, async () => {
      const view = await app(width, scheme);
      if (!(await browserTarget(view))) return;
      await openSettingsHome(view);

      const card = cardBox(view);
      expect(view.shows("id:native-secondary-nav")).toBe(false);
      expect(view.shows("id:settings-nav")).toBe(false);
      expect(view.shows("id:settings-home-nav")).toBe(true);
      expect(view.shows("id:settings-nav-tree")).toBe(true);
      expect(view.shows("id:settings-section-tabs")).toBe(false);
      const home = view.layout("id:settings-home");
      const content = view.layout("id:settings-content");
      expect(home).toBeDefined();
      expect(content).toBeDefined();
      expect(insideCard(home!, card)).toBe(true);
      expect(insideCard(content!, card)).toBe(true);

      // Expand a group and open a section from the inline tree.
      await view.press(settingsTreeGroupRow("skills"));
      await view.wait(250);
      expect(view.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
      await view.press(settingsTreeSectionRow("plugins"));
      await view.waitFor("id:settings-plugins", { timeout: 30_000 });
      await view.wait(300);
      const body = view.layout("id:settings-section-body");
      expect(body).toBeDefined();
      expect(insideCard(body!, card)).toBe(true);
      // The nav action opens the same tree in the left sheet inside the card.
      expect(view.shows("id:settings-nav-button")).toBe(true);
      await view.press("id:settings-nav-button");
      await view.waitFor("id:settings-nav-sheet", { timeout: 10_000 });
      await view.wait(300);
      // The drawer is sg `Sheet` on nsh/base's native Dialog layer: it spans
      // the window height at the left edge (280 pt wide), focus-trapped, with
      // the same tree inside.
      const sheet = view.layout("id:settings-nav-sheet-panel");
      expect(sheet).toBeDefined();
      expect(Math.abs(sheet!.x)).toBeLessThanOrEqual(1);
      expect(Math.abs(sheet!.width - 280)).toBeLessThanOrEqual(1);
      expect(sheet!.height).toBeGreaterThanOrEqual(card.height);
      expect(view.shows("id:settings-nav-tree")).toBe(true);
      expect(view.shows("id:settings-nav-section-plugins")).toBe(true);
      // All six groups expanded: the drawer's tree is capped to the sheet's
      // body height and scrolls its own list, so the last section (关于) stays
      // reachable instead of pushing past the sheet (review #678 P1-2).
      for (const group of SETTINGS_GROUPS) {
        // A direct group (团队与权限) is the destination itself and has no
        // child rows; pressing it navigates (the #713 IA, not a folder).
        if (settingsGroupDirectSection(group.id) !== null) continue;
        const row = view.accessibility(settingsTreeGroup(group.id));
        if (row?.expanded !== true) {
          await view.press(settingsTreeGroupRow(group.id));
          await view.wait(150);
        }
      }
      await view.wait(250);
      const sheetPanel = view.layout("id:settings-nav-sheet-panel");
      expect(sheetPanel).toBeDefined();
      const drawerTree = view.layout("id:settings-nav-tree");
      expect(drawerTree).toBeDefined();
      expect(drawerTree!.height).toBeLessThanOrEqual(680 + 0.5);
      expect(drawerTree!.y + drawerTree!.height).toBeLessThanOrEqual(sheetPanel!.y + sheetPanel!.height + 0.5);
      for (let i = 0; i < 40; i += 1) {
        const about = view.layout(settingsTreeSectionRow("about"));
        if (about && !about.clipped) break;
        await view.scroll("id:settings-nav-tree", 200);
      }
      const aboutRow = view.layout(settingsTreeSectionRow("about"));
      expect(aboutRow).not.toBeNull();
      expect(aboutRow!.clipped).toBe(false);
      await view.press(settingsTreeSectionRow("about"));
      await view.waitFor("id:settings-about", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:settings-nav-sheet")).toBe(false);
      expect(view.shows("id:settings-about")).toBe(true);
      // Reopen the drawer on the about section, collapse the owning group
      // (deployment), close and reopen: the group stays collapsed (review
      // #678 P2-6 — the sheet remounts its tree children).
      await view.press("id:settings-nav-button");
      await view.waitFor("id:settings-nav-sheet", { timeout: 10_000 });
      await view.wait(300);
      if (view.accessibility(settingsTreeGroup("deployment"))?.expanded === true) {
        await view.press(settingsTreeGroupRow("deployment"));
        await view.wait(200);
      }
      expect(view.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(false);
      await view.press("label:关闭");
      await view.waitFor("id:settings-nav-sheet", { state: "gone", timeout: 10_000 });
      await view.press("id:settings-nav-button");
      await view.waitFor("id:settings-nav-sheet", { timeout: 10_000 });
      await view.wait(300);
      expect(view.accessibility(settingsTreeGroup("deployment"))?.expanded).toBe(false);
      await view.press("label:关闭");
      await view.waitFor("id:settings-nav-sheet", { state: "gone", timeout: 10_000 });

      // Press a section in the drawer (appearance group first): it closes and
      // the content moves.
      await view.press("id:settings-nav-button");
      await view.waitFor("id:settings-nav-sheet", { timeout: 10_000 });
      await view.wait(300);
      if (view.accessibility(settingsTreeGroup("appearance"))?.expanded !== true) {
        await view.press(settingsTreeGroupRow("appearance"));
        await view.wait(250);
      }
      await view.press(settingsTreeSectionRow("general"));
      await view.waitFor("id:settings-general", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:settings-nav-sheet")).toBe(false);
      expect(view.shows("id:settings-section-tabs")).toBe(false);
      expect(view.texts().join("\n")).toContain("逐字预览");
    }, 120_000);
  }
}

for (const width of [360, 390]) {
  for (const scheme of ["light", "dark"] as const) {
    test(`WEB: ${width} ${scheme} — phone band: single-column tree fits the card, touch rows ≥44, drawer works`, async () => {
      const view = await app(width, scheme);
      if (!(await browserTarget(view))) return;
      await openSettingsHome(view);
      expect(view.shows("id:native-mobile-nav")).toBe(true);
      expect(view.shows("id:native-secondary-nav")).toBe(false);
      expect(view.shows("id:settings-nav")).toBe(false);
      expect(view.shows("id:settings-home-nav")).toBe(true);
      const card = cardBox(view);
      const content = view.layout("id:settings-content");
      const home = view.layout("id:settings-home");
      expect(content).toBeDefined();
      expect(home).toBeDefined();
      expect(insideCard(content!, card)).toBe(true);
      expect(insideCard(home!, card)).toBe(true);
      // Every tree item row is at the 44pt touch floor and fits horizontally.
      const groupRow = view.layout(settingsTreeGroup("account"));
      expect(groupRow).toBeDefined();
      expect(groupRow!.height).toBeGreaterThanOrEqual(44 - 0.5);
      expect(groupRow!.x).toBeGreaterThanOrEqual(card.x - 1);
      expect(groupRow!.x + groupRow!.width).toBeLessThanOrEqual(card.x + card.width + 1);
      expect(view.accessibility(settingsTreeGroup("models"))?.expanded).toBe(true);
      // Open a section from the inline tree, then use the drawer and back.
      await view.press(settingsTreeGroupRow("appearance"));
      await view.wait(250);
      await view.press(settingsTreeSectionRow("appearance"));
      await view.waitFor("id:settings-appearance", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:settings-back-section")).toBe(true);
      expect(view.shows("id:settings-nav-button")).toBe(true);
      expect(view.shows("id:settings-section-tabs")).toBe(false);
      const body = view.layout("id:settings-section-body");
      expect(body).toBeDefined();
      expect(insideCard(body!, card)).toBe(true);
      await view.press("id:settings-nav-button");
      await view.waitFor("id:settings-nav-sheet", { timeout: 10_000 });
      await view.wait(300);
      // The drawer is the native Dialog layer's 280pt left panel (full window
      // height), not a card column; its tree rows still fit the card's width.
      const sheetPanel = view.layout("id:settings-nav-sheet-panel");
      expect(sheetPanel).toBeDefined();
      expect(Math.abs(sheetPanel!.width - 280)).toBeLessThanOrEqual(1);
      const phoneDrawerTree = view.layout("id:settings-nav-tree");
      expect(phoneDrawerTree).toBeDefined();
      // All-expanded at 390×844: the drawer tree caps to the sheet body and
      // scrolls, so the last section (关于) is reachable on a phone too.
      for (const group of SETTINGS_GROUPS) {
        // A direct group (团队与权限) is the destination itself and has no
        // child rows; pressing it navigates (the #713 IA, not a folder).
        if (settingsGroupDirectSection(group.id) !== null) continue;
        const row = view.accessibility(settingsTreeGroup(group.id));
        if (row?.expanded !== true) {
          await view.press(settingsTreeGroupRow(group.id));
          await view.wait(150);
        }
      }
      await view.wait(250);
      const cappedTree = view.layout("id:settings-nav-tree");
      expect(cappedTree!.height).toBeLessThanOrEqual(sheetPanel!.height);
      expect(cappedTree!.y + cappedTree!.height).toBeLessThanOrEqual(sheetPanel!.y + sheetPanel!.height + 0.5);
      for (let i = 0; i < 40; i += 1) {
        const about = view.layout(settingsTreeSectionRow("about"));
        if (about && !about.clipped) break;
        await view.scroll("id:settings-nav-tree", 200);
      }
      const phoneAbout = view.layout(settingsTreeSectionRow("about"));
      expect(phoneAbout).not.toBeNull();
      expect(phoneAbout!.clipped).toBe(false);
      await view.press(settingsTreeSectionRow("models"));
      await view.waitFor("id:settings-current", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:settings-nav-sheet")).toBe(false);
      await view.press("id:settings-back-section");
      await view.waitFor("id:settings-home");
      await view.press("id:settings-back-workspace");
      await view.waitFor("id:work-mode-sessions");
    }, 120_000);
  }
}

test("WEB: 1280 — the expanded set persists across a reload (fresh app, same storage)", async () => {
  const first = await app(1280, "dark");
  if (!(await browserTarget(first))) return;
  await openSettingsHome(first);
  expect(first.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(false);
  await first.press(settingsTreeGroupRow("skills"));
  await first.wait(300);
  expect(first.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
  const stored = first.storage();
  expect(stored[SETTINGS_NAV_EXPANDED_STORAGE_KEY]?.includes("skills")).toBe(true);
  // A fresh app with the stored snapshot is the reload: the expanded set is
  // restored and the previously open group shows its sections nested.
  const reloaded = await app(1280, "dark", { [SETTINGS_NAV_EXPANDED_STORAGE_KEY]: stored[SETTINGS_NAV_EXPANDED_STORAGE_KEY]! });
  if (!(await browserTarget(reloaded))) return;
  await openSettingsHome(reloaded);
  expect(reloaded.accessibility(settingsTreeGroup("skills"))?.expanded).toBe(true);
  expect(reloaded.shows(settingsTreeSectionRow("plugins"))).toBe(true);
}, 120_000);

test("WEB: 1280 — tree ink, selected pane and drawer/button controls clear WCAG AA in light/dark", async () => {
  for (const scheme of ["light", "dark"] as const) {
    const view = await app(1280, scheme, { [SETTINGS_NAV_EXPANDED_STORAGE_KEY]: JSON.stringify(["models", "account"]) });
    if (!(await browserTarget(view))) return;
    await openSettingsHome(view);
    const cardBg = view.viewStyle("id:native-canvas")?.backgroundColor ?? null;
    expect({ scheme, cardBg: cardBg !== null }).toEqual({ scheme, cardBg: true });
    expect({ scheme, darkCard: cardBg }).toEqual({ scheme, darkCard: scheme === "dark" ? "#0d0d0dff" : "#e4e6ebff" });
    const cardHex = cardBg!.slice(0, 7);
    // Page root / content column paint no surface over the card face.
    expect(view.viewStyle("id:settings-page")?.backgroundColor ?? null).toBe(null);
    expect(view.viewStyle("id:settings-content")?.backgroundColor ?? null).toBe(null);
    const activeRowBg = view.viewStyle(settingsTreeGroup("models"))?.backgroundColor ?? null;
    const plainRowBg = view.viewStyle(settingsTreeGroup("team"))?.backgroundColor ?? null;
    expect({ scheme, activeRowBg: activeRowBg !== null }).toEqual({ scheme, activeRowBg: true });
    expect({ scheme, plainRowBg }).toEqual({ scheme, plainRowBg: null });
    const activeSurface = over(activeRowBg!, cardHex);
    const checks: Array<{ name: string; ink: string; surface: string }> = [
      {
        name: "tree-active-group",
        ink: view.spanStyle(`${settingsTreeGroup("models")} >> text:${settingsGroupLabel("models")}`)?.color ?? "",
        surface: activeSurface,
      },
      {
        name: "tree-plain-group",
        ink: view.spanStyle(`${settingsTreeGroup("team")} >> text:${settingsGroupLabel("team")}`)?.color ?? "",
        surface: cardHex,
      },
      {
        name: "tree-section",
        ink: view.spanStyle(`id:settings-nav-section-models >> text:模型接入`)?.color ?? "",
        surface: cardHex,
      },
      {
        name: "home-title",
        ink: view.spanStyle(`id:settings-group-account >> text:${settingsGroupLabel("account")}`)?.color ?? "",
        surface: cardHex,
      },
    ];
    for (const check of checks) {
      expect({ scheme, name: check.name, ink: check.ink.length > 0 }).toEqual({ scheme, name: check.name, ink: true });
      const ratio = contrastRatio(over(check.ink, check.surface), check.surface);
      expect({ scheme, name: check.name, aa: ratio >= 4.5, ratio: Number(ratio.toFixed(2)) }).toEqual({
        scheme,
        name: check.name,
        aa: true,
        ratio: Number(ratio.toFixed(2)),
      });
    }
  }
}, 120_000);

test("WEB: 1280 — single selected face on the current section; row content fills the 44px row; group row not selected (#748)", async () => {
  for (const scheme of ["light", "dark"] as const) {
    const view = await app(1280, scheme, { [SETTINGS_NAV_EXPANDED_STORAGE_KEY]: JSON.stringify(["models", "skills", "deployment"]) });
    if (!(await browserTarget(view))) return;
    await openSettingsHome(view);
    // Open 关于 from the tree (deployment is expanded by storage; expand if not).
    if (!view.shows(settingsTreeSectionRow("about"))) {
      await view.press(settingsTreeGroupRow("deployment"));
      await view.wait(250);
    }
    await view.press(settingsTreeSectionRow("about"));
    await view.waitFor("id:settings-about", { timeout: 30_000 });
    await view.wait(300);
    // The one selected face: only the current section treeitem is selected; the
    // expanded owning group row is not.
    expect(view.accessibility(settingsTreeSection("about"))?.selected).toBe(true);
    expect(view.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
    // Row content fills the 44px row and is centered (not top-aligned 16px).
    const row = view.layout(`id:settings-nav-tree >> role:treeitem[${settingsSectionLabel("about")}]`);
    const inner = view.layout(settingsTreeSectionRow("about"));
    expect(row).not.toBeNull();
    expect(inner).not.toBeNull();
    expect(Math.abs(inner!.height - 44)).toBeLessThanOrEqual(0.5);
    expect(Math.abs(inner!.y + inner!.height / 2 - (row!.y + row!.height / 2))).toBeLessThanOrEqual(0.5);
    // No second self-drawn fill on the renderItem content; the selected pane
    // is sg Tree's treeitem background.
    expect(view.viewStyle(settingsTreeSectionRow("about"))?.backgroundColor ?? null).toBeNull();
    expect(view.viewStyle(`id:settings-nav-tree >> role:treeitem[${settingsSectionLabel("about")}]`)?.backgroundColor ?? null).not.toBeNull();
    expect(view.viewStyle(settingsTreeGroupRow("deployment"))?.backgroundColor ?? null).toBeNull();
    // Re-expand path: collapsing then expanding the group via pointer keeps
    // the current section as the selected row once shown again.
    await view.press(settingsTreeGroupRow("deployment"));
    await view.wait(300);
    expect(view.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
    await view.press(settingsTreeGroupRow("deployment"));
    await view.wait(300);
    expect(view.accessibility(settingsTreeSection("about"))?.selected).toBe(true);
    expect(view.accessibility(settingsTreeGroup("deployment"))?.selected).not.toBe(true);
  }
}, 120_000);
