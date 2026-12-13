// The hidden title bar's system-bar contract: issue #8, macOS acceptance
// W1–W6. The pure metrics are tested directly; the real SystemBar is opened
// headless with a fake `nsh/desktop`, because the engine has no native window
// to report a title bar area.
import { expect, open, test } from "nsh/test";
import { space } from "../ui/kit";
import { systemBarConnectionNotice } from "./system-bar";
import {
  NO_TITLE_BAR,
  systemBarInsets,
  windowControlsAvailableFor,
  type SystemBarArea,
} from "./system-bar-metrics";

const MAC_HIDDEN: SystemBarArea = { height: 52, left: 78, right: 0 };
const WINDOWS_HIDDEN: SystemBarArea = { height: 52, left: 0, right: 138 };
const FULL_SCREEN: SystemBarArea = { height: 52, left: 0, right: 0 };

const desktop = (area: SystemBarArea, mobile = false) =>
  systemBarInsets(area, {
    desktop: true,
    base: mobile ? space.sm : space.lg,
    gap: space.sm,
  });

test("system-bar connection notice only appears for a live workspace session that is not open", () => {
  expect(systemBarConnectionNotice("workspace", true, "open")).toBeNull();
  expect(systemBarConnectionNotice("workspace", false, "closed")).toBeNull();
  expect(systemBarConnectionNotice("settings", true, "closed")).toBeNull();
  expect(systemBarConnectionNotice("workspace", true, "closed")).toEqual({
    label: "连接已断开",
    variant: "destructive",
    icon: "wifi-off",
  });
  expect(systemBarConnectionNotice("workspace", true, "reconnecting")?.label).toBe("正在重连");
  expect(systemBarConnectionNotice("workspace", true, "connecting")?.label).toBe("连接中");
});

test("system-bar metrics: inset each reserved side and never fake controls", () => {
  // macOS keeps the traffic lights on the left: the brand clears 78 + gap.
  expect(desktop(MAC_HIDDEN)).toEqual({ left: 78 + space.sm, right: space.lg });
  expect(windowControlsAvailableFor(MAC_HIDDEN, true)).toBe(false);

  // Windows keeps the caption buttons on the right: the actions clear 138 + gap.
  expect(desktop(WINDOWS_HIDDEN)).toEqual({ left: space.lg, right: 138 + space.sm });
  expect(windowControlsAvailableFor(WINDOWS_HIDDEN, true)).toBe(false);

  // Full screen with no system controls is the one branch where the app draws.
  expect(desktop(FULL_SCREEN)).toEqual({ left: space.lg, right: space.lg });
  expect(windowControlsAvailableFor(FULL_SCREEN, true)).toBe(true);

  // The system title bar, the web and a terminal reserve nothing and expose no
  // drawing area: kit gutters and no buttons.
  expect(desktop(NO_TITLE_BAR)).toEqual({ left: space.lg, right: space.lg });
  expect(windowControlsAvailableFor(NO_TITLE_BAR, true)).toBe(false);
  expect(windowControlsAvailableFor(MAC_HIDDEN, false)).toBe(false);
  expect(
    systemBarInsets(MAC_HIDDEN, { desktop: false, base: space.sm, gap: space.sm }),
  ).toEqual({ left: space.sm, right: space.sm });
});

type OpenedBar = Awaited<ReturnType<typeof open>>;
type BarResult = OpenedBar | { unsupported: string };

/** The bar with `nsh/desktop` stand-ins. `modules` is a headless-only `open`
 * option: a target run refuses it with `ERR_NSH_TEST_UNSUPPORTED`. The bar's
 * TUI chrome is covered by `system-bar.tui.test.tsx`; here the TUI run asserts
 * that documented refusal instead of pretending to test a native title bar. */
