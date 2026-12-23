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
  // Each column owns a real scroll surface.
  expect(view.shows("id:work-navigation-scroll")).toBe(true);
  expect(view.shows("id:conversation-list")).toBe(true);
  const main = view.layout("id:workspace-main");
  expect(main).toBeDefined();
  expect(main!.width).toBeGreaterThan(0);
}, 120_000);

test("WEB: 768 columns fit the fill page inside NativeShell's primary rail", async () => {
  const view = await app(768);
  if (!(await browserTarget(view))) return;
  await openSession(view, "发布审批");

  // NativeShell keeps its 192px primary rail at 768, so the content page is
  // 576px: the list column must give way to the 320px main floor instead of
  // spilling the group past the fill (the visual review P1).
  const fill = view.layout("id:native-shell-fill");
  const nav = view.layout("id:workspace-sidebar");
  const main = view.layout("id:workspace-main");
  expect(fill).toBeDefined();
  expect(nav).toBeDefined();
  expect(main).toBeDefined();
  expect(nav!.x).toBeGreaterThanOrEqual(fill!.x);
  expect(main!.x + main!.width).toBeLessThanOrEqual(fill!.x + fill!.width + 1);
  expect(view.shows("id:workspace-sidebar")).toBe(true);
  expect(view.shows("id:workspace-split")).toBe(true);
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
  const main = view.layout("id:workspace-main");
  expect(main).toBeDefined();
  expect(main!.x + main!.width).toBeLessThanOrEqual(391);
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
