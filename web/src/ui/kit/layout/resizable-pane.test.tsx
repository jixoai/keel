// The three-column container's behavior (issue #147):
//   · the pure policy — breakpoints, collapse rules, clamps, keyboard steps;
//   · the mounted container — drag, persistence, restore and the four
//     breakpoints at the four named widths.
//
// Keyboard focus and double-click reset are proven by the browser evidence
// (`scripts/pane-resize-evidence.mjs`): NSH's terminal/headless hosts do not
// lay out the drawn splitter band, so a focused band is a pointer-host fact.
import { expect, open, test, type AccessibilityNode } from "nsh/test";
import {
  clampPaneWidth,
  defaultPaneWidth,
  PANE_BREAKPOINT_DESKTOP_PX,
  PANE_BREAKPOINT_PHONE_PX,
  PANE_BREAKPOINT_TABLET_PX,
  PANE_BREAKPOINT_WIDE_PX,
  PANE_WIDTH_STORAGE_KEYS,
  paneCollapseBelowPx,
  paneRange,
  paneStep,
  paneVisible,
  stepPaneWidth,
} from "./resizable-pane";
import { RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX, RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX, RESIZE_HANDLE_KEYBOARD_STEP_PX } from "./resizable";

test("policy: the four breakpoints are named", () => {
  expect(PANE_BREAKPOINT_PHONE_PX).toBe(390);
  expect(PANE_BREAKPOINT_TABLET_PX).toBe(768);
  expect(PANE_BREAKPOINT_DESKTOP_PX).toBe(1024);
  expect(PANE_BREAKPOINT_WIDE_PX).toBe(1280);
  expect(paneStep(390)).toBe("phone");
  expect(paneStep(767)).toBe("phone");
  expect(paneStep(768)).toBe("tablet");
  expect(paneStep(1023)).toBe("tablet");
  expect(paneStep(1024)).toBe("desktop");
  expect(paneStep(1279)).toBe("desktop");
  expect(paneStep(1280)).toBe("wide");
});

test("policy: collapse rules — rail <1024, secondary <768, left nav never", () => {
  // The rail is a column above 1024 (at 1024 the floors plus the splitters'
  // own 1px do not fit).
  expect(paneCollapseBelowPx("extensionRail")).toBe(PANE_BREAKPOINT_DESKTOP_PX + 1);
  expect(paneVisible("extensionRail", 1024)).toBe(false);
  expect(paneVisible("extensionRail", 1025)).toBe(true);
  // The secondary navigation is a column from 768 up.
  expect(paneCollapseBelowPx("secondaryNav")).toBe(PANE_BREAKPOINT_TABLET_PX);
  expect(paneVisible("secondaryNav", 767)).toBe(false);
  expect(paneVisible("secondaryNav", 768)).toBe(true);
  // The left navigation never collapses on its own.
  expect(paneCollapseBelowPx("leftNav")).toBe(0);
  expect(paneVisible("leftNav", 390)).toBe(true);
  // A user collapse wins at every width.
  expect(paneVisible("secondaryNav", 1440, true)).toBe(false);
});

test("policy: clamps come from the pane roles, not literals", () => {
  // 1280: [left 208][secondary 264][main 320][rail 45% = 576 → room 1280-320-208-264 = 488]
  const rail = paneRange("extensionRail", 1280, 208 + 264, 320);
  expect(rail.minWidthPx).toBe(240);
  expect(rail.maxWidthPx).toBe(488);
  // The rail's ratio ceiling (65%) and point ceiling (560) both apply.
  expect(paneRange("extensionRail", 4000, 0, 320).maxWidthPx).toBe(560);
  // The secondary navigation never passes half the shell or its own 400px.
  expect(paneRange("secondaryNav", 1280, 208 + 0, 320).maxWidthPx).toBe(400);
  expect(paneRange("secondaryNav", 600, 0, 320).minWidthPx).toBe(264);
  // A shell too small for the floor still reports the floor (NSH shares the
  // shortage; the clamp never turns a column into a negative range).
  expect(paneRange("leftNav", 200, 264, 320).maxWidthPx).toBe(168);
  expect(clampPaneWidth(10, { minWidthPx: 168, maxWidthPx: 320 })).toBe(168);
  expect(clampPaneWidth(900, { minWidthPx: 168, maxWidthPx: 320 })).toBe(320);
  expect(clampPaneWidth(240, { minWidthPx: 168, maxWidthPx: 320 })).toBe(240);
});

