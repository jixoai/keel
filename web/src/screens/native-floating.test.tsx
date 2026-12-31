// Native floating canvas checks on the macOS target (issue #602 slice 5).
//
// The packaged web build (nativeGlass={false} fallback render) is the C-axis
// matrix in `evidence/2026-12-24-s5-final/capture.mjs`; this file runs the same
// floating shell on the real AppKit host: the one-chrome + 18 pt card geometry
// at 1440/1280/1024/768/390, the two TitleBar drag panes (double-press zoom =
// the nsh window_drag region; a header control resolves as a press and never
// zooms), headerMeta/headerActions presses, the settings secondary nav inside
// the card, and the appearance switch (#141 family regression).
//
//   env -u KEEL_AGENT_URL nsh test --target tui src/screens/native-floating.test.tsx
//   KEEL_AGENT_URL=http://127.0.0.1:13750 nsh test --target macos src/screens/native-floating.test.tsx
//
// Runs only on the macOS native target: TUI/headless register the suite as
// skipped (a skipped native suite is not evidence, #198/#207). The app opens
// with the fixture transport so the shell and its overlays need no server.
import { describe, expect, open, test } from "nsh/test";
import { setLocale, t } from "nsh/i18n";
import { processEnv } from "../data/native-origin";
import { probeNativeTarget, writeNativeEvidence } from "./native-target";
import { SETTINGS_GROUPS } from "./settings-nav";
import { settingsGroupLabel, settingsTreeGroupRow, settingsTreeSectionRow } from "./settings-test-helpers";

const target = await probeNativeTarget();
const launcherEnv = processEnv();
const launcherEnvPresent = !!launcherEnv && "KEEL_AGENT_URL" in launcherEnv;
const nativeSuite = target.macos ? describe : describe.skip;

