// S2-C (#528): the workspace content columns inside NativeShell's fill page.
//
// The TUI suite proves the slots/columns exist; these browser cases prove the
// properties a cell grid cannot: the content page is the only scroller (no
// outer `native-shell-scroll`), the right status pane restores its stored
// width, and the content policy closes it when the conversation drops below
// 480px. The packaged before/after captures are gated by these assertions.
import { expect, open, test } from "nsh/test";

const app = (width: number, storage: Record<string, string> = {}) =>
  open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height: width <= 390 ? 844 : 900,
    storage,
    host: { params: { fixture: true } },
  });

/** Only `--target web` has a real pixel viewport and settable width. A
 * terminal host skips the case explicitly instead of passing vacuously. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

async function openSession(view: Awaited<ReturnType<typeof open>>, title: string) {
  if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
    await view.press("id:work-mode-sessions");
    await view.waitFor("id:session-list", { timeout: 30_000 });
  }
  await view.waitFor(`label:打开会话 ${title}`, { timeout: 30_000 });
  await view.press(`label:打开会话 ${title}`);
  await view.waitFor("id:composer-input", { timeout: 30_000 });
  await view.wait(300);
}

test("WEB: 1280 workspace fill — content columns own the scrolling, no outer shell scroll", async () => {
  const view = await app(1280);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");

  expect(view.shows("id:native-shell-fill")).toBe(true);
  expect(view.shows("id:native-shell-scroll")).toBe(false);
  expect(view.shows("id:workspace-split")).toBe(true);
  expect(view.shows("id:work-navigation")).toBe(true);
  expect(view.shows("id:workspace-main")).toBe(true);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(view.shows("id:workspace-header")).toBe(false);
  expect(view.shows("id:sidebar-collapse-strip")).toBe(false);
  // Floating canvas (#602): one chrome layer, one 18 pt card, 12 pt inset.
  expect(view.shows("id:native-chrome")).toBe(true);
  expect(view.shows("id:native-canvas")).toBe(true);
  expect(view.shows("id:native-content")).toBe(true);
  const card = view.layout("id:native-canvas");
  expect(card).toBeDefined();
  expect(Math.round(card!.x)).toBe(204);
  expect(Math.round(card!.width)).toBe(1064);
  expect(view.viewStyle("id:native-canvas")?.cornerRadii).toEqual([18, 18, 18, 18]);
  // The route root is transparent under the card; the list column keeps its
  // token fill and the main column does not paint a second page background.
  expect(view.viewStyle("id:workspace-content")?.backgroundColor ?? null).toBe(null);
  expect(view.viewStyle("id:workspace-main")?.backgroundColor ?? null).toBe(null);
  expect(view.viewStyle("id:workspace-sidebar")?.backgroundColor ?? null).not.toBe(null);
  expect(view.viewStyle("id:native-toolbar")?.backgroundColor ?? null).toBe(null);
  // Each column owns a real scroll surface.
  expect(view.shows("id:work-navigation-scroll")).toBe(true);
  expect(view.shows("id:conversation-list")).toBe(true);
  const main = view.layout("id:workspace-main");
  expect(main).toBeDefined();
  expect(main!.width).toBeGreaterThan(0);
}, 120_000);

test("WEB: 768 columns fit the floating card (560 px page, 238 px list, 320 px main)", async () => {
  const view = await app(768);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");

  // NativeShell keeps its 192px primary rail at 768 and the floating card is
  // 560px wide (8 pt compact inset, x=200): the list column gives way to the
  // 320px main floor (238 = 560 - 320 - 2 separators) instead of spilling the
  // group past the card (the visual review P1; design §3.2).
  const card = view.layout("id:native-canvas");
  const fill = view.layout("id:native-shell-fill");
  const nav = view.layout("id:workspace-sidebar");
  const main = view.layout("id:workspace-main");
  expect(card).toBeDefined();
  expect(fill).toBeDefined();
  expect(nav).toBeDefined();
  expect(main).toBeDefined();
  expect(Math.round(card!.x)).toBe(200);
  expect(Math.round(card!.width)).toBe(560);
  expect(Math.round(fill!.x)).toBe(Math.round(card!.x));
  expect(Math.round(fill!.width)).toBe(Math.round(card!.width));
  expect(nav!.x).toBeGreaterThanOrEqual(fill!.x);
  expect(main!.x + main!.width).toBeLessThanOrEqual(fill!.x + fill!.width + 1);
  // 238 px list (rounded), 320 px main floor inside the 560 px card page.
  expect(Math.abs(nav!.width - 238)).toBeLessThanOrEqual(1);
  expect(main!.width).toBeGreaterThanOrEqual(320);
  expect(view.shows("id:workspace-sidebar")).toBe(true);
  expect(view.shows("id:workspace-split")).toBe(true);
  // 560 px card content < 1018 px gate: the right-pane toggle is not rendered
  // either (no pane, no toggle at the tablet width).
  expect(view.shows("id:workspace-header-side-pane")).toBe(false);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  // The list owns its scroll inside the card; no page-wide horizontal overflow.
  expect(view.shows("id:work-navigation-scroll")).toBe(true);
  const docWidth = view.layout("id:native-shell");
  expect(docWidth).toBeDefined();
  expect(docWidth!.width).toBeLessThanOrEqual(768);
}, 120_000);

test("WEB: floating card geometry at 1440/1280/1024/768/390 — inset, corners, overflow, column scrollers", async () => {
  const expected: Array<{ width: number; x: number; w: number; inset: number }> = [
    { width: 1440, x: 204, w: 1224, inset: 12 },
    { width: 1280, x: 204, w: 1064, inset: 12 },
    { width: 1024, x: 204, w: 808, inset: 12 },
    { width: 768, x: 200, w: 560, inset: 8 },
    { width: 390, x: 8, w: 374, inset: 8 },
  ];
  for (const { width, x, w, inset } of expected) {
    const view = await app(width);
    if (!(await browserTarget(view))) return;
    await openSession(view, "发布审批");
    const card = view.layout("id:native-canvas");
    expect({ width, card: !!card }).toEqual({ width, card: true });
    expect(Math.round(card!.x)).toBe(x);
    expect(Math.round(card!.width)).toBe(w);
    // Card top clears the 44 pt bar by the inset (desktop 12, compact 8).
    expect(Math.round(card!.y)).toBe(44 + inset);
    expect(view.viewStyle("id:native-canvas")?.cornerRadii).toEqual([18, 18, 18, 18]);
    expect(view.viewStyle("id:native-canvas")?.backgroundColor ?? null).not.toBe(null);
    expect(view.shows("id:native-shell-scroll")).toBe(false);
    expect(view.shows("id:native-content")).toBe(true);
    // No horizontal overflow of the page at any width.
    const shell = view.layout("id:native-shell");
    expect({ width, overflow: shell!.width > width + 1 }).toEqual({ width, overflow: false });
    // Inner columns keep their own scroll surfaces.
    expect(view.shows("id:conversation-list")).toBe(true);
    if (width >= 768) expect(view.shows("id:work-navigation-scroll")).toBe(true);
    // The route root stays transparent so the card face shows through.
    expect(view.viewStyle("id:workspace-content")?.backgroundColor ?? null).toBe(null);
    expect(view.viewStyle("id:conversation-panel")?.backgroundColor ?? null).toBe(null);
  }
}, 120_000);

test("WEB: 1280 pane clamps stored 300px to the 480px conversation floor; the card-content gate closes it at 1100", async () => {
  const view = await app(1280, { "keel:pane:extension-rail-width-px": "300" });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");

  // 1280 card content 1064 px: the 296 px list column, the 480 px reading
  // floor and 2 separators leave 286 px for the pane (1064 - 296 - 480 - 2),
  // so the stored 300 px clamps for display; the preference key is untouched.
  expect(view.shows("id:workspace-header-side-pane")).toBe(true);
  await view.press("id:workspace-header-side-pane");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(400);
  const pane = view.layout("id:workspace-side-pane");
  const main = view.layout("id:workspace-main");
  const viewport = view.layout("id:conversation-viewport");
  expect(pane).toBeDefined();
  expect(main).toBeDefined();
  expect(viewport).toBeDefined();
  expect(Math.abs(pane!.width - 286)).toBeLessThanOrEqual(2);
  expect(Math.abs(main!.width - 480)).toBeLessThanOrEqual(2);
  expect(Math.abs(viewport!.width - 480)).toBeLessThanOrEqual(2);
  expect(view.storage()["keel:pane:extension-rail-width-px"]).toBe("300");
  expect(view.storage()["keel:workspace-shell:side-pane-open"]).toBe("1");

  // At 1100 the card content is 884 px < 296 + 480 + 240 + 2 (1018): the
  // header toggle disappears and the 300ms content policy closes the pane
  // without touching the stored width.
  await view.setViewport(1100, 900);
  await view.wait(700);
  expect(view.shows("id:workspace-header-side-pane")).toBe(false);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(view.shows("id:session-status-pane")).toBe(false);
  expect(view.storage()["keel:pane:extension-rail-width-px"]).toBe("300");
  // The main column and its transcript stay mounted.
  expect(view.shows("id:workspace-main")).toBe(true);
  expect(view.shows("id:conversation-list")).toBe(true);
}, 120_000);

test("WEB: 1440 restores the stored 300px exactly; pane is one bounded inner scroller with its own sections", async () => {
  const view = await app(1440, {
    "keel:pane:extension-rail-width-px": "300",
    "keel:workspace-shell:side-pane-open": "1",
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(500);
  const pane = view.layout("id:workspace-side-pane");
  const main = view.layout("id:workspace-main");
  const viewport = view.layout("id:conversation-viewport");
  const card = view.layout("id:native-canvas");
  expect(pane).toBeDefined();
  expect(main).toBeDefined();
  expect(viewport).toBeDefined();
  expect(card).toBeDefined();
  // 1440 card content 1224 px has room for 296 + 480 + 300 + 2 = 1078 px.
  expect(Math.abs(pane!.width - 300)).toBeLessThanOrEqual(2);
  expect(Math.abs(main!.width - 626)).toBeLessThanOrEqual(2);
  expect(Math.abs(viewport!.width - 626)).toBeLessThanOrEqual(2);
  expect(pane!.x).toBeGreaterThanOrEqual(card!.x - 1);
  expect(pane!.x + pane!.width).toBeLessThanOrEqual(card!.x + card!.width + 1);
  expect(view.storage()["keel:pane:extension-rail-width-px"]).toBe("300");
  // The toggle reads the open state and closes back to the no-pane layout.
  expect(view.accessibility("id:workspace-header-side-pane")?.selected).toBe(true);

  // SessionStatusPane is a bounded column with its own sections and exactly
  // one inner scroll (no second outer shell scroll, no clipped pane body).
  type Node = { type: string; testID?: string | null; frame: { x: number; y: number; width: number; height: number }; hidden: boolean; clipped: boolean; children: Node[] };
  const tree = view.layoutTree() as unknown as Node[];
  const find = (nodes: Node[], testID: string): Node | null => {
    for (const node of nodes) {
      if (node.testID === testID) return node;
      const inner = find(node.children ?? [], testID);
      if (inner) return inner;
    }
    return null;
  };
  const scrollsIn = (node: Node, out: Node[] = []): Node[] => {
    if (node.type === "scroll") out.push(node);
    for (const child of node.children ?? []) scrollsIn(child, out);
    return out;
  };
  const statusPane = find(tree, "session-status-pane");
  expect(statusPane).toBeDefined();
  expect(statusPane!.clipped).toBe(false);
  expect(statusPane!.frame.width).toBeLessThanOrEqual(pane!.width + 2);
  expect(statusPane!.frame.height).toBeLessThanOrEqual(pane!.height + 2);
  expect(scrollsIn(statusPane!)).toHaveLength(1);
  expect(view.shows("id:native-shell-scroll")).toBe(false);
  expect(view.shows("id:deliverables-section")).toBe(true);
  expect(view.shows("id:session-status-state")).toBe(true);
  expect(view.shows("id:conversation-list")).toBe(true);
}, 120_000);

test("WEB: right-pane toggle follows the card-content gate (visible 1440/1280; hidden 1100/1025/1024/768) with no 1025 window-gate leak", async () => {
  const cases: Array<{ width: number; toggle: boolean }> = [
    { width: 1440, toggle: true },
    { width: 1280, toggle: true },
    { width: 1100, toggle: false },
    { width: 1025, toggle: false },
    { width: 1024, toggle: false },
    { width: 768, toggle: false },
  ];
  for (const { width, toggle } of cases) {
    const view = await app(width, {
      "keel:pane:extension-rail-width-px": "300",
      "keel:workspace-shell:side-pane-open": "1",
    });
    if (!(await browserTarget(view))) return;
    await openSession(view, "发布审批");
    await view.wait(400);
    expect(`${width}:toggle:${view.shows("id:workspace-header-side-pane")}`).toBe(`${width}:toggle:${toggle}`);
    // With the stored open intent, the pane shows exactly where the card gate
    // allows it (1440/1280) and never where the gate hides the toggle.
    expect(`${width}:pane:${view.shows("id:workspace-side-pane")}`).toBe(`${width}:pane:${toggle}`);
    expect(`${width}:status:${view.shows("id:session-status-pane")}`).toBe(`${width}:status:${toggle}`);
    const card = view.layout("id:native-canvas");
    expect(card).toBeDefined();
    const contentWidth = Math.round(card!.width);
    const gate = contentWidth >= 296 + 480 + 240 + 2;
    expect(`${width}:cardGate:${gate}`).toBe(`${width}:cardGate:${toggle}`);
    // The stored open intent is not rewritten by the gate.
    expect(view.storage()["keel:workspace-shell:side-pane-open"]).toBe("1");
  }
}, 180_000);

test("WEB: 1280 clamped right pane — Left/End/drag-left/double-click are no-ops at the 286 px clamp (stored 300 stays; conversation 480)", async () => {
  const view = await app(1280, {
    "keel:pane:extension-rail-width-px": "300",
    "keel:workspace-shell:side-pane-open": "1",
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(500);
  const paneWidth = () => Math.round(view.layout("id:workspace-side-pane")?.width ?? 0);
  const viewportWidth = () => Math.round(view.layout("id:conversation-viewport")?.width ?? 0);
  const stored = () => view.storage()["keel:pane:extension-rail-width-px"];
  expect(paneWidth()).toBe(286);
  expect(viewportWidth()).toBe(480);
  expect(stored()).toBe("300");

  // Keyboard steps that cannot move the clamped pane are no-ops: the pane
  // stays 286, the conversation stays 480 and the stored 300 is untouched.
  await view.press("id:pane-grip-1");
  await view.wait(150);
  for (const key of ["left", "end", "shift+left"]) {
    await view.keyboard.press(key);
    await view.wait(200);
    expect({ key, pane: paneWidth(), conv: viewportWidth(), stored: stored() }).toEqual({ key, pane: 286, conv: 480, stored: "300" });
  }

  // Pointer drag further left is clamped at the reading floor and stores
  // nothing; only a drag that can actually move the pane commits a width.
  await view.drag("role:adjustable[调整面板尺寸] >> nth=1", { x: -120 });
  await view.wait(500);
  expect(paneWidth()).toBe(286);
  expect(viewportWidth()).toBe(480);
  expect(stored()).toBe("300");

  // Double-click reset at the clamp is a no-op too: it must not overwrite the
  // stored 300 px preference with the display clamp.
  await view.press("id:pane-grip-1");
  await view.press("id:pane-grip-1");
  await view.wait(400);
  expect(paneWidth()).toBe(286);
  expect(viewportWidth()).toBe(480);
  expect(stored()).toBe("300");

  // A step that moves the pane commits again: Right narrows to 270 and stores
  // it, and End returns to the 286 clamp (stored 286, conversation 480).
  await view.keyboard.press("right");
  await view.wait(200);
  expect(paneWidth()).toBe(270);
  expect(stored()).toBe("270");
  await view.keyboard.press("home");
  await view.wait(200);
  expect(paneWidth()).toBe(240);
  expect(stored()).toBe("240");
  await view.keyboard.press("end");
  await view.wait(200);
  expect(paneWidth()).toBe(286);
  expect(viewportWidth()).toBe(480);
  expect(stored()).toBe("286");
}, 180_000);

test("WEB: 1440 right-pane grip — drag, keyboard steps, double-click reset, focus scope clears on close, floor clamp", async () => {
  const view = await app(1440, {
    "keel:pane:extension-rail-width-px": "300",
    "keel:workspace-shell:side-pane-open": "1",
  });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(500);
  const paneWidth = () => Math.round(view.layout("id:workspace-side-pane")?.width ?? 0);
  const viewportWidth = () => Math.round(view.layout("id:conversation-viewport")?.width ?? 0);
  const stored = () => view.storage()["keel:pane:extension-rail-width-px"];

  // The splitter is a named adjustable inside the card, after the list grip.
  const grip = view.accessibility("id:pane-grip-1");
  expect(grip?.role).toBe("adjustable");
  expect(grip?.label).toBe("调整右侧扩展栏宽度");
  const labels: string[] = [];
  const collect = (node: { role?: string | null; label?: string | null; children: any[] } | null) => {
    if (!node) return;
    if (node.role === "adjustable" && node.label) labels.push(node.label);
    for (const child of node.children ?? []) collect(child);
  };
  collect(view.accessibility());
  expect(labels.indexOf("调整二级导航宽度")).toBeLessThan(labels.indexOf("调整右侧扩展栏宽度"));
  expect(labels.indexOf("调整右侧扩展栏宽度")).toBeGreaterThanOrEqual(0);
  const card = view.layout("id:native-canvas");
  const gripBox = view.layout("id:pane-grip-1");
  expect(gripBox).toBeDefined();
  expect(gripBox!.x).toBeGreaterThanOrEqual(card!.x - 1);
  expect(gripBox!.x + gripBox!.width).toBeLessThanOrEqual(card!.x + card!.width + 1);

  // Keyboard: the right rail's arrows are inverted; Home/End go min/max,
  // clamped to the room that keeps the 480 px conversation floor (1440:
  // 1224 - 296 - 480 - 2 = 446).
  await view.press("id:pane-grip-1");
  await view.wait(150);
  await view.keyboard.press("left");
  await view.wait(200);
  expect(paneWidth()).toBe(316);
  expect(stored()).toBe("316");
  await view.keyboard.press("shift+left");
  await view.wait(200);
  expect(paneWidth()).toBe(380);
  await view.keyboard.press("alt+left");
  await view.wait(200);
  expect(paneWidth()).toBe(384);
  await view.keyboard.press("right");
  await view.wait(200);
  expect(paneWidth()).toBe(368);
  await view.keyboard.press("end");
  await view.wait(200);
  expect(paneWidth()).toBe(446);
  expect(stored()).toBe("446");
  expect(viewportWidth()).toBeGreaterThanOrEqual(478);
  await view.keyboard.press("home");
  await view.wait(200);
  expect(paneWidth()).toBe(240);
  expect(stored()).toBe("240");
  expect(viewportWidth()).toBeGreaterThanOrEqual(684);

  // Pointer drag past the room stops at the 480 floor (446 px pane).
  await view.drag("role:adjustable[调整面板尺寸] >> nth=1", { x: -400 });
  await view.wait(500);
  expect(paneWidth()).toBeLessThanOrEqual(448);
  expect(paneWidth()).toBeGreaterThanOrEqual(440);
  expect(viewportWidth()).toBeGreaterThanOrEqual(478);
  expect(Number(stored())).toBeLessThanOrEqual(448);

  // Double-click reset returns to the default share (45%, clamped by the
  // room): back to 446 px, persisted.
  await view.keyboard.press("home");
  await view.wait(200);
  expect(paneWidth()).toBe(240);
  await view.press("id:pane-grip-1");
  await view.press("id:pane-grip-1");
  await view.wait(400);
  expect(paneWidth()).toBe(446);
  expect(stored()).toBe("446");

  // Closing hides the grip and clears its keyboard scope: arrows after close
  // neither reopen the pane nor rewrite the stored width.
  await view.press("id:workspace-header-side-pane");
  await view.wait(400);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(view.shows("id:pane-grip-1")).toBe(false);
  expect(view.accessibility("id:workspace-header-side-pane")?.selected).toBe(false);
  const closedStored = stored();
  await view.keyboard.press("left");
  await view.wait(200);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(stored()).toBe(closedStored);
}, 180_000);

test("WEB: 390 workspace is one content column — list/chat switch with no split", async () => {
  const view = await app(390);
  if (!(await browserTarget(view))) return;
  if (!view.shows("id:session-list") && view.shows("id:work-mode-sessions")) {
    await view.press("id:work-mode-sessions");
    await view.waitFor("id:session-list", { timeout: 30_000 });
  }
  expect(view.shows("id:native-shell-fill")).toBe(true);
  expect(view.shows("id:native-shell-scroll")).toBe(false);
  expect(view.shows("id:workspace-split")).toBe(false);
  expect(view.shows("id:workspace-sidebar")).toBe(false);
  expect(view.shows("id:workspace-main")).toBe(true);

  await openSession(view, "发布审批");
  expect(view.shows("id:workspace-split")).toBe(false);
  expect(view.shows("id:workspace-header-side-pane")).toBe(false);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(view.shows("label:返回会话列表")).toBe(true);
  const card = view.layout("id:native-canvas");
  const main = view.layout("id:workspace-main");
  expect(card).toBeDefined();
  expect(main).toBeDefined();
  // The single content column aligns with the 374 px card content at x=8.
  expect(Math.round(card!.x)).toBe(8);
  expect(Math.round(card!.width)).toBe(374);
  expect(main!.x).toBeGreaterThanOrEqual(card!.x - 1);
  expect(main!.x + main!.width).toBeLessThanOrEqual(card!.x + card!.width + 1);
  expect(view.shows("id:native-mobile-nav")).toBe(true);
}, 120_000);

test("WEB: 1280 without session.read renders the designed permission face inside the main column", async () => {
  const view = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { fixture: true, fixtureNavigationDeniedPermissions: ["session.read", "project.read", "project.manage", "session.pin"] } },
  });
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:workspace-session-permission", { timeout: 30_000 });
  // The S2-C review P2: the desktop permission face must be the designed
  // kit Empty (icon, title, description, key and a retry action), not one
  // centered sentence.
  const face = view.layout("id:workspace-session-permission");
  const main = view.layout("id:workspace-main");
  const retry = view.layout("id:workspace-session-permission-retry");
  expect(face).toBeDefined();
  expect(main).toBeDefined();
  expect(retry).toBeDefined();
  expect(retry!.hidden).toBe(false);
  expect(retry!.clipped).toBe(false);
  expect(face!.x).toBeGreaterThanOrEqual(main!.x - 1);
  expect(face!.x + face!.width).toBeLessThanOrEqual(main!.x + main!.width + 1);
  expect(view.shows("id:workspace-session-permission >> text:暂无访问权限")).toBe(true);
  expect(view.shows("id:workspace-session-permission >> text:当前账号没有查看工作区的权限。请联系管理员在团队权限中授予「查看会话」，然后重试。")).toBe(true);
  expect(view.shows("id:workspace-session-permission >> text:session.read")).toBe(true);
  expect(view.shows("label:重试")).toBe(true);
}, 120_000);