test("policy: the extension rail opens at its share, the navigation at its role default", () => {
  expect(defaultPaneWidth("leftNav", 1280, paneRange("leftNav", 1280, 264 + 0, 320))).toBe(208);
  expect(defaultPaneWidth("secondaryNav", 1280, paneRange("secondaryNav", 1280, 208 + 0, 320))).toBe(264);
  // 45% of 1280 = 576, clamped to the room the other columns leave (488).
  expect(defaultPaneWidth("extensionRail", 1280, paneRange("extensionRail", 1280, 208 + 264, 320))).toBe(488);
  // 45% of 1024 = 461, but the room is 1024-320-208-264 = 232 → the 240 floor wins.
  expect(defaultPaneWidth("extensionRail", 1024, paneRange("extensionRail", 1024, 208 + 264, 320))).toBe(240);
});

test("policy: keyboard steps — 16px, 64px coarse, 4px fine, min/max", () => {
  expect(RESIZE_HANDLE_KEYBOARD_STEP_PX).toBe(16);
  expect(RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX).toBe(64);
  expect(RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX).toBe(4);
  const range = { minWidthPx: 168, maxWidthPx: 320 };
  expect(stepPaneWidth(200, "increase", range)).toBe(216);
  expect(stepPaneWidth(200, "decrease", range)).toBe(184);
  expect(stepPaneWidth(200, "increaseCoarse", range)).toBe(264);
  expect(stepPaneWidth(200, "decreaseCoarse", range)).toBe(136);
  expect(stepPaneWidth(200, "increaseFine", range)).toBe(204);
  expect(stepPaneWidth(200, "min", range)).toBe(168);
  expect(stepPaneWidth(200, "max", range)).toBe(320);
});

/** Every accessible name in the tree, so a test can assert a column's
 * splitter is named. */
const collectNames = (node: AccessibilityNode | null): string[] => {
  if (!node) return [];
  return [node.name, ...node.children.flatMap((child) => collectNames(child))];
};

const openAt = (width: number, storage?: Record<string, string>) =>
  open("./resizable-pane.fixture.tsx", { width, height: 700, platform: "macos", storage });

test("container: the three columns are visible above 1024 and each splitter names its column", async () => {
  const app = await openAt(1440);
  expect(app.shows("id:fixture-left")).toBe(true);
  expect(app.shows("id:fixture-secondary")).toBe(true);
  expect(app.shows("id:fixture-rail")).toBe(true);
  expect(app.layout("id:fixture-left")?.width).toBe(208);
  expect(app.layout("id:fixture-secondary")?.width).toBe(264);
  // 45% of 1440 is 648, over the rail's 560 ceiling.
  expect(app.layout("id:fixture-rail")?.width).toBe(560);
  // Three splitters, each naming the column it resizes (the accessible name is
  // on the drawn band inside the native handle; the native band's own name is
  // the generic one).
  const names = collectNames(app.accessibility(null));
  for (const label of ["调整左侧导航宽度", "调整二级导航宽度", "调整右侧扩展栏宽度"]) {
    expect(names).toContain(label);
  }
});

