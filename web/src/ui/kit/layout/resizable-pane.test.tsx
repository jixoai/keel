// The pane width policy (issue #147): breakpoints, clamps, keyboard steps and
// the workspace content auto-collapse. S2-B (#528) deleted the `ResizablePane`
// settings container; S2-C deleted the old workspace shell/sidebar and the same
// pure policy now serves `screens/workspace-columns.tsx`. Mounted drag/width
// evidence lives in `workspace-s2c.web.test.tsx` and the slice evidence.
import { expect, test } from "nsh/test";
import {
  autoCollapseDecision,
  clampPaneWidth,
  CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX,
  defaultPaneWidth,
  PANE_BREAKPOINT_DESKTOP_PX,
  PANE_BREAKPOINT_PHONE_PX,
  PANE_BREAKPOINT_TABLET_PX,
  PANE_BREAKPOINT_WIDE_PX,
  paneCollapseBelowPx,
  paneRange,
  paneStep,
  paneVisible,
  sidePaneFitWidthPx,
  sidePaneFitsWidth,
  sidePaneRangeWithinConversationFloor,
  stepPaneWidth,
  WORKSPACE_SHELL_HEADER_HEIGHT_PX,
  WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX,
  WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX,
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
  expect(defaultPaneWidth("secondaryNav", 1280, paneRange("secondaryNav", 1280, 208 + 0, 320))).toBe(296);
  // 45% of 1280 = 576, clamped to the room the other columns leave (456).
  expect(defaultPaneWidth("extensionRail", 1280, paneRange("extensionRail", 1280, 208 + 296, 320))).toBe(456);
  // 45% of 1024 = 461, but the room is 1024-320-208-296 = 200 → the 240 floor wins.
  expect(defaultPaneWidth("extensionRail", 1024, paneRange("extensionRail", 1024, 208 + 296, 320))).toBe(240);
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

test("policy: the workspace content auto-collapse closes only the right pane below 480", () => {
  expect(CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX).toBe(480);
  expect(autoCollapseDecision({ conversationWidthPx: 479, sidePaneOpen: true, singleColumn: false })).toEqual({ closeSidePane: true });
  expect(autoCollapseDecision({ conversationWidthPx: 480, sidePaneOpen: true, singleColumn: false })).toEqual({ closeSidePane: false });
  expect(autoCollapseDecision({ conversationWidthPx: 320, sidePaneOpen: false, singleColumn: false })).toEqual({ closeSidePane: false });
  // A single-column page has no right pane to close.
  expect(autoCollapseDecision({ conversationWidthPx: 320, sidePaneOpen: true, singleColumn: true })).toEqual({ closeSidePane: false });
  // The content metrics kept from the deleted shell are named and stable.
  expect(WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX).toBe(767);
  expect(WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX).toBe(320);
  expect(WORKSPACE_SHELL_HEADER_HEIGHT_PX).toBe(52);
});

test("policy: the card-content right-pane gate keeps the 480 px reading floor (1018 at 296 list; 986 at 264 floor)", () => {
  // #602 slice 3: the gate is the floating card's measured content width, not
  // the window width. 296 (default list) + 480 (reading floor) + 240 (pane
  // floor) + 2 separators = 1018 px; 264 (list floor) narrows it to 986 px.
  expect(sidePaneFitWidthPx(296)).toBe(1018);
  expect(sidePaneFitWidthPx(264)).toBe(986);
  expect(sidePaneFitWidthPx(0)).toBe(1018);
  // Measured card content widths (1440/1280/1100/1025/1024): 1224/1064/884/809/808.
  expect(sidePaneFitsWidth(1224, 296)).toBe(true);
  expect(sidePaneFitsWidth(1064, 296)).toBe(true);
  expect(sidePaneFitsWidth(884, 296)).toBe(false);
  expect(sidePaneFitsWidth(809, 296)).toBe(false);
  expect(sidePaneFitsWidth(808, 296)).toBe(false);
  // A wider list column raises the gate; a narrower one lowers it.
  expect(sidePaneFitsWidth(1017, 296)).toBe(false);
  expect(sidePaneFitsWidth(1018, 296)).toBe(true);
  expect(sidePaneFitsWidth(986, 264)).toBe(true);
  expect(sidePaneFitsWidth(985, 264)).toBe(false);
  // An unmeasured page (0) is not a fit.
  expect(sidePaneFitsWidth(0, 296)).toBe(false);
});

test("policy: the right pane clamps into the room left by the 480 px conversation floor", () => {
  // 1280 card 1064: 1064 - 296 - 480 - 2 = 286 (stored 300 clamps for display).
  const at1280 = sidePaneRangeWithinConversationFloor(1064, 296);
  expect(at1280.minWidthPx).toBe(240);
  expect(at1280.maxWidthPx).toBe(286);
  // 1440 card 1224: 1224 - 296 - 480 - 2 = 446 -> stored 300 restores exactly.
  const at1440 = sidePaneRangeWithinConversationFloor(1224, 296);
  expect(at1440.maxWidthPx).toBe(446);
  // 1100 card 884: 884 - 296 - 480 - 2 = 106 < the 240 floor: the range never
  // turns negative and the card-content gate hides the pane there.
  const at1100 = sidePaneRangeWithinConversationFloor(884, 296);
  expect(at1100.minWidthPx).toBe(240);
  expect(at1100.maxWidthPx).toBe(240);
  expect(sidePaneFitsWidth(884, 296)).toBe(false);
});