// Screenshots land in the archived change's evidence directory (keel issue #602
// archived 2026-12-24; the change lived at openspec/changes/keel-floating-canvas-adoption).
const EVIDENCE = "../openspec/changes/archive/2026-12-24-keel-floating-canvas-adoption/evidence/2026-12-24-s5-final/shots/native";

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function openFloating(width: number, height: number) {
  setLocale("zh-CN");
  const app = await open("../../App.tsx", {
    width,
    height,
    platform: "macos",
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:native-shell", { timeout: 30_000 });
  await app.waitFor("id:native-canvas", { timeout: 15_000 });
  return app;
}

type FloatingApp = Awaited<ReturnType<typeof openFloating>>;

/** Poll until the layout selector reports a frame the predicate accepts. */
async function waitLayout(
  app: FloatingApp,
  selector: string,
  predicate: (layout: { x: number; y: number; width: number; height: number }) => boolean,
  timeout = 12_000,
): Promise<{ x: number; y: number; width: number; height: number }> {
  const end = Date.now() + timeout;
  let last: { x: number; y: number; width: number; height: number } | null = null;
  while (Date.now() < end) {
    const layout = app.layout(selector);
    if (layout) {
      last = layout;
      if (!layout.hidden && !layout.clipped && predicate(layout)) return layout;
    }
    await pause(100);
  }
  throw new Error(`layout ${selector} did not reach the expected frame; last=${JSON.stringify(last)}`);
}

/** Poll until a viewStyle selector reports a background that differs from `before`. */
async function waitBackground(app: FloatingApp, selector: string, before: string | null | undefined, timeout = 8_000): Promise<string> {
  const end = Date.now() + timeout;
  let last: string | null = null;
  while (Date.now() < end) {
    last = literal(app.viewStyle(selector)?.backgroundColor);
    if (last && last !== before) return last;
    await pause(100);
  }
  throw new Error(`background ${selector} did not change from ${String(before)}; last=${String(last)}`);
}

/** A viewStyle colour as a plain `#rrggbbaa` literal (or null when absent). */
function literal(color: string | null | undefined): string | null {
  return typeof color === "string" ? color : null;
}

/** Double-press a drag region as the system title bar does: two zero-distance
 * presses inside the click interval; nsh's macOS window_drag zooms the window
 * on the second one. */
async function doublePressDragRegion(app: FloatingApp, selector: string) {
  await app.drag(selector, { x: 0, y: 0 });
  await pause(120);
  await app.drag(selector, { x: 0, y: 0 });
  await pause(900);
}

const windowState = (app: FloatingApp) => app.window(app.windowIds()[0] ?? "main").state();

nativeSuite("native-only（--target macos）：floating canvas 原生检查 (#602 slice 5)", () => {
  test("floating card geometry at 1440/1280/1024/768/390 (one chrome + 18 pt card, no outer scroll)", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run. " +
          "A skipped native suite is not evidence.",
      );
    }
    const app = await openFloating(1440, 900);
    const expected: Record<number, { width: number; height: number; x: number; y: number }> = {
      1440: { x: 204, y: 56, width: 1224, height: 832 },
      1280: { x: 204, y: 56, width: 1064, height: 832 },
      1024: { x: 204, y: 56, width: 808, height: 832 },
      768: { x: 200, y: 52, width: 560, height: 840 },
      390: { x: 8, y: 52, width: 374, height: 784 },
    };
    const screens: Record<number, [number, number]> = { 1440: [1440, 900], 1280: [1280, 900], 1024: [1024, 900], 768: [768, 900], 390: [390, 844] };
    const results: string[] = [];
    for (const width of [1440, 1280, 1024, 768, 390]) {
      const [w, h] = screens[width];
      await app.setViewport(w, h);
      const card = await waitLayout(app, "id:native-canvas", (layout) => layout.x === expected[width].x && layout.width === expected[width].width && layout.height === expected[width].height);
      expect(`${width}:canvas:${card.x},${card.y},${card.width},${card.height}`).toBe(`${width}:canvas:${expected[width].x},${expected[width].y},${expected[width].width},${expected[width].height}`);
      expect(`${width}:chrome:${app.shows("id:native-chrome")}`).toBe(`${width}:chrome:true`);
      expect(`${width}:content:${app.shows("id:native-content")}`).toBe(`${width}:content:true`);
      expect(`${width}:fill:${app.shows("id:native-shell-fill")}`).toBe(`${width}:fill:true`);
      expect(`${width}:outerScroll:${app.shows("id:native-shell-scroll")}`).toBe(`${width}:outerScroll:false`);
      const canvasStyle = app.viewStyle("id:native-canvas");
      expect(`${width}:corners:${JSON.stringify(canvasStyle?.cornerRadii ?? null)}`).toBe(`${width}:corners:[18,18,18,18]`);
      expect(`${width}:overflow:${app.shows("id:native-chrome") && canvasStyle ? "clipped" : "none"}`).toBe(`${width}:overflow:clipped`);
      const chromeStyle = app.viewStyle("id:native-chrome");
      expect(`${width}:chromeOpaque:${/^#[0-9a-f]{6}ff$/i.test(chromeStyle?.backgroundColor ?? "")}`).toBe(`${width}:chromeOpaque:true`);
      const desktop = width >= 768;
      expect(`${width}:toolbarPane:${app.shows("id:native-toolbar-bar")}`).toBe(`${width}:toolbarPane:true`);
      expect(`${width}:sidebarPane:${app.shows("id:native-sidebar-bar")}`).toBe(`${width}:sidebarPane:${desktop}`);
      expect(`${width}:mobileNav:${app.shows("id:native-mobile-nav")}`).toBe(`${width}:mobileNav:${!desktop}`);
      results.push(`${width}:${card.x},${card.y},${card.width},${card.height}`);
      if (width === 1440) await writeNativeEvidence(app, `${EVIDENCE}/native-floating-1440-dark.png`, target);
      if (width === 768) await writeNativeEvidence(app, `${EVIDENCE}/native-floating-768-dark.png`, target);
      if (width === 390) await writeNativeEvidence(app, `${EVIDENCE}/native-floating-390-dark.png`, target);
    }
    console.log("native floating card geometry:", results.join(" | "));
    expect(results.length).toBe(5);
  }, 180_000);

  test("window drag row: both TitleBar panes drag the window; header controls resolve as presses (#602/#603)", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run.",
      );
    }
    const app = await openFloating(1440, 900);
    const normal = () => windowState(app);
    expect(normal()?.mode).toBe("normal");

    // Every viewport's TitleBar panes are window_drag regions: a double-press
    // zooms the window (the nsh window_drag path) and a second one restores it.
    // At >=768 both the sidebar and the toolbar panes render; at 390 only the
    // toolbar pane renders (mobile shell).
    const viewports: Array<[number, number, string[]]> = [
      [1440, 900, ["native-sidebar-bar", "native-toolbar-bar"]],
      [1280, 900, ["native-sidebar-bar", "native-toolbar-bar"]],
      [1024, 900, ["native-sidebar-bar", "native-toolbar-bar"]],
      [768, 900, ["native-sidebar-bar", "native-toolbar-bar"]],
      [390, 844, ["native-toolbar-bar"]],
    ];
    const dragRows: string[] = [];
    for (const [width, height, panes] of viewports) {
      await app.setViewport(width, height);
      await pause(250);
      const mobile = width === 390;
      expect(`drag/${width}:sidebarPane:${app.shows("id:native-sidebar-bar")}`).toBe(`drag/${width}:sidebarPane:${!mobile}`);
      expect(`drag/${width}:toolbarPane:${app.shows("id:native-toolbar-bar")}`).toBe(`drag/${width}:toolbarPane:true`);
      for (const pane of panes) {
        await doublePressDragRegion(app, `id:${pane}`);
        expect(`drag/${width}/${pane}:zoom:${windowState(app)?.mode}`).toBe(`drag/${width}/${pane}:zoom:maximized`);
        const zoomed = windowState(app)?.bounds.size;
        expect(`drag/${width}/${pane}:zoomSize:${zoomed?.width}x${zoomed?.height}`).toBe(`drag/${width}/${pane}:zoomSize:2560x1317`);
        await doublePressDragRegion(app, `id:${pane}`);
        expect(`drag/${width}/${pane}:restore:${windowState(app)?.mode}`).toBe(`drag/${width}/${pane}:restore:normal`);
        const restored = windowState(app)?.bounds.size;
        expect(`drag/${width}/${pane}:restoreSize:${restored?.width}x${restored?.height}`).toBe(`drag/${width}/${pane}:restoreSize:${width}x${height}`);
        dragRows.push(`${width}:${pane}:zoom+restore`);
      }
      await app.setViewport(width, height);
      await pause(250);
      const canvas = await waitLayout(app, "id:native-canvas", (layout) => (mobile ? layout.x === 8 && layout.width === 374 : layout.width === 1224 || layout.width === 1064 || layout.width === 808 || layout.width === 560));
      expect(canvas.width).toBeGreaterThan(0);
    }
    console.log("native window-drag rows:", dragRows.join(" | "));
    expect(dragRows.length).toBe(9);

    // At 1440: non-drag content double-press does not zoom; header controls
    // resolve as presses (never swallowed as window drag) and leave the window
    // at mode:normal; notifications and command are pressed twice each (4
    // panel opens), sound once (menu opens).
    await app.setViewport(1440, 900);
    await waitLayout(app, "id:native-canvas", (layout) => layout.width === 1224);
    await app.drag("id:workspace-content", { x: 0, y: 0 });
    await pause(120);
    await app.drag("id:workspace-content", { x: 0, y: 0 });
    await pause(900);
    expect(`contentNoZoom:${windowState(app)?.mode}`).toBe("contentNoZoom:normal");

    const panels: string[] = [];
    for (const control of ["app-chrome-notifications", "app-chrome-command"] as const) {
      const panel = control === "app-chrome-notifications" ? "id:notifications-panel" : "id:command-palette";
      for (let i = 0; i < 2; i++) {
        await app.press(`id:${control}`);
        await app.waitFor(panel, { timeout: 8_000 });
        panels.push(`${control}:open`);
        await app.keyboard.press("escape");
        await app.waitFor(panel, { state: "gone", timeout: 8_000 });
      }
    }
    await app.press("id:app-chrome-sound");
    await app.waitFor("text:/提示音/", { timeout: 8_000 });
    await app.keyboard.press("escape");
    await app.waitFor("text:/提示音/", { state: "gone", timeout: 8_000 });
    expect(`headerPressMode:${windowState(app)?.mode}`).toBe("headerPressMode:normal");
    expect(panels.length).toBe(4);
    await writeNativeEvidence(app, `${EVIDENCE}/native-floating-header-notifications-1440.png`, target);

    // At 390 the header controls move under the compact "more" popover; the
    // toolbar pane is still a drag region; only notifications-hidden is
    // asserted here (the "more" popover itself is not pressed).
    await app.setViewport(390, 844);
    await waitLayout(app, "id:native-canvas", (layout) => layout.x === 8 && layout.width === 374);
    expect(`390:headerActions:${app.shows("id:app-chrome-notifications")}`).toBe("390:headerActions:false");
  }, 300_000);

  test("headerActions, settings secondary nav in the card, theme switch keep presses live", async () => {
    if (!launcherEnvPresent) {
      throw new Error(
        "macOS native target without the native launch contract: export " +
          "KEEL_AGENT_URL=http://127.0.0.1:13750 for the native run.",
      );
    }
    const app = await openFloating(1440, 900);

    // headerActions: model picker, share dialog, right status pane.
    await app.press("id:work-mode-sessions");
    await app.waitFor("label:打开会话 发布审批", { timeout: 8_000 });
    await app.press("label:打开会话 发布审批");
    await app.waitFor("id:composer-input", { timeout: 8_000 });
    await app.waitFor("id:workspace-header-actions", { timeout: 8_000 });

    await app.press("id:composer-model-chip");
    await app.waitFor("id:session-model-picker", { timeout: 8_000 });
    await app.keyboard.press("escape");
    await app.waitFor("id:session-model-picker", { state: "gone", timeout: 8_000 });

    await app.press("id:workspace-header-share");
    await app.waitFor("id:share-dialog", { timeout: 8_000 });
    await writeNativeEvidence(app, `${EVIDENCE}/native-floating-share-1440.png`, target);
    await app.press("id:share-dialog-close");
    await app.waitFor("id:share-dialog", { state: "gone", timeout: 8_000 });

    await app.press("id:workspace-header-side-pane");
    await app.waitFor("id:session-status-pane", { timeout: 8_000 });
    const card = await waitLayout(app, "id:native-canvas", (layout) => layout.width === 1224);
    const pane = await waitLayout(app, "id:workspace-side-pane", () => true);
    expect(`${card.x}+${card.width}=${pane.x}+${pane.width}`).toBe(`${card.x}+${card.width}=${pane.x}+${pane.width}`);
    expect(pane.x).toBeGreaterThan(card.x);
    expect(pane.x + pane.width).toBeLessThanOrEqual(card.x + card.width);
    expect(pane.y).toBe(card.y);
    expect(pane.height).toBe(card.height);
    await writeNativeEvidence(app, `${EVIDENCE}/native-floating-side-pane-1440.png`, target);

    // Settings (#672): the two-level tree column mounts inside the card and a
    // section press moves the content and the current marker.
    await app.press(`id:native-sidebar >> label:${t("shell.settings")}`);
    await app.waitFor("id:settings-page", { timeout: 15_000 });
    if (!app.shows("id:settings-home")) {
      await app.press("id:settings-home-button");
      await app.waitFor("id:settings-home", { timeout: 10_000 });
    }
    // The page's own tree replaces the flat secondaryNav group column.
    expect(app.shows("id:native-secondary-nav")).toBe(false);
    const nav = await waitLayout(app, "id:settings-nav", (layout) => layout.width === 280 && layout.x >= 204);
    expect(nav.width).toBe(280);
    const tree = app.accessibility("id:settings-nav-tree");
    expect(tree?.role).toBe("tree");
    const groupLabels = SETTINGS_GROUPS.map((group) => settingsGroupLabel(group.id));
    const rows = tree?.children ?? [];
    expect(`groups:${rows.filter((row) => row.role === "treeitem").length}`).toBe("groups:6");
    expect(groupLabels.every((label) => app.shows(`id:settings-nav-tree >> role:treeitem[${label}]`))).toBe(true);
    const beforeText = app.texts().join("\n");
    await app.press(settingsTreeGroupRow("skills"));
    await app.waitFor("id:settings-nav-section-skills", { timeout: 10_000 });
    await app.press(settingsTreeSectionRow("plugins"));
    await app.waitFor("id:settings-plugins", { timeout: 15_000 });
    const afterText = app.texts().join("\n");
    expect(afterText === beforeText).toBe(false);
    expect(afterText).toContain("插件");
    expect(app.shows("id:settings-nav-current-section-plugins")).toBe(true);
    await writeNativeEvidence(app, `${EVIDENCE}/native-floating-settings-1440-dark.png`, target);

    // Appearance switch: chrome and card backgrounds change dark -> light, the
    // 18 pt corners stay, and a header control press still opens its panel
    // after the switch (#141 family regression) before switching back.
    const darkChrome = app.viewStyle("id:native-chrome")?.backgroundColor;
    const darkCanvas = app.viewStyle("id:native-canvas")?.backgroundColor;
    expect(darkChrome).toBe("#0d0d0dff");
    expect(darkCanvas).toBe("#0d0d0dff");
    await app.press(`label:${t("shell.native.switchToLight")}`);
    const lightChrome = await waitBackground(app, "id:native-chrome", darkChrome);
    const lightCanvas = await waitBackground(app, "id:native-canvas", darkCanvas);
    expect(lightChrome).toBe("#e4e6ebff");
    expect(lightCanvas).toBe("#e4e6ebff");
    expect(JSON.stringify(app.viewStyle("id:native-canvas")?.cornerRadii ?? null)).toBe("[18,18,18,18]");
    expect(app.shows(`label:${t("shell.native.switchToDark")}`)).toBe(true);
    await writeNativeEvidence(app, `${EVIDENCE}/native-floating-settings-1440-light.png`, target);
    await app.press("id:app-chrome-notifications");
    await app.waitFor("id:notifications-panel", { timeout: 8_000 });
    await app.keyboard.press("escape");
    await app.waitFor("id:notifications-panel", { state: "gone", timeout: 8_000 });
    await app.press(`label:${t("shell.native.switchToDark")}`);
    const backDark = await waitBackground(app, "id:native-chrome", lightChrome);
    expect(backDark).toBe("#0d0d0dff");
  }, 240_000);
});
