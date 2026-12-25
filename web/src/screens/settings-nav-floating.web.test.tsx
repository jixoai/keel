// #602 slice 2: the settings secondary navigation inside the floating card
// (browser-target geometry; change keel-floating-canvas-adoption).
//
// The TUI cases in `settings-ia.tui.test.tsx` pin the structure on a cell
// grid (six rows in `native-secondary-nav` inside `native-canvas`, row press
// changes the content and the selected state, phone band hides the column,
// light/dark contrast). This file proves the pixel facts a cell grid cannot:
//
//   · at 1440/1280/1024/768 the secondary column and the settings content sit
//     inside the card's frame, the settings route is fill with ONE inner
//     scroll (`settings-content`) and no outer shell scroll;
//   · `SettingsFrame` breadcrumb, tabs and reading column fit the card with no
//     descendant frame past the card's horizontal edges;
//   · 767 (the first phone width) and 390 hide the column, keep the in-content
//     group home, and fit the 374/751 px card;
//   · the six group rows keep their accessible labels and selected state, and
//     a press on a row changes the content and moves the selection;
//   · light/dark card, title, description and selected-row ink clear WCAG AA.
//
//   cd web && nsh test --target web src/screens/settings-nav-floating.web.test.tsx
//
// Other targets return at once: `forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED there, and their green is vacuous.
import { setLocale } from "nsh/i18n";
import { expect, open, test } from "nsh/test";
import { contrastRatio } from "../ui/kit";
import { openSettings } from "./shell-test-helpers";
import { openSettingsGroup, settingsSecondaryGroup } from "./settings-test-helpers";
import { SETTINGS_GROUPS } from "./settings-nav";
import { settingsGroupLabel } from "./settings-test-helpers";

setLocale("zh-CN");

const app = (width: number, scheme: "light" | "dark") =>
  open("../../App.tsx", {
    width,
    height: width <= 390 ? 844 : 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    storage: { "keel:appearance": scheme },
    host: { params: { fixture: true } },
  });

/** Only `--target web` has a forward history and a real pixel viewport. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

type Box = { x: number; y: number; width: number; height: number; hidden: boolean; clipped: boolean };

/** An 8-digit `#rrggbbaa` colour (nsh test style readout) composited over a
 * 6-digit opaque backdrop, as `#rrggbb`. */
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

/** The card the settings column lives in: the outer frame of `native-canvas`. */
const cardBox = (view: Awaited<ReturnType<typeof open>>): Box => {
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  return card!;
};

const insideCard = (box: Box, card: Box): boolean =>
  box.x >= card.x - 0.5 && box.x + box.width <= card.x + card.width + 0.5;

