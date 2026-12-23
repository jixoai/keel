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

test("WEB: right status pane restores its stored width and the content policy closes it below 480px", async () => {
  const view = await app(1280, { "keel:pane:extension-rail-width-px": "300" });
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");

  await view.press("id:workspace-header-side-pane");
  await view.waitFor("id:session-status-pane", { timeout: 30_000 });
  await view.wait(400);
  const pane = view.layout("id:workspace-side-pane");
  expect(pane).toBeDefined();
  // The stored 300px is restored (within layout rounding), not the 45% default.
  expect(Math.abs(pane!.width - 300)).toBeLessThanOrEqual(2);

  // At 1100 the pane still fits (>1024) but the conversation falls below 480:
  // the 300ms content policy closes the pane without touching the stored choice.
  await view.setViewport(1100, 900);
  await view.wait(700);
  expect(view.shows("id:workspace-side-pane")).toBe(false);
  expect(view.shows("id:session-status-pane")).toBe(false);
  // The main column and its transcript stay mounted.
  expect(view.shows("id:workspace-main")).toBe(true);
  expect(view.shows("id:conversation-list")).toBe(true);
}, 120_000);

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
