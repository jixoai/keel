// S2-D #528: the review modes own one sg AppShell as-is.
//
// - default preview: AppShell rail = PREVIEW_SECTIONS + 全部, activeId =
//   sectionFilter, onNavigate = selectSection; the page fills the content
//   region and owns its one Scroll (no outer `sg-shell-scroll`).
// - ?mode=canvas: the same shell, with ComponentsCanvas mounted inside; the
//   rail's section selection filters the canvas groups.
// - ?mode=kit: KitGallery is returned directly and owns its own AppShell (one
//   `sg-shell`, never a nested one).
//
// #602 slice 4: both review modes use the floating canvas — one chrome layer
// + one 18 pt card, the review page keeps its own Scroll inside the card, the
// canvas is its own tool surface clipped by the card, and the in-card status
// dock sits below the content's reserved bottom padding.
import { expect, open, test } from "nsh/test";

type Node = { testID?: string; frame?: { x: number; y: number; width: number; height: number }; children?: Node[] };
const findNode = (nodes: Node[] | undefined, id: string): Node | undefined => {
  for (const node of nodes ?? []) {
    if (node.testID === id) return node;
    const hit = findNode(node.children, id);
    if (hit) return hit;
  }
  return undefined;
};
const scrollContent = (app: Awaited<ReturnType<typeof open>>, scrollID: string): Node | undefined =>
  findNode(app.layoutTree() as unknown as Node[], scrollID)?.children?.[0];
