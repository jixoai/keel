// Headless pixel geometry for the #760 top header layout fix.
//
// The TUI lays out terminal cells (a 32px row), so title width and action
// grouping are only meaningful on a pixel-reporting target. These cases run
// headless and report as skipped on the terminal grid instead of passing
// vacuously.
//
// Before #760 (base 983849172) every geometry assertion below fails:
// `app-chrome-location` rendered a second `工作台 › <title>` breadcrumb, the
// long-title session title collapsed to 140px at 1280 and to 0px (`…`) at 768,
// and the sound/notification/command actions lived in a loose headerMeta row
// instead of the sg `toolbarActions` capsule.
//
//   cd web && nsh test src/screens/header-layout.test.tsx
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openMoreSheet } from "./shell-test-helpers";

setLocale("zh-CN");
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const LONG_TITLE = "协作实验·第 1 环（开发）。【任务】写一个函数 collatz_steps(n)：返回把 n 变成 1 需要多少步。";

async function openLongSession(width: number, height: number) {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { fixture: true, longTitles: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 90_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-row-demo-long-1", { timeout: 90_000 });
  await app.press("id:session-row-demo-long-1");
  await app.waitFor("id:conversation-viewport", { timeout: 90_000 });
  return app;
}

pixelTest("HEADLESS: 1280 header keeps one title with room and puts global actions in the sg toolbar capsule", async () => {
  const app = await openLongSession(1280, 800);
  const toolbar = app.layout("id:native-toolbar");
  const title = app.layout("id:native-shell-title");
  const actions = app.layout("id:app-chrome-actions");
  const headerActions = app.layout("id:workspace-header-actions");
  expect(toolbar).toBeDefined();
  expect(title).toBeDefined();
  expect(actions).toBeDefined();
  expect(headerActions).toBeDefined();

  // One title only: the old second breadcrumb is gone. Base: location
  // rendered `工作台 › <title>` and the toolbar title was cut to ~140px.
  expect(app.shows("id:app-chrome-location")).toBe(false);
  expect(app.texts().join("\n")).not.toContain("工作台 ›");
  expect(title!.width).toBeGreaterThanOrEqual(400);
  expect(title!.clipped).toBe(false);
  expect(app.texts()).toContain(LONG_TITLE);
  // sg-v2.14.1 (PR #217, sg#214) top-bar brand: the brand lives in the main
  // toolbar row on every mode — expanded `full` included — never in the
  // sidebar TitleBar pane or the sidebar body, and a wide desktop centres the
  // title in the middle region (`native-title-region`).
  const region = app.layout("id:native-title-region");
  expect(region).toBeDefined();
  expect(Math.abs(title!.x + title!.width / 2 - (region!.x + region!.width / 2))).toBeLessThanOrEqual(2);
  expect(app.shows("id:native-toolbar >> id:native-toolbar-brand")).toBe(true);
  expect(app.shows("id:native-sidebar-bar >> id:native-sidebar-brand")).toBe(false);
  expect(app.shows("id:native-sidebar >> id:native-sidebar-brand")).toBe(false);
  expect(app.shows("id:native-sidebar-header >> id:native-brand-mark")).toBe(false);
  // brandMode="logo" (Owner 2027-01-01): the top-bar brand draws the mark
  // only — no `Keel` brand-name text inside the header regions.
  expect(app.shows("id:native-toolbar-brand >> text:Keel")).toBe(false);
  expect(app.shows("id:native-sidebar-bar >> text:Keel")).toBe(false);

  // The non-critical global actions sit in the sg toolbar action capsule and
  // the minimal critical actions follow them, each group to the right of the
  // title without overlap.
  expect(app.shows("id:native-toolbar >> id:app-chrome-actions")).toBe(true);
  expect(app.shows("id:app-chrome-sound")).toBe(true);
  expect(app.shows("id:app-chrome-notifications")).toBe(true);
  expect(app.shows("id:app-chrome-command")).toBe(true);
  // Desktop headerMeta is empty without the breadcrumb and global actions:
  // it draws no empty box in the toolbar.
  expect(app.shows("id:books-top")).toBe(false);
  expect(actions!.x).toBeGreaterThanOrEqual(title!.x + title!.width - 1);
  expect(actions!.x + actions!.width).toBeLessThanOrEqual(headerActions!.x + 1);
  expect(headerActions!.x + headerActions!.width).toBeLessThanOrEqual(1280 + 1);
  expect(actions!.y).toBeGreaterThanOrEqual(toolbar!.y - 1);
  expect(actions!.y + actions!.height).toBeLessThanOrEqual(toolbar!.y + toolbar!.height + 1);
}, 180_000);

pixelTest("HEADLESS: 768 header keeps a readable long title beside the grouped actions", async () => {
  const app = await openLongSession(768, 800);
  const title = app.layout("id:native-shell-title");
  const actions = app.layout("id:app-chrome-actions");
  const headerActions = app.layout("id:workspace-header-actions");
  expect(title).toBeDefined();
  expect(actions).toBeDefined();
  expect(headerActions).toBeDefined();

  expect(app.shows("id:app-chrome-location")).toBe(false);
  // Base: title width was 0 (`…`) while the breadcrumb took 188px.
  expect(title!.width).toBeGreaterThanOrEqual(150);
  expect(title!.clipped).toBe(false);
  // sg-v2.14.1: the compact bar keeps the brand mark in the toolbar (the
  // sidebar TitleBar pane carries no brand), with no `Keel` name text.
  expect(app.shows("id:native-toolbar >> id:native-toolbar-brand")).toBe(true);
  expect(app.shows("id:native-toolbar-brand >> text:Keel")).toBe(false);
  expect(app.shows("id:native-sidebar-bar >> id:native-sidebar-brand")).toBe(false);
  expect(app.shows("id:native-sidebar-bar >> text:Keel")).toBe(false);
  expect(app.shows("id:native-toolbar >> id:app-chrome-actions")).toBe(true);
  expect(actions!.x).toBeGreaterThanOrEqual(title!.x + title!.width - 1);
  expect(actions!.x + actions!.width).toBeLessThanOrEqual(headerActions!.x + 1);
  expect(headerActions!.x + headerActions!.width).toBeLessThanOrEqual(768 + 1);
}, 180_000);

pixelTest("HEADLESS: 390 header hides the capsule, keeps the minimal actions and the More sheet home", async () => {
  const app = await openLongSession(390, 844);
  const toolbar = app.layout("id:native-toolbar");
  const title = app.layout("id:native-shell-title");
  const headerActions = app.layout("id:workspace-header-actions");
  expect(toolbar).toBeDefined();
  expect(title).toBeDefined();
  expect(headerActions).toBeDefined();
  // sg hides toolbarActions and headerMeta on its phone toolbar; the same
  // global actions remain reachable in the More sheet.
  expect(app.layout("id:app-chrome-actions")).toBeNull();
  expect(app.shows("id:app-chrome-location")).toBe(false);
  expect(app.shows("id:books-top")).toBe(false);
  expect(title!.width).toBeGreaterThanOrEqual(80);
  // sg-v2.14.1 phone layout carries the brand mark in the toolbar; brandMode
  // "logo" draws the mark only. Note: at 390 the compact bar shrinks even
  // brandMode="full" to the mark, so the no-`Keel`-text assertion here is not
  // brandMode-sensitive; the mutations that catch a dropped brandMode="logo"
  // are the 1280/768 `text:Keel` assertions above and `windows-nav`'s 1280 one.
  expect(app.shows("id:native-toolbar-brand")).toBe(true);
  expect(app.shows("id:native-toolbar-brand >> text:Keel")).toBe(false);
  expect(headerActions!.x + headerActions!.width).toBeLessThanOrEqual(390 + 1);
  expect(toolbar!.x).toBeGreaterThanOrEqual(0);
  expect(toolbar!.x + toolbar!.width).toBeLessThanOrEqual(390 + 1);
  await openMoreSheet(app);
  expect(app.shows("id:native-more-panel >> id:app-chrome-sound")).toBe(true);
  expect(app.shows("id:native-more-panel >> id:app-chrome-notifications")).toBe(true);
  expect(app.shows("id:native-more-panel >> id:app-chrome-command")).toBe(true);
}, 180_000);

pixelTest("HEADLESS: settings route renders no desktop breadcrumb", async () => {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 800,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 90_000 });
  await app.press("id:native-sidebar >> label:设置");
  await app.waitFor("id:settings-page", { timeout: 60_000 });
  expect(app.shows("id:app-chrome-location")).toBe(false);
  expect(app.shows("id:native-toolbar >> id:app-chrome-actions")).toBe(true);
  expect(app.shows("id:books-top")).toBe(false);
  const title = app.layout("id:native-shell-title");
  expect(title).toBeDefined();
  expect(title!.width).toBeGreaterThan(0);
}, 120_000);