for (const width of [1440, 1280, 1024, 768]) {
  for (const scheme of ["light", "dark"] as const) {
    test(`WEB: ${width} ${scheme} — settings secondary nav inside the floating card, fill + one inner scroll`, async () => {
      const view = await app(width, scheme);
      if (!(await browserTarget(view))) return;
      await view.waitFor("id:native-shell", { timeout: 30_000 });
      await openSettings(view);
      if (!view.shows("id:settings-home")) {
        await view.press("id:settings-home-button");
        await view.waitFor("id:settings-home");
      }
      await view.wait(300);

      // Floating shell + fill content, no outer scroll, no floatingPanels.
      expect(view.shows("id:native-chrome")).toBe(true);
      expect(view.shows("id:native-canvas")).toBe(true);
      expect(view.shows("id:native-content")).toBe(true);
      expect(view.shows("id:native-shell-fill")).toBe(true);
      expect(view.shows("id:native-shell-scroll")).toBe(false);
      expect(view.shows("id:native-panel-right")).toBe(false);
      expect(view.shows("id:native-panel-bottom")).toBe(false);

      const card = cardBox(view);
      const secondary = view.layout("id:native-secondary-nav");
      const content = view.layout("id:settings-content");
      const page = view.layout("id:settings-page");
      const crumb = view.layout("id:settings-breadcrumb");
      const home = view.layout("id:settings-home");
      expect(secondary).toBeDefined();
      expect(content).toBeDefined();
      expect(page).toBeDefined();
      expect(crumb).toBeDefined();
      expect(home).toBeDefined();
      expect(crumb!.y).toBeGreaterThanOrEqual(card.y - 0.5);
      expect(home!.y).toBeGreaterThanOrEqual(card.y - 0.5);
      // Secondary column and the settings page/content sit inside the card.
      expect({ width, scheme, secondary: insideCard(secondary!, card) }).toEqual({ width, scheme, secondary: true });
      expect({ width, scheme, content: insideCard(content!, card) }).toEqual({ width, scheme, content: true });
      expect({ width, scheme, page: insideCard(page!, card) }).toEqual({ width, scheme, page: true });
      // The content begins at the card's leading edge plus the secondary column.
      expect(Math.abs(content!.x - (secondary!.x + secondary!.width))).toBeLessThanOrEqual(1);
      // Reading column: max-width 896 centered in the content, never past it.
      expect(home!.x).toBeGreaterThanOrEqual(content!.x - 0.5);
      expect(home!.x + home!.width).toBeLessThanOrEqual(content!.x + content!.width + 0.5);

      // Six groups, localized accessible labels, one selected row (models is
      // the default remembered section on the home).
      const rows = view.accessibility("id:native-secondary-nav")?.children ?? [];
      expect(rows.length).toBe(6);
      expect(rows.every((row) => row.role === "button")).toBe(true);
      expect(rows.map((row) => row.label)).toEqual(SETTINGS_GROUPS.map((group) => settingsGroupLabel(group.id)));
      expect(rows.filter((row) => row.selected).map((row) => row.label)).toEqual([settingsGroupLabel("models")]);

      // The home scrolls inside `settings-content`: the last group (deployment)
      // reaches the viewport when scrolled to, unclipped (card-relative).
      for (let i = 0; i < 30; i += 1) {
        const box = view.layout("id:settings-group-deployment");
        if (box && !box.clipped) break;
        await view.scroll("id:settings-content", 200);
      }
      const lastGroup = view.layout("id:settings-group-deployment");
      expect(lastGroup).toBeDefined();
      expect(lastGroup!.clipped).toBe(false);
      expect(lastGroup!.x).toBeGreaterThanOrEqual(card.x - 1);
      expect(lastGroup!.x + lastGroup!.width).toBeLessThanOrEqual(card.x + card.width + 1);
      // Scroll back to the top so the press target is on screen.
      for (let i = 0; i < 30; i += 1) {
        const box = view.layout("id:settings-group-account");
        if (box && !box.clipped) break;
        await view.scroll("id:settings-content", -200);
      }

      // Press the appearance group row: the content changes and the selection
      // follows; the nav stays inside the card.
      const homeText = view.texts().join("\n");
      await view.press(settingsSecondaryGroup("appearance"));
      await view.waitFor("id:settings-appearance", { timeout: 30_000 });
      await view.wait(300);
      const pressedRows = view.accessibility("id:native-secondary-nav")?.children ?? [];
      expect(pressedRows.filter((row) => row.selected).map((row) => row.label)).toEqual([settingsGroupLabel("appearance")]);
      expect(view.texts().join("\n")).not.toBe(homeText);
      expect(view.texts().join("\n")).toContain("颜色偏好");
      expect(view.texts().join("\n")).not.toContain("当前登录的账号，以及这台部署持有的密钥。");
      const pressedSecondary = view.layout("id:native-secondary-nav");
      const pressedBody = view.layout("id:settings-section-body");
      const pressedTabs = view.layout("id:settings-section-tabs");
      expect(pressedSecondary).toBeDefined();
      expect(pressedBody).toBeDefined();
      expect(pressedTabs).toBeDefined();
      expect(insideCard(pressedSecondary!, card)).toBe(true);
      expect(insideCard(pressedBody!, card)).toBe(true);
      expect(insideCard(pressedTabs!, card)).toBe(true);
      const pressedCrumb = view.layout("id:settings-breadcrumb");
      expect(pressedCrumb).toBeDefined();
      expect(insideCard(pressedCrumb!, card)).toBe(true);

      // One inner scroll only: `settings-content` is the single vertical
      // scroller inside the card; no outer or second page scroller exists.
      expect(view.layout("id:native-secondary-nav-scroll")).toBeDefined();
      // No descendant of the card frame may exceed the card's horizontal
      // edges (the card clips at its rim; nothing spills past it).
      const tree = view.layoutTree();
      type Node = { type: string; testID?: string; frame: { x: number; y: number; width: number; height: number }; hidden: boolean; clipped: boolean; children: Node[] };
      const findCanvas = (nodes: Node[]): Node | null => {
        for (const node of nodes) {
          if (node.testID === "native-canvas") return node;
          const found = findCanvas(node.children ?? []);
          if (found) return found;
        }
        return null;
      };
      const canvasNode = findCanvas(tree as unknown as Node[]);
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

for (const width of [767, 390]) {
  for (const scheme of ["light", "dark"] as const) {
    test(`WEB: ${width} ${scheme} — phone band hides the settings secondary column, keeps the in-content group home`, async () => {
      const view = await app(width, scheme);
      if (!(await browserTarget(view))) return;
      await view.waitFor("id:native-shell", { timeout: 30_000 });
      await openSettings(view);
      if (!view.shows("id:settings-home")) {
        await view.press("id:settings-back-section");
        await view.waitFor("id:settings-home");
      }
      await view.wait(300);

      expect(view.shows("id:native-mobile-nav")).toBe(true);
      expect(view.shows("id:native-secondary-nav")).toBe(false);
      expect(view.shows("id:native-panel-right")).toBe(false);
      expect(view.shows("id:native-panel-bottom")).toBe(false);
      expect(view.shows("id:native-shell-fill")).toBe(true);
      expect(view.shows("id:native-shell-scroll")).toBe(false);

      const card = cardBox(view);
      const content = view.layout("id:settings-content");
      const home = view.layout("id:settings-home");
      expect(content).toBeDefined();
      expect(home).toBeDefined();
      expect(insideCard(content!, card)).toBe(true);
      expect(insideCard(home!, card)).toBe(true);
      // Card-relative width contract: 390 x 374 px (8pt compact inset), 767 x
      // 751 px (8pt inset, no sidebar in the phone band); the content equals
      // the card's content column.
      expect(Math.round(card.width)).toBe(width === 390 ? 374 : 751);
      expect(Math.round(content!.width)).toBe(Math.round(card.width));
      // Every group card exists on the content home and fits the card.
      for (const group of SETTINGS_GROUPS) {
        const groupBox = view.layout(`id:settings-group-${group.id}`);
        expect({ width, group: group.id, exists: !!groupBox }).toEqual({ width, group: group.id, exists: true });
        expect({ width, group: group.id, inCard: insideCard(groupBox!, card) }).toEqual({ width, group: group.id, inCard: true });
      }
      // Scrolling the home inside `settings-content` reaches the last group.
      for (let i = 0; i < 30; i += 1) {
        const box = view.layout("id:settings-group-deployment");
        if (box && !box.clipped) break;
        await view.scroll("id:settings-content", 200);
      }
      const lastGroup = view.layout("id:settings-group-deployment");
      expect(lastGroup).toBeDefined();
      expect(lastGroup!.clipped).toBe(false);
      expect(lastGroup!.x + lastGroup!.width).toBeLessThanOrEqual(card.x + card.width + 1);

      // Open the appearance group from the content home: a section body and
      // its tabs mount inside the card, the Back control stays inside the
      // card, and the secondary column never appears.
      await view.press("id:settings-group-appearance");
      await view.waitFor("id:settings-appearance", { timeout: 30_000 });
      await view.wait(300);
      expect(view.shows("id:native-secondary-nav")).toBe(false);
      const body = view.layout("id:settings-section-body");
      const tabs = view.layout("id:settings-section-tabs");
      const crumb = view.layout("id:settings-breadcrumb");
      const back = view.layout("id:settings-back-section");
      expect(body).toBeDefined();
      expect(tabs).toBeDefined();
      expect(crumb).toBeDefined();
      expect(back).toBeDefined();
      expect(insideCard(body!, card)).toBe(true);
      expect(insideCard(tabs!, card)).toBe(true);
      expect(insideCard(crumb!, card)).toBe(true);
      expect(insideCard(back!, card)).toBe(true);
      expect(view.texts().join("\n")).toContain("颜色偏好");

      // Back to the home and to the workspace remain reachable.
      await view.press("id:settings-back-section");
      await view.waitFor("id:settings-home");
      await view.press("id:settings-back-workspace");
      await view.waitFor("id:work-mode-sessions");
    }, 120_000);
  }
}

test("WEB: 1280 light/dark — settings card, titles, descriptions and selected row ink clear WCAG AA", async () => {
  for (const scheme of ["light", "dark"] as const) {
    const view = await app(1280, scheme);
    if (!(await browserTarget(view))) return;
    await view.waitFor("id:native-shell", { timeout: 30_000 });
    await openSettings(view);
    if (!view.shows("id:settings-home")) {
      await view.press("id:settings-home-button");
      await view.waitFor("id:settings-home");
    }
    await view.wait(300);

    const cardBg = view.viewStyle("id:native-canvas")?.backgroundColor ?? null;
    expect({ scheme, cardBg: cardBg !== null }).toEqual({ scheme, cardBg: true });
    expect({ scheme, darkCard: cardBg }).toEqual({ scheme, darkCard: scheme === "dark" ? "#0d0d0dff" : "#e4e6ebff" });
    const cardHex = cardBg!.slice(0, 7);

    // Page root / content column paint no surface over the card face.
    expect(view.viewStyle("id:settings-page")?.backgroundColor ?? null).toBe(null);
    expect(view.viewStyle("id:settings-content")?.backgroundColor ?? null).toBe(null);

    const selectedRowBg = view.viewStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("models")}`)?.backgroundColor ?? null;
    const plainRowBg = view.viewStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("account")}`)?.backgroundColor ?? null;
    expect({ scheme, selectedRowBg: selectedRowBg !== null }).toEqual({ scheme, selectedRowBg: true });
    expect({ scheme, plainRowBg }).toEqual({ scheme, plainRowBg: null });
    const selectedSurface = over(selectedRowBg!, cardHex);

    const checks: Array<{ name: string; ink: string; surface: string }> = [
      {
        name: "nav-selected",
        ink: view.spanStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("models")} >> text:${settingsGroupLabel("models")}`)?.color ?? "",
        surface: selectedSurface,
      },
      {
        name: "nav-inactive",
        ink: view.spanStyle(`id:native-secondary-nav >> label:${settingsGroupLabel("account")} >> text:${settingsGroupLabel("account")}`)?.color ?? "",
        surface: cardHex,
      },
      {
        name: "home-title",
        ink: view.spanStyle(`id:settings-group-account >> text:${settingsGroupLabel("account")}`)?.color ?? "",
        surface: cardHex,
      },
      {
        name: "home-description",
        ink: view.spanStyle(`id:settings-group-account >> text:当前登录的账号，以及这台部署持有的密钥。`)?.color ?? "",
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