/** Only the pixel targets (`web`/headless) lay the floating card out in real
 * points; the terminal grid asserts structure only and the literals live in
 * the WEB case below. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../src/screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}

const shell = (app: Awaited<ReturnType<typeof open>>) => ({
  shells: app.count("id:sg-shell"),
  chrome: app.shows("id:sg-shell-chrome"),
  canvas: app.shows("id:sg-shell-canvas"),
  fill: app.shows("id:sg-shell-fill"),
  outerScroll: app.shows("id:sg-shell-scroll"),
  panels: app.shows("id:sg-shell-panel-right") || app.shows("id:sg-shell-panel-bottom"),
  native: app.shows("id:native-shell"),
});

test("TUI: default preview is one floating fill AppShell around the review surface", async () => {
  const app = await open("./ComponentsPreviewHarness.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:sg-shell");
  expect(shell(app)).toEqual({ shells: 1, chrome: true, canvas: true, fill: true, outerScroll: false, panels: false, native: false });
  const page = app.texts().join("\n");
  expect(page).toContain("Components Preview");
  for (const label of ["全部", "Pages · 页面", "Composites · 复合组件", "Components · 组件"]) expect(page).toContain(label);
  expect(app.shows("id:preview-review-controls")).toBe(true);
  expect(app.shows("id:preview-status-coverage")).toBe(true);
  expect(app.shows("id:preview-status-exports")).toBe(true);

  // The rail is the section switch (onNavigate = selectSection); the content
  // keeps one shell and shows the section's first entry.
  const beforeSection = app.accessibility("id:preview-review-section")?.name ?? "";
  await app.press("label:Pages · 页面");
  await app.waitFor("id:preview-entry-card-Conversation");
  const afterSection = app.accessibility("id:preview-review-section")?.name ?? "";
  expect(beforeSection).not.toBe(afterSection);
  expect(afterSection).toContain("Pages · 页面");
  expect(app.texts().join("\n")).toContain("Conversation · page · page");
  expect(shell(app)).toEqual({ shells: 1, chrome: true, canvas: true, fill: true, outerScroll: false, panels: false, native: false });
});

// One app per test (sg-v2.13.1 `check-test-practice`): each width is its own
// declared case.
for (const width of [1440, 1280, 1024, 768, 390]) {
  test(`TUI: default preview surfaces inside the card @${width} — controls band, own Scroll, in-card dock clearance`, async () => {
  const app = await open("./ComponentsPreviewHarness.tsx", { width, height: width === 390 ? 844 : 900 });
  await app.waitFor("id:sg-shell-canvas");
  const card = app.layout("id:sg-shell-canvas")!;
  const controls = app.layout("id:preview-review-controls")!;
  const dock = app.layout("id:sg-shell-dock")!;
  const ramp = app.layout("id:sg-shell-dock-ramp")!;
  expect(`${width}:card:${!!card && card.width > 0}`).toBe(`${width}:card:true`);
  expect(`${width}:controlsFilled:${(app.viewStyle("id:preview-review-controls")?.backgroundColor ?? null) !== null}`).toBe(`${width}:controlsFilled:true`);
  expect(`${width}:cardCorners:${JSON.stringify(app.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${width}:cardCorners:[18,18,18,18]`);
  expect(`${width}:dock:${!!dock && !!ramp}`).toBe(`${width}:dock:true`);
  // The review page root transparent-under-the-card fact is asserted from
  // computed styles in capture.mjs (design §4); the pixel layout below
  // (fill/controls/Scroll filling the card width, dock at the card bottom,
  // reserved bottom padding above the ramp) is asserted on pixel targets.
  const terminal = await targetTerminal();
  if (terminal) return;
  const fill = app.layout("id:sg-shell-fill")!;
  expect(`${width}:fillInCard:${fill.x === card.x && fill.width === card.width}`).toBe(`${width}:fillInCard:true`);
  expect(`${width}:controlsInCard:${controls.x === card.x && controls.width === card.width}`).toBe(`${width}:controlsInCard:true`);
  expect(`${width}:dockInCard:${dock.x === card.x && dock.width === card.width && dock.y + dock.height === card.y + card.height}`).toBe(`${width}:dockInCard:true`);
  expect(`${width}:rampInCard:${ramp.x === card.x && ramp.width === card.width && ramp.y + ramp.height === dock.y}`).toBe(`${width}:rampInCard:true`);
  if (width < 520) {
    // #738 P2-10: below the compact picker breakpoint the anchor rides inside
    // the panel scroll after the panel instead of pinning a fixed 168px strip
    // over the first screen. The first screen belongs to the stage: the panel
    // scroll meets the dock, no separate `preview-review-scroll` strip exists
    // in first paint, and the inline anchor is wholly below the bay/card.
    const host = app.layout("id:preview-panel-scroll")!;
    expect(`${width}:hostMeetsDock:${host.y + host.height === card.y + card.height && dock.y >= host.y}`).toBe(`${width}:hostMeetsDock:true`);
    expect(`${width}:noFixedAnchor:${app.layout("id:preview-review-scroll") === null}`).toBe(`${width}:noFixedAnchor:true`);
    const bay = app.layout("id:preview-panel-bay")!;
    const panelBody = app.layout("id:preview-panel")!;
    const anchor = app.layout("id:preview-review-anchor")!;
    expect(`${width}:anchorExists:${!!anchor}`).toBe(`${width}:anchorExists:true`);
    // Disjoint bounding boxes: the anchor starts at/after the bay and panel
    // body bottoms (zero overlap), and it is not on the first screen.
    expect(`${width}:anchorBelowBay:${anchor.y >= bay.y + bay.height}`).toBe(`${width}:anchorBelowBay:true`);
    expect(`${width}:anchorBelowPanel:${anchor.y >= panelBody.y + panelBody.height}`).toBe(`${width}:anchorBelowPanel:true`);
    expect(`${width}:anchorOffFirstScreen:${anchor.y >= host.y + host.height}`).toBe(`${width}:anchorOffFirstScreen:true`);
    // The inline content keeps the dock clearance: the entry card ends at
    // least the dock + ramp height above the anchor's own bottom edge.
    const anchorNode = findNode(app.layoutTree() as unknown as Node[], "preview-review-anchor")!;
    const cardNode = findNode(anchorNode.children, "preview-entry-card-Button")!;
    const reserved = (anchorNode.frame!.y + anchorNode.frame!.height) - (cardNode.frame!.y + cardNode.frame!.height);
    expect(`${width}:anchorReserved:${reserved >= 34 + 16}`).toBe(`${width}:anchorReserved:true`);
    // Scroll the panel host to its end: the inline anchor's card lands above
    // the ramp and stays inside the card viewport.
    await app.scroll("id:preview-panel-scroll", 4000);
    const cardAfter = app.layout("id:preview-entry-card-Button")!;
    expect(`${width}:scrolledCardAboveRamp:${cardAfter.y >= host.y && cardAfter.y + cardAfter.height <= ramp.y}`).toBe(`${width}:scrolledCardAboveRamp:true`);
  } else {
    const scroll = app.layout("id:preview-review-scroll")!;
    expect(`${width}:scrollInCard:${scroll.x === card.x && scroll.width === card.width}`).toBe(`${width}:scrollInCard:true`);
    const content = scrollContent(app, "preview-review-scroll")!;
    const last = content.children![content.children!.length - 1]!;
    const contentBottom = content.frame!.y + content.frame!.height;
    const lastBottom = last.frame!.y + last.frame!.height;
    const reserved = contentBottom - lastBottom;
    expect(`${width}:reserved:${reserved >= 34 + 16}`).toBe(`${width}:reserved:true`);
    expect(`${width}:lastAboveRamp:${lastBottom <= ramp.y}`).toBe(`${width}:lastAboveRamp:true`);
    expect(`${width}:scrollMeetsDock:${scroll.y + scroll.height === card.y + card.height && dock.y >= scroll.y}`).toBe(`${width}:scrollMeetsDock:true`);
  }
  }, 120_000);
}

test("TUI: ?mode=canvas is one floating AppShell and the rail section filters the canvas groups", async () => {
  const app = await open("./ComponentsPreviewCanvasHarness.tsx", { width: 1440, height: 900 });
  await app.waitFor("id:canvas-root");
  await app.waitFor("id:sg-shell-canvas");
  expect(shell(app)).toEqual({ shells: 1, chrome: true, canvas: true, fill: true, outerScroll: false, panels: false, native: false });
  expect(app.shows("id:canvas-group-jump-base")).toBe(true);
  expect(app.shows("id:canvas-group-jump-pages")).toBe(true);
  const groupsBefore = app.texts().filter((line) => line.startsWith("Pages · 页面"));
  expect(groupsBefore.length).toBeGreaterThan(0);

  await app.press("label:Pages · 页面");
  await app.waitFor("id:canvas-group-jump-base", { state: "gone" });
  expect(app.shows("id:canvas-group-jump-pages")).toBe(true);
  expect(app.shows("id:canvas-group-jump-form")).toBe(false);
  expect(shell(app)).toEqual({ shells: 1, chrome: true, canvas: true, fill: true, outerScroll: false, panels: false, native: false });
});

for (const width of [1440, 1280, 1024, 768, 390]) {
  test(`TUI: canvas keeps its own tool surface clipped by the card and clears the in-card dock @${width}`, async () => {
  const app = await open("./ComponentsPreviewCanvasHarness.tsx", { width, height: width === 390 ? 844 : 900 });
  await app.waitFor("id:canvas-root");
  const card = app.layout("id:sg-shell-canvas")!;
  const root = app.layout("id:canvas-root")!;
  const viewport = app.layout("id:canvas-viewport")!;
  const toolbar = app.layout("id:canvas-toolbar")!;
  const statusBar = app.layout("id:canvas-status-bar")!;
  const dock = app.layout("id:sg-shell-dock")!;
  const ramp = app.layout("id:sg-shell-dock-ramp")!;
  // The canvas root is a tool surface: it keeps its own fill (its own
  // surface, clipped by the card's 18 pt overflow) while the card stays the
  // floating surface.
  expect(`${width}:rootFilled:${(app.viewStyle("id:canvas-root")?.backgroundColor ?? null) !== null}`).toBe(`${width}:rootFilled:true`);
  expect(`${width}:viewportFilled:${(app.viewStyle("id:canvas-viewport")?.backgroundColor ?? null) !== null}`).toBe(`${width}:viewportFilled:true`);
  expect(`${width}:corners:${JSON.stringify(app.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${width}:corners:[18,18,18,18]`);
  expect(`${width}:dock:${!!dock && !!ramp}`).toBe(`${width}:dock:true`);
  const terminal = await targetTerminal();
  if (terminal) return;
  // The canvas root fills the card edge to edge (clipped by the card
  // corners) and stays bounded inside the card.
  expect(`${width}:rootInCard:${root.x === card.x && root.y === card.y && root.width === card.width && root.height === card.height}`).toBe(`${width}:rootInCard:true`);
  expect(`${width}:order:${toolbar.y + toolbar.height <= viewport.y && viewport.y + viewport.height <= statusBar.y}`).toBe(`${width}:order:true`);
  expect(`${width}:dockInCard:${dock.x === card.x && dock.width === card.width && dock.y + dock.height === card.y + card.height}`).toBe(`${width}:dockInCard:true`);
  expect(`${width}:rampInCard:${ramp.x === card.x && ramp.width === card.width && ramp.y + ramp.height === dock.y}`).toBe(`${width}:rampInCard:true`);
  }, 120_000);
}

// Pixel-target geometry: the floating card literals for both review modes
// (AppShell rail is 232 pt full / 64 pt compact / drawer; card inset 12 pt on
// desktop, 8 pt below the 960 px compact breakpoint, 18 pt corners).
// Pixel-target geometry: the floating card literals for both review modes
// (AppShell rail is 232 pt full / 64 pt compact / drawer; card inset 12 pt on
// desktop, 8 pt below the 960 px compact breakpoint, 18 pt corners).
// One app per test (sg-v2.13.1 `check-test-practice`): each width is its own
// declared pair of cases — default review, then canvas.
const GEOMETRY_EXPECT = [
  { width: 1440, height: 900, x: 244, y: 56, w: 1184, inset: 12 },
  { width: 1280, height: 900, x: 244, y: 56, w: 1024, inset: 12 },
  { width: 1024, height: 900, x: 244, y: 56, w: 768, inset: 12 },
  { width: 768, height: 900, x: 72, y: 52, w: 688, inset: 8 },
  { width: 390, height: 844, x: 8, y: 52, w: 374, inset: 8 },
] as const;

for (const spec of GEOMETRY_EXPECT) {
  test(`WEB: preview floating card geometry @${spec.width} — default review`, async () => {
    const terminal = await targetTerminal();
    if (terminal) return;
    const pv = await open("./ComponentsPreviewHarness.tsx", { width: spec.width, height: spec.height });
    await pv.waitFor("id:sg-shell-canvas");
    const pvCard = pv.layout("id:sg-shell-canvas")!;
    expect(`${spec.width}:pvX:${Math.round(pvCard.x)}`).toBe(`${spec.width}:pvX:${spec.x}`);
    expect(`${spec.width}:pvY:${Math.round(pvCard.y)}`).toBe(`${spec.width}:pvY:${spec.y}`);
    expect(`${spec.width}:pvW:${Math.round(pvCard.width)}`).toBe(`${spec.width}:pvW:${spec.w}`);
    expect(`${spec.width}:pvBottomInset:${Math.round(spec.height - (pvCard.y + pvCard.height))}`).toBe(`${spec.width}:pvBottomInset:${spec.inset}`);
    expect(`${spec.width}:pvCorners:${JSON.stringify(pv.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${spec.width}:pvCorners:[18,18,18,18]`);
    // Default review: controls band keeps its fill; the review scroll content
    // reserves the dock + ramp bottom padding (>= 50 pt) so the last row is
    // not hidden by the in-card dock at any width.
    expect(`${spec.width}:pvControlsFilled:${(pv.viewStyle("id:preview-review-controls")?.backgroundColor ?? null) !== null}`).toBe(`${spec.width}:pvControlsFilled:true`);
  }, 120_000);

  test(`WEB: preview floating card geometry @${spec.width} — canvas mode`, async () => {
    const terminal = await targetTerminal();
    if (terminal) return;
    const cv = await open("./ComponentsPreviewCanvasHarness.tsx", { width: spec.width, height: spec.height });
    await cv.waitFor("id:canvas-root");
    const cvCard = cv.layout("id:sg-shell-canvas")!;
    expect(`${spec.width}:cvX:${Math.round(cvCard.x)}`).toBe(`${spec.width}:cvX:${spec.x}`);
    expect(`${spec.width}:cvW:${Math.round(cvCard.width)}`).toBe(`${spec.width}:cvW:${spec.w}`);
    expect(`${spec.width}:cvCorners:${JSON.stringify(cv.viewStyle("id:sg-shell-canvas")?.cornerRadii ?? null)}`).toBe(`${spec.width}:cvCorners:[18,18,18,18]`);
    // The canvas root fills the card edge to edge (clipped by the card corners)
    // and stays bounded inside the card.
    const root = cv.layout("id:canvas-root")!;
    expect(`${spec.width}:cvRootFillsCard:${root.x === cvCard.x && root.y === cvCard.y && root.width === cvCard.width && root.height === cvCard.height}`).toBe(`${spec.width}:cvRootFillsCard:true`);
  }, 120_000);
}
