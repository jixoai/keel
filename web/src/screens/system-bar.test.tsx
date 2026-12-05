// The hidden title bar's system-bar contract: issue #8, macOS acceptance
// W1–W6. The pure metrics are tested directly; the real SystemBar is opened
// headless with a fake `nsh/desktop`, because the engine has no native window
// to report a title bar area.
import { expect, open, test } from "nsh/test";
import { space } from "../ui/kit";
import {
  NO_TITLE_BAR,
  systemBarInsets,
  windowControlsAvailableFor,
  type SystemBarArea,
} from "./system-bar-metrics";

const MAC_HIDDEN: SystemBarArea = { height: 48, left: 78, right: 0 };
const WINDOWS_HIDDEN: SystemBarArea = { height: 48, left: 0, right: 138 };
const FULL_SCREEN: SystemBarArea = { height: 48, left: 0, right: 0 };

const desktop = (area: SystemBarArea, mobile = false) =>
  systemBarInsets(area, {
    desktop: true,
    base: mobile ? space.sm : space.lg,
    gap: space.sm,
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

const bar = (
  area: SystemBarArea,
  options: { desktop?: boolean; window?: boolean; width?: number } = {},
) =>
  open("./system-bar.harness.tsx", {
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

test("system-bar: macOS hidden bar pads the traffic lights and draws no buttons", async () => {
  const app = await bar(MAC_HIDDEN);
  const root = app.layout("id:keel-system-bar");
  expect(root).not.toBeNull();
  expect(root!.y).toBe(0);
  expect(root!.height).toBe(48);
  expect(root!.x).toBe(0);
  expect(root!.width).toBe(1200);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);

  const brand = app.layout("id:system-bar-brand");
  expect(brand).not.toBeNull();
  expect(brand!.x).toBe(78 + space.sm);
  // The drag region is the TitleBar row around the brand and the slot.
  expect(app.shows("id:books-top")).toBe(true);
});

test("system-bar: Windows hidden bar reserves the caption area on the right", async () => {
  const app = await bar(WINDOWS_HIDDEN);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
  const actions = app.layout("id:system-bar-actions");
  expect(actions).not.toBeNull();
  expect(actions!.x + actions!.width).toBeLessThanOrEqual(1200 - (138 + space.sm));
});

test("system-bar: the system title bar has no app controls and keeps the gutters", async () => {
  const app = await bar(NO_TITLE_BAR);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
  expect(app.layout("id:system-bar-actions")!.x + app.layout("id:system-bar-actions")!.width).toBeLessThanOrEqual(1200 - space.lg);
});

test("system-bar: web and terminal hosts draw no controls even with a desktop module", async () => {
  const app = await bar(MAC_HIDDEN, { desktop: false });
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
});

test("system-bar: a browser host keeps the kit gutters and no buttons", async () => {
  const app = await open("./system-bar.harness.tsx", {
    width: 1200,
    height: 400,
    platform: "web",
  });
  expect(app.shows("id:keel-system-bar")).toBe(true);
  expect(app.shows("id:system-bar-window-controls")).toBe(false);
  expect(app.layout("id:system-bar-brand")!.x).toBe(space.lg);
  expect(app.layout("id:system-bar-actions")!.x + app.layout("id:system-bar-actions")!.width).toBeLessThanOrEqual(1200 - space.lg);
});

test("system-bar: the full-screen branch draws the three host controls", async () => {
  const app = await bar(FULL_SCREEN);
  expect(app.shows("id:system-bar-window-controls")).toBe(true);
  expect(app.shows("id:system-bar-window-minimize")).toBe(true);
  expect(app.shows("id:system-bar-window-maximize")).toBe(true);
  expect(app.shows("id:system-bar-window-close")).toBe(true);
});
