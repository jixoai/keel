// S2-A #528: the shell boundaries and fill scroll ownership on the terminal
// host. The harness mounts the real App around a settled store so `/kit` and
// the unauthenticated AuthGate faces are observed without the boot probe.
import { setLocale } from "nsh/i18n";
import { expect, open, test } from "nsh/test";
import { mobileItem, moreButton, morePanelItem, openMoreSheet, openPrimaryNav, openSettings } from "./shell-test-helpers";

setLocale("zh-CN");

const openScenario = (scenario: string, width = 1440) =>
  open("./app-shell-s2a.harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });

const shellSelectors = [
  "id:native-shell",
  "id:native-sidebar",
  "id:native-toolbar",
  "id:native-mobile-nav",
  "id:native-more-panel",
  "id:books-top",
];

test("TUI: /kit 直接渲染 KitGallery，不被 NativeShell 包裹，并保留返回工作台的出口", async () => {
  const app = await openScenario("kit");
  await app.waitFor("text:Keel UI Kit Gallery");
  for (const selector of shellSelectors) {
    expect(`${selector}:${app.shows(selector)}`).toBe(`${selector}:false`);
  }
  expect(app.shows("id:kit-exit")).toBe(true);
  await app.press("id:kit-exit");
  await app.waitFor("id:native-shell");
  await app.waitFor("id:native-shell-fill");
});

test("TUI: 未登录 AuthGate 在 NativeShell 之外（Web 登录面，390/1280）", async () => {
  for (const width of [390, 1280]) {
    const app = await openScenario("auth", width);
    await app.waitFor("id:login-gate");
    expect(app.shows("id:login-username")).toBe(true);
    for (const selector of shellSelectors) {
      expect(`${width}:${selector}:${app.shows(selector)}`).toBe(`${width}:${selector}:false`);
    }
    expect(app.texts().join("\n")).not.toContain("插件面板");
  }
});

test("TUI: 未登录本机管理员门在 NativeShell 之外，不渲染登录表单", async () => {
  const app = await openScenario("native-gate", 390);
  await app.waitFor("id:native-admin-gate");
  expect(app.shows("id:login-username")).toBe(false);
  // The gate is outside NativeShell and keeps its own stock nsh/base TitleBar
  // drag strip (the window's own title bar is hidden on native hosts). A TUI
  // view tree cannot promise the native title-bar area, so the drag surface is
  // pinned by capture.mjs's static audit; this test pins the shell boundary.
  for (const selector of shellSelectors) {
    expect(`${selector}:${app.shows(selector)}`).toBe(`${selector}:false`);
  }
});

test("TUI: 390 受限权限 2/3 项时 More 仍在，headerMeta 与设置可达", async () => {
  for (const scenario of ["limited-2", "limited-3"]) {
    const app = await openScenario(scenario, 390);
    await app.waitFor("id:native-mobile-nav");
    // Both states keep More: the phone toolbar hides headerMeta, so More is
    // its only phone home.
    expect(`${scenario}:more:${app.shows(moreButton())}`).toBe(`${scenario}:more:true`);
    expect(`${scenario}:workspace:${app.shows(mobileItem("workspace"))}`).toBe(`${scenario}:workspace:true`);
    expect(`${scenario}:board:${app.shows(mobileItem("board"))}`).toBe(`${scenario}:board:false`);

    await openMoreSheet(app);
    expect(`${scenario}:top-band:${app.shows("id:books-top")}`).toBe(`${scenario}:top-band:true`);
    expect(`${scenario}:notifications:${app.shows("id:app-chrome-notifications")}`).toBe(`${scenario}:notifications:true`);
    expect(`${scenario}:sound:${app.shows("id:app-chrome-sound")}`).toBe(`${scenario}:sound:true`);
    expect(`${scenario}:command:${app.shows("id:app-chrome-command")}`).toBe(`${scenario}:command:true`);

    // Settings lives in More; the helper must not assume a fixed third tab.
    await app.press(morePanelItem("settings"));
    await app.waitFor("id:settings-page");
  }
});

test("TUI: forceMobile 只在单列开启——768 为桌面侧栏，390 才是手机底栏", async () => {
  const pad = await open("../../App.tsx", {
    width: 768,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await pad.waitFor("id:native-shell");
  expect(pad.shows("id:native-sidebar")).toBe(true);
  expect(pad.shows("id:native-mobile-nav")).toBe(false);

  const phone = await open("../../App.tsx", {
    width: 390,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await phone.waitFor("id:native-mobile-nav");
  expect(phone.shows("id:native-sidebar")).toBe(false);
});

test("TUI: 不透明窗口的平台壳显式 nativeGlass=false，macOS 侧栏走 token 填充而非空透明", async () => {
  // The product window is opaque (`nsh.json` has no `transparent`), so the
  // nativeGlass default would leave the macOS/Windows/iOS sidebar with only
  // the OS window background (no token fill). INTEGRATION §5: the consumer
  // opts into the fallback explicitly; the fallback paints `sidebarFill()`
  // (`color-mix(foreground 6%, transparent)` in dark) on the sidebar panel.
  const app = await open("../../App.tsx", {
    width: 1440,
    platform: "macos",
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  await app.waitFor("id:native-sidebar");
  const sidebar = app.viewStyle("id:native-sidebar");
  expect(sidebar?.backgroundColor ?? null).not.toBe(null);
  // The shell root keeps the opaque token background in the fallback branch.
  const root = app.viewStyle("id:native-shell");
  expect(root?.backgroundColor ?? null).not.toBe(null);
});

test("TUI: 包裹路由都使用 contentMode=fill，无外层 scroll", async () => {
  const app = await open("../../App.tsx", {
    width: 1440,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  const expectFill = () => {
    expect(app.shows("id:native-shell-fill")).toBe(true);
    expect(app.shows("id:native-shell-scroll")).toBe(false);
  };
  expectFill();
  await openPrimaryNav(app, "board");
  await app.waitFor("id:board-page");
  expectFill();
  await openPrimaryNav(app, "teams");
  await app.waitFor("id:teams-head");
  expectFill();
  await openSettings(app);
  await app.waitFor("id:settings-page");
  expectFill();
  await openPrimaryNav(app, "workspace");
  await app.waitFor("id:native-shell-fill");
  expectFill();
});

test("TUI: 草稿/员工详情替换上一个会话的 shell 标题与位置上下文", async () => {
  const app = await open("../../App.tsx", {
    width: 1440,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批");
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:composer-input");
  expect(app.shows("role:header[发布审批]")).toBe(true);

  // The employee detail owns the main column: the previous session's title,
  // subtitle and desktop location must not remain beside it.
  await app.press("id:work-mode-bots");
  await app.waitFor("label:展开或收起员工 客服一号 的会话");
  await app.press("label:展开或收起员工 客服一号 的会话");
  await app.press("label:查看员工详情");
  await app.waitFor("id:bot-page");
  expect(app.shows("role:header[客服一号]")).toBe(true);
  // S2-C P2: the shell title owns the Bot name; the detail's own header must
  // not draw a second copy of it.
  expect(app.shows("id:bot-page-header >> text:客服一号")).toBe(false);
  expect(app.shows("role:header[发布审批]")).toBe(false);
  expect(app.shows("id:app-chrome-location")).toBe(false);
  expect(app.shows("id:workspace-header-actions")).toBe(false);

  // The draft face does the same (and names the draft, not the old session).
  await app.press("id:bot-collapse");
  await app.waitFor("label:为 客服一号 新建会话（草稿）");
  await app.press("label:为 客服一号 新建会话（草稿）");
  await app.waitFor("id:work-draft-page");
  expect(app.shows("role:header[新对话 · 客服一号]")).toBe(true);
  expect(app.shows("role:header[发布审批]")).toBe(false);
  expect(app.shows("id:app-chrome-location")).toBe(false);
}, 60_000);

test("TUI: active session exposes NativeShell headerActions and the 1280 three-column workspace", async () => {
  const app = await open("../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell");
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批");
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:composer-input");

  // The private headerActions slot carries the critical controls; the
  // desktop-only location adds context beyond the title.
  expect(app.shows("id:workspace-header-actions")).toBe(true);
  expect(app.shows("id:session-model-chip")).toBe(true);
  expect(app.shows("id:workspace-header-share")).toBe(true);
  expect(app.shows("id:workspace-header-side-pane")).toBe(true);
  expect(app.shows("id:app-chrome-location")).toBe(true);
  expect(app.texts().join("\n")).toContain("工作台 › 发布审批");
  expect(app.shows("id:native-sidebar")).toBe(true);
  expect(app.shows("id:work-navigation")).toBe(true);
  expect(app.shows("id:workspace-main")).toBe(true);
  expect(app.shows("id:workspace-side-pane")).toBe(false);

  // The >1024 toggle opens the right status pane; the main column stays.
  await app.press("id:workspace-header-side-pane");
  await app.waitFor("id:session-status-pane");
  expect(app.shows("id:workspace-side-pane")).toBe(true);
  expect(app.shows("id:workspace-main")).toBe(true);
  expect(app.shows("id:session-model-chip")).toBe(false);
}, 60_000);

test("TUI: 390 active session keeps model/share/back in the shell and no side-pane toggle", async () => {
  const app = await open("../../App.tsx", {
    width: 390,
    height: 844,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-mobile-nav");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批");
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:composer-input");

  expect(app.shows("id:workspace-header-actions")).toBe(true);
  expect(app.shows("id:session-model-chip")).toBe(true);
  expect(app.shows("id:workspace-header-share")).toBe(true);
  expect(app.shows("id:workspace-header-side-pane")).toBe(false);
  expect(app.shows("id:workspace-header-back")).toBe(true);
  expect(app.shows("id:app-chrome-location")).toBe(false);
  expect(app.shows("id:workspace-side-pane")).toBe(false);
}, 60_000);