test("container: the rail is a column above 1024 only; 768 keeps the secondary navigation, 767 collapses it", async () => {
  const desktop = await openAt(1025);
  expect(desktop.shows("id:fixture-rail")).toBe(true);
  expect(desktop.shows("id:fixture-secondary")).toBe(true);
  expect(desktop.shows("id:fixture-left")).toBe(true);
  // 1025 is the rail's narrowest column: the conversation keeps its 320px
  // floor and the rail takes its 240px minimum.
  expect(desktop.layout("id:fixture-rail")?.width).toBe(240);

  const belowDesktop = await openAt(1024);
  expect(belowDesktop.shows("id:fixture-rail")).toBe(false);

  const tablet = await openAt(768);
  expect(tablet.shows("id:fixture-secondary")).toBe(true);
  expect(tablet.shows("id:fixture-rail")).toBe(false);
  // 768 is exactly the tablet band: the secondary navigation keeps its 264
  // and the conversation keeps its 320 floor. The terminal lays its native
  // handle out in the flow (8px per boundary, not the kit's 1px band), so the
  // left navigation narrows to 768 − 320 − 264 − 2×8 = 168, its floor.
  expect(tablet.layout("id:fixture-left")?.width).toBe(168);
  expect(tablet.layout("id:fixture-secondary")?.width).toBe(264);
  // The conversation's 320px floor is what the extra separator room protects.
  expect(tablet.layout("id:fixture-main-content")?.width).toBe(320);

  const phone = await openAt(390);
  expect(phone.shows("id:fixture-secondary")).toBe(false);
  expect(phone.shows("id:fixture-rail")).toBe(false);
  // The left navigation stays a column (the books shell draws its phone form
  // around it); it never collapses to nothing.
  expect(phone.shows("id:fixture-left")).toBe(true);
  expect(phone.shows("id:fixture-main-content")).toBe(true);
});

test("container: a drag commits the width and persists it", async () => {
  const app = await open("./resizable-pane-drag.fixture.tsx", {
    width: 1280,
    height: 700,
    platform: "macos",
  });
  const before = app.layout("id:drag-left")?.width ?? 0;
  const mainBefore = app.layout("id:drag-main-content")?.width ?? 0;
  expect(before).toBe(208);
  await app.drag("label:调整面板尺寸（拖动）", { x: 40 });
  await app.wait(50);
  const after = app.layout("id:drag-left")?.width ?? 0;
  expect(after).toBe(before + 40);
  // The conversation column is what gives way.
  expect(app.layout("id:drag-main-content")?.width).toBe(mainBefore - 40);
  // The drag end wrote the reader's width to the device store.
  expect(app.storage()[PANE_WIDTH_STORAGE_KEYS.leftNav]).toBe(String(after));
  // … and it is what a reload restores.
  const reloaded = await open("./resizable-pane-drag.fixture.tsx", {
    width: 1280,
    height: 700,
    platform: "macos",
    storage: app.storage(),
  });
  expect(reloaded.layout("id:drag-left")?.width).toBe(after);
});

test("container: a stored width is restored before the first drag, and clamped", async () => {
  const stored = await openAt(1280, { [PANE_WIDTH_STORAGE_KEYS.leftNav]: "260" });
  // The commit/restore is 260 (the readout); the terminal lays panels on its
  // 8px cell grid, so the drawn box snaps down to 256 while the stored value
  // stays 260.
  expect(stored.texts()).toContain("260|264|412");
  expect(stored.layout("id:fixture-left")?.width).toBe(256);

  // Out of range: the role ceiling (320) wins over the stored value.
  const tooWide = await openAt(1280, { [PANE_WIDTH_STORAGE_KEYS.leftNav]: "999" });
  expect(tooWide.layout("id:fixture-left")?.width).toBe(320);

  // A stored width below the floor is raised to the floor.
  const tooNarrow = await openAt(1280, { [PANE_WIDTH_STORAGE_KEYS.leftNav]: "10" });
  expect(tooNarrow.layout("id:fixture-left")?.width).toBe(168);
});

test("container: a constrained breakpoint squeeze leaves storage unchanged", async () => {
  // The TUI target rejects `app.setViewport` (the terminal size is fixed by
  // `open`), so the squeeze is the fixed constrained viewport: a stored 320 is
  // clamped to 168 at 768, but the clamped value must not be written back.
  // The drag test above is the positive branch (a reader drag does write).
  const wide = await openAt(1280);
  expect(wide.storage()).toEqual({});

  const squeezed = await openAt(768, { [PANE_WIDTH_STORAGE_KEYS.leftNav]: "320" });
  expect(squeezed.texts()).toContain("168|264|0");
  expect(squeezed.storage()[PANE_WIDTH_STORAGE_KEYS.leftNav]).toBe("320");

  // Crossing into the tablet band also opens no key for a default column.
  const tablet = await openAt(768);
  expect(tablet.storage()).toEqual({});
});