const bar = async (
  area: SystemBarArea,
  options: { desktop?: boolean; window?: boolean; width?: number } = {},
): Promise<BarResult> => {
  try {
    return await open("./system-bar.harness.tsx", {
      width: options.width ?? 1200,
      height: 400,
      platform: "macos",
      modules: {
        "nsh/desktop": {
          isAvailable: options.desktop ?? true,
          // A function export faked with a value answers each call with it,
          // synchronously (a function fake would answer a promise instead).
          titleBar: area,
          currentWindow: options.window === false ? null : {},
        },
      },
    });
  } catch (error) {
    const code = String((error as { code?: unknown } | null)?.code ?? "");
    if (code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return { unsupported: code };
  }
};

const unsupported = (result: BarResult): result is { unsupported: string } =>
  "unsupported" in result;

/** Whether this run accepts `open`'s headless-only `modules` stand-ins. */
const modulesSupported = async (): Promise<boolean> => {
  try {
    await open("./system-bar.harness.tsx", {
      width: 100,
      height: 100,
      modules: { "nsh/desktop": { isAvailable: false, titleBar: { height: 0, left: 0, right: 0 } } },
    });
    return true;
  } catch (error) {
    const code = String((error as { code?: unknown } | null)?.code ?? "");
    if (code !== "ERR_NSH_TEST_UNSUPPORTED") throw error;
    return false;
  }
};

test("system-bar: macOS hidden bar pads the traffic lights and draws no buttons", async () => {
  const app = await bar(MAC_HIDDEN);
  if (unsupported(app)) {
    expect(app.unsupported).toBe("ERR_NSH_TEST_UNSUPPORTED");
    return;
  }
  const root = app.layout("id:keel-system-bar");
  expect(root).not.toBeNull();
  expect(root!.y).toBe(0);
  expect(root!.height).toBe(52);
  expect(root!.x).toBe(0);
  expect(root!.width).toBe(1200);
  expect(app.shows("id:system-bar-breadcrumb")).toBe(true);
  expect(app.texts()).toContain("工作台");
  expect(app.shows("id:system-bar-window-controls")).toBe(false);

  const brand = app.layout("id:system-bar-brand");
  expect(brand).not.toBeNull();
  expect(brand!.x).toBe(78 + space.sm);
  // The drag region is the TitleBar row around the brand and the slot.
  expect(app.shows("id:books-top")).toBe(true);
});

test("system-bar: Windows hidden bar reserves the caption area on the right", async () => {
  const app = await bar(WINDOWS_HIDDEN);
  if (unsupported(app)) {
    expect(app.unsupported).toBe("ERR_NSH_TEST_UNSUPPORTED");
    return;
  }
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
  const actions = app.layout("id:system-bar-actions");
  expect(actions).not.toBeNull();
  expect(actions!.x + actions!.width).toBeLessThanOrEqual(1200 - (138 + space.sm));
});

test("system-bar: the system title bar has no app controls and keeps the gutters", async () => {
  const app = await bar(NO_TITLE_BAR);
  if (unsupported(app)) {
    expect(app.unsupported).toBe("ERR_NSH_TEST_UNSUPPORTED");
    return;
  }
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
  expect(app.layout("id:system-bar-actions")!.x + app.layout("id:system-bar-actions")!.width).toBeLessThanOrEqual(1200 - space.lg);
});

test("system-bar: web and terminal hosts draw no controls even with a desktop module", async () => {
  const app = await bar(MAC_HIDDEN, { desktop: false });
  if (unsupported(app)) {
    expect(app.unsupported).toBe("ERR_NSH_TEST_UNSUPPORTED");
    return;
  }
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
});

test("system-bar: a browser host keeps the kit gutters and no buttons", async () => {
  // Headless: the bar's own 12px gutter. A terminal run adds `TitleBar`'s own
  // 4px, so the gutter is 16 (the same bar, a different host).
  const headless = await modulesSupported();
  const app = await open("./system-bar.harness.tsx", {
    width: 1200,
    height: 400,
    platform: "web",
  });
  expect(app.shows("id:keel-system-bar")).toBe(true);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(headless ? space.lg : space.xl);
  expect(app.layout("id:system-bar-actions")!.x + app.layout("id:system-bar-actions")!.width).toBeLessThanOrEqual(1200 - space.lg);
});

test("system-bar: the full-screen branch draws the three host controls", async () => {
  const app = await bar(FULL_SCREEN);
  if (unsupported(app)) {
    expect(app.unsupported).toBe("ERR_NSH_TEST_UNSUPPORTED");
    return;
  }
  expect(app.shows("id:system-bar-window-controls")).toBe(true);
  expect(app.shows("id:system-bar-window-minimize")).toBe(true);
  expect(app.shows("id:system-bar-window-maximize")).toBe(true);
  expect(app.shows("id:system-bar-window-close")).toBe(true);
});
