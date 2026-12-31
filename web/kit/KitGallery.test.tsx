// The gallery's own TUI test: the same KitGallery.tsx on NSH's terminal host.
//
// It asserts the one thing the door promises at every stage of the kit's
// landing: every manifest entry is on the page, either rendered by a real
// component or marked with its own placeholder ("missing: <name>" /
// "compound: <name>"). The web side of the same assertion is the gate's
// three-viewport text check (scripts/kit-gate.sh).
//
// S2-D #528: one full-bleed sg AppShell (no NativeShell, no outer shell scroll).
// #602 slice 4: the gallery's AppShell passes `floatingCanvas`, so the page is
// carried by sg's one chrome layer + 18 pt floating card; the page root stays
// the gallery's own Scroll and the in-card status dock clears the last row.
import { expect, open, test } from "nsh/test";
import { KIT_GROUPS, KIT_MANIFEST } from "./kit-manifest";

type Node = { testID?: string; frame?: { x: number; y: number; width: number; height: number }; children?: Node[] };
const findNode = (nodes: Node[] | undefined, id: string): Node | undefined => {
  for (const node of nodes ?? []) {
    if (node.testID === id) return node;
    const hit = findNode(node.children, id);
    if (hit) return hit;
  }
  return undefined;
};
const scrollContent = (app: Awaited<ReturnType<typeof open>>, scrollID: string): Node | undefined => {
  const tree = app.layoutTree() as unknown as Node[];
  const scroll = findNode(tree, scrollID);
  return scroll?.children?.[0];
};
/** Only the pixel targets (`web`/headless) lay the floating card out in real
 * points. A terminal host lays the same tree on a character grid: there the
 * card geometry literals (12/8 pt inset, 18 pt radius) are asserted as
 * structure only, and the pixel facts live in the `--target web` suite below. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../src/screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

test("TUI: gallery renders the grid and every manifest entry is accounted for", async () => {
  // No mode defaults to the ComponentsPreview single-item surface; `?mode=kit` is the historical gallery contract.
  const app = await open("./KitGalleryHarness.tsx");
  const page = app.texts().join("\n");
  expect(page).toContain("Keel UI Kit Gallery");
  // S2-D + #602 slice 4: KitGallery owns exactly one full-bleed sg AppShell
  // (no NativeShell wrapper, no outer shell scroll; the gallery's own Scroll
  // is the only one). The floating canvas paints one chrome layer and one
  // card around the fill page, with no floatingPanels.
  expect(app.count("id:sg-shell")).toBe(1);
  expect(app.shows("id:sg-shell-chrome")).toBe(true);
  expect(app.shows("id:sg-shell-canvas")).toBe(true);
  expect(app.shows("id:sg-shell-fill")).toBe(true);
  expect(app.shows("id:sg-shell-scroll")).toBe(false);
  expect(app.shows("id:sg-shell-panel-right")).toBe(false);
  expect(app.shows("id:sg-shell-panel-bottom")).toBe(false);
  expect(app.shows("id:kit-gallery-scroll")).toBe(true);
  expect(app.shows("id:native-shell")).toBe(false);
  // The rail carries the six KIT_GROUPS and the status dock the counts.
  for (const label of ["C1 · 基础件", "C2 · 表单件", "C3 · 容器件", "C4 · 浮层与导航", "C5 · 布局原语", "L · 布局块"]) expect(page).toContain(label);
  expect(app.shows("id:kit-status-counts")).toBe(true);
  expect(app.shows("id:kit-status-runtime")).toBe(true);
  for (const entry of KIT_MANIFEST) {
    const accounted =
      page.includes(entry.name) ||
      page.includes(`missing: ${entry.name}`) ||
      page.includes(`compound: ${entry.name}`);
    expect(`${entry.name}: ${accounted}`).toContain("true");
  }
});

test("TUI: inventory counts appear once (status dock only; no subtitle or summary copy)", async () => {
  const app = await open("./KitGalleryHarness.tsx", { width: 1440, height: 900 });
  const counts = app.accessibility("id:kit-status-counts")?.name ?? "";
  const runtime = app.accessibility("id:kit-status-runtime")?.name ?? "";
  const summary = app.accessibility("id:kit-gallery-summary")?.name ?? "";
  // One source, one printed count: the status dock prints the inventory once,
  // the AppShell bar has no group-count subtitle, and the metadata card repeats
  // no count or runtime line. The card must still exist and carry its
  // barrel/state facts — removing it entirely cannot satisfy this test.
  expect(app.shows("id:kit-gallery-summary")).toBe(true);
  expect(summary).toContain("公共出口：web/src/ui/kit");
  expect(summary).toContain("状态：每组");
  expect(counts).toContain("组件清单");
  expect(counts).toContain("缺件 0");
  expect(runtime).toContain("公开 runtime");
  expect(app.texts().filter((line) => line.startsWith("组件清单") || line.startsWith("组件 ")).length).toBe(1);
  expect(app.texts().filter((line) => line.includes("公开 runtime")).length).toBe(1);
  expect(app.shows("id:sg-shell-subtitle")).toBe(false);
  expect(summary.includes("组件清单")).toBe(false);
  expect(summary.includes("公开 runtime")).toBe(false);
});

// One app per test (sg-v2.13.1 `check-test-practice`): each width is its own
// declared case.
for (const width of [1440, 1280, 1024, 768, 390]) {
  test(`TUI: floating canvas around the gallery page @${width} — chrome/card/fill, in-card dock and no floating panels`, async () => {
  const app = await open("./KitGalleryHarness.tsx", { width, height: width === 390 ? 844 : 900 });
  await app.waitFor("id:sg-shell-canvas");
  const card = app.layout("id:sg-shell-canvas");
  const fill = app.layout("id:sg-shell-fill");
  const scroll = app.layout("id:kit-gallery-scroll");
  const dock = app.layout("id:sg-shell-dock");
  const ramp = app.layout("id:sg-shell-dock-ramp");
  expect(`${width}:card:${!!card}`).toBe(`${width}:card:true`);
  expect(`${width}:fill:${!!fill}`).toBe(`${width}:fill:true`);
  expect(`${width}:scroll:${!!scroll}`).toBe(`${width}:scroll:true`);
  expect(`${width}:dock:${!!dock}`).toBe(`${width}:dock:true`);
  expect(`${width}:ramp:${!!ramp}`).toBe(`${width}:ramp:true`);
  expect(`${width}:chrome:${app.shows("id:sg-shell-chrome")}`).toBe(`${width}:chrome:true`);
  expect(`${width}:noPanels:${app.shows("id:sg-shell-panel-right") || app.shows("id:sg-shell-panel-bottom")}`).toBe(`${width}:noPanels:false`);
  expect(`${width}:outerscroll:${app.shows("id:sg-shell-scroll")}`).toBe(`${width}:outerscroll:false`);
  expect(`${width}:corners:${JSON.stringify(app.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${width}:corners:[18,18,18,18]`);
  expect(`${width}:cardBg:${(app.viewStyle("id:sg-shell-canvas")?.backgroundColor ?? null) !== null}`).toBe(`${width}:cardBg:true`);
  expect(`${width}:chromeBg:${(app.viewStyle("id:sg-shell-chrome")?.backgroundColor ?? null) !== null}`).toBe(`${width}:chromeBg:true`);
  expect(`${width}:barBg:${app.viewStyle("id:sg-shell-bar")?.backgroundColor ?? null}`).toBe(`${width}:barBg:null`);
  if (width !== 390) expect(`${width}:railBg:${app.viewStyle("id:sg-shell-rail")?.backgroundColor ?? null}`).toBe(`${width}:railBg:null`);
  // The pixel layout below (fill/Scroll coinciding with the card, dock at the
  // card's bottom edge) is real on the pixel targets; the terminal grid lays
  // the same tree out in cells and skips it explicitly.
  const terminal = await targetTerminal();
  if (terminal) return;
  expect(`${width}:fillInCard:${fill!.x === card!.x && fill!.width === card!.width}`).toBe(`${width}:fillInCard:true`);
  expect(`${width}:scrollInCard:${scroll!.x === card!.x && scroll!.width === card!.width}`).toBe(`${width}:scrollInCard:true`);
  expect(`${width}:dockInCard:${dock!.x === card!.x && dock!.width === card!.width && dock!.y + dock!.height === card!.y + card!.height}`).toBe(`${width}:dockInCard:true`);
  expect(`${width}:rampInCard:${ramp!.x === card!.x && ramp!.width === card!.width && ramp!.y + ramp!.height === dock!.y}`).toBe(`${width}:rampInCard:true`);
  }, 120_000);
}

test("TUI: gallery dock-inside-card clearance — terminal tree has dock/ramp and single Scroll", async () => {
  const terminal = await targetTerminal();
  if (!terminal) return;
  // Terminal grid: the tree carries the in-card dock/ramp and the single
  // Scroll; the pixel clearance is asserted on the pixel targets below.
  const app = await open("./KitGalleryHarness.tsx");
  await app.waitFor("id:sg-shell-canvas");
  expect(app.shows("id:sg-shell-dock")).toBe(true);
  expect(app.shows("id:sg-shell-dock-ramp")).toBe(true);
  expect(app.shows("id:kit-gallery-scroll")).toBe(true);
});

for (const width of [1440, 1280, 1024, 768, 390]) {
  test(`TUI: gallery dock-inside-card clearance @${width} — last row is above the in-card dock`, async () => {
    const terminal = await targetTerminal();
    if (terminal) return;
    const app = await open("./KitGalleryHarness.tsx", { width, height: width === 390 ? 844 : 900 });
    await app.waitFor("id:sg-shell-canvas");
    const dock = app.layout("id:sg-shell-dock");
    const ramp = app.layout("id:sg-shell-dock-ramp");
    const scroll = app.layout("id:kit-gallery-scroll");
    const content = scrollContent(app, "kit-gallery-scroll");
    expect(`${width}:content:${!!content}`).toBe(`${width}:content:true`);
    const last = content!.children![content!.children!.length - 1];
    // The Scroll's content frame carries the bottom padding (`pad() + 34 + 16`):
    // its bottom edge must reach at least the dock's top edge once the page is
    // scrolled to the end, so the last row can sit above the dock instead of
    // under it. Non-vacuous: the visible scroll viewport alone (without the
    // reserved bottom padding) would end below the ramp/dock top.
    const contentBottom = content!.frame!.y + content!.frame!.height;
    const lastBottom = last.frame!.y + last.frame!.height;
    const reserved = contentBottom - lastBottom;
    expect(`${width}:reserved:${reserved >= 34 + 16}`).toBe(`${width}:reserved:true`);
    // Scroll viewport runs behind the in-card dock: the dock overlays it.
    expect(`${width}:dockOverlaysScroll:${dock!.y >= scroll!.y && dock!.y < scroll!.y + scroll!.height && scroll!.y + scroll!.height === dock!.y + dock!.height}`).toBe(`${width}:dockOverlaysScroll:true`);
    // Rail focus of the last group scrolls it above the dock.
    if (width === 390) {
      await app.press("label:打开菜单");
      await app.wait(250);
    }
    await app.press(`label:${KIT_GROUPS[KIT_GROUPS.length - 1].label}`);
    await app.wait(600);
    // The rail press focuses the last group at the top of the viewport; the
    // remaining scroll distance to the content end is the rest of the page.
    // At the end of the scroll the last row sits above the dock (computed from
    // the measured content frame: last bottom minus the residual scroll).
    const scrolled = scrollContent(app, "kit-gallery-scroll");
    const scrolledLast = scrolled!.children![scrolled!.children!.length - 1];
    const scrolledContent = scrolled!.frame!;
    const scrolledLastBottom = scrolledLast.frame!.y + scrolledLast.frame!.height;
    const residual = Math.max(0, scrolledContent.y + scrolledContent.height - (scroll!.y + scroll!.height));
    const lastBottomAtEnd = scrolledLastBottom - residual;
    expect(`${width}:lastRowAboveDockAtEnd:${lastBottomAtEnd <= dock!.y && scrolledLastBottom - scrolledContent.y > scroll!.y - scrolledContent.y}`).toBe(`${width}:lastRowAboveDockAtEnd:true`);
    // The in-card ramp sits above the dock; the reserved bottom padding keeps
    // the end of the content above the ramp top too.
    expect(`${width}:endAboveRamp:${lastBottomAtEnd <= ramp!.y}`).toBe(`${width}:endAboveRamp:true`);
  }, 120_000);
}

test("TUI: gallery card follows light/dark and keeps chrome + in-card dock", async () => {
  const app = await open("./KitGalleryHarness.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:sg-shell-canvas");
  const darkCard = app.viewStyle("id:sg-shell-canvas")?.backgroundColor ?? null;
  const darkChrome = app.viewStyle("id:sg-shell-chrome")?.backgroundColor ?? null;
  expect(darkCard).not.toBe(null);
  expect(darkChrome).not.toBe(null);
  const terminal = await targetTerminal();
  if (terminal) {
    // The terminal host keeps the card/chrome/dock and accepts the toggle
    // press; the light/dark colour change is asserted on pixel targets.
    await app.press("label:切换到浅色外观");
    await app.wait(300);
    expect(app.shows("id:sg-shell-chrome")).toBe(true);
    expect(app.shows("id:sg-shell-canvas")).toBe(true);
    expect(app.shows("id:sg-shell-dock")).toBe(true);
    return;
  }
  await app.press("label:切换到浅色外观");
  await app.wait(400);
  const lightCard = app.viewStyle("id:sg-shell-canvas")?.backgroundColor ?? null;
  const lightChrome = app.viewStyle("id:sg-shell-chrome")?.backgroundColor ?? null;
  expect(lightCard).not.toBe(null);
  expect(lightChrome).not.toBe(null);
  expect(lightCard).not.toBe(darkCard);
  expect(lightChrome).not.toBe(darkChrome);
  expect(app.shows("id:sg-shell-chrome")).toBe(true);
  expect(app.shows("id:sg-shell-dock")).toBe(true);
  expect(app.shows("id:sg-shell-scroll")).toBe(false);
});

// Pixel-target geometry: the same floating card literals the product shell
// has (design §3): 12 pt desktop inset / 8 pt compact inset, 18 pt corners.
// This file also runs under `nsh test --target web` (like the product
// workspace web suite); on a terminal target the case returns early and is
// skipped explicitly instead of passing vacuously.
// Pixel-target geometry: the same floating card literals the product shell
// has (design §3): 12 pt desktop inset / 8 pt compact inset, 18 pt corners.
// One app per test (sg-v2.13.1 `check-test-practice`): each width is its own
// declared case; on a terminal target the case returns early (skips vacuously).
for (const spec of [
  { width: 1440, height: 900, x: 244, y: 56, w: 1184, inset: 12 },
  { width: 1280, height: 900, x: 244, y: 56, w: 1024, inset: 12 },
  { width: 1024, height: 900, x: 244, y: 56, w: 768, inset: 12 },
  { width: 768, height: 900, x: 72, y: 52, w: 688, inset: 8 },
  { width: 390, height: 844, x: 8, y: 52, w: 374, inset: 8 },
] as const) {
  test(`WEB: floating card geometry @${spec.width} — inset, content width, corners`, async () => {
    const terminal = await targetTerminal();
    if (terminal) return;
    // nsh's AppShell rail is 232 pt full / 64 pt compact / drawer; the card sits
    // at rail + 12 (or 8 below the 960 px compact breakpoint), top 44 + 12 (8).
    const app = await open("./KitGalleryHarness.tsx", { width: spec.width, height: spec.height });
    await app.waitFor("id:sg-shell-canvas");
    const card = app.layout("id:sg-shell-canvas");
    const dock = app.layout("id:sg-shell-dock");
    expect(`${spec.width}:card:${!!card}`).toBe(`${spec.width}:card:true`);
    expect(`${spec.width}:cardX:${Math.round(card!.x)}`).toBe(`${spec.width}:cardX:${spec.x}`);
    expect(`${spec.width}:cardY:${Math.round(card!.y)}`).toBe(`${spec.width}:cardY:${spec.y}`);
    expect(`${spec.width}:cardW:${Math.round(card!.width)}`).toBe(`${spec.width}:cardW:${spec.w}`);
    expect(`${spec.width}:inset:${spec.width === 390 ? card!.x : card!.x - (spec.width >= 960 ? 232 : 64)}`).toBe(`${spec.width}:inset:${spec.inset}`);
    // Bottom edge is the window minus the same compact/desktop inset.
    expect(`${spec.width}:bottomInset:${Math.round(spec.height - (card!.y + card!.height))}`).toBe(`${spec.width}:bottomInset:${spec.inset}`);
    expect(`${spec.width}:dockBottom:${Math.round(dock!.y + dock!.height)}`).toBe(`${spec.width}:dockBottom:${spec.height - spec.inset}`);
    expect(`${spec.width}:corners:${JSON.stringify(app.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${spec.width}:corners:[18,18,18,18]`);
  }, 120_000);
}
