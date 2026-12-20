// L · Pane width policy — the app's column widths, without the container.
//
// Issue #147 (the UI track #161) introduced a `ResizablePane` container for the
// settings three columns. S2-B (#528) moved settings navigation into the pinned
// Solid Glass `NativeShell` secondary column and deleted that container; the
// pure width policy below still serves the workspace's `WorkspaceShell` and
// `Sidebar` (and `App.tsx`'s breakpoint read) until S2-C removes that shell.
// The file keeps its historical name so the surviving imports and tests do not
// churn in this slice; it no longer imports NSH, draws a panel or reads storage.
//
//   | item                    | value                                              |
//   |-------------------------|----------------------------------------------------|
//   | columns                 | leftNav · secondaryNav · extensionRail              |
//   | default width           | `paneWidth` roles (208 / 264 / 45% of the shell)    |
//   | clamp                   | `paneWidth` floor–ceiling, `paneMaxRatio`, and the  |
//   |                         | shell's main-column floor (320)                     |
//   | breakpoints             | 1280 · 1024 · 768 · 390                             |
//   | collapse rules          | rail <1024 · secondary <768 · left nav never         |
//
// Breakpoint policy: `paneStep` names the four widths and `paneVisible` is the
// one truth for "is this column a column here". The left navigation never
// collapses; below 768 the books shell keeps it as the phone's bottom bar, so
// the container at that width simply has no left pane. A hidden pane is not
// rendered at all: it takes no width and leaves no splitter.
import { paneMaxRatio, paneWidth } from "../tokens";
import { PANE_SEPARATOR_LAYOUT_PX, resizeHandleStepPx, type ResizeHandleCommand } from "./resizable";

/** The four viewport widths the shell defines its layout at. */
export const PANE_BREAKPOINT_WIDE_PX = 1280;
export const PANE_BREAKPOINT_DESKTOP_PX = 1024;
export const PANE_BREAKPOINT_TABLET_PX = 768;
export const PANE_BREAKPOINT_PHONE_PX = 390;

/** Which band a viewport is in: phone < 768 ≤ tablet < 1024 ≤ desktop < 1280 ≤ wide. */
export type PaneStep = "phone" | "tablet" | "desktop" | "wide";

/** The named band a viewport width falls in. The four breakpoints the shell
 * promises (1280 / 1024 / 768 / 390) are these constants; 390 is the phone
 * band's own reference width. */
export function paneStep(viewportWidthPx: number): PaneStep {
  if (viewportWidthPx >= PANE_BREAKPOINT_WIDE_PX) return "wide";
  if (viewportWidthPx >= PANE_BREAKPOINT_DESKTOP_PX) return "desktop";
  if (viewportWidthPx >= PANE_BREAKPOINT_TABLET_PX) return "tablet";
  return "phone";
}

/** The three columns the container places. */
export type PaneRole = "leftNav" | "secondaryNav" | "extensionRail";

/** The viewport width below which a column stops being a column: the rail at
 * 1024, the secondary navigation at 768, and the left navigation never. */
export function paneCollapseBelowPx(role: PaneRole): number {
  switch (role) {
    case "extensionRail":
      // Above 1024 only: at 1024 the three floors (168/264/320) plus the rail's
      // 240 and the splitters' own 1px do not fit the viewport.
      return PANE_BREAKPOINT_DESKTOP_PX + PANE_SEPARATOR_LAYOUT_PX;
    case "secondaryNav":
      return PANE_BREAKPOINT_TABLET_PX;
    case "leftNav":
      return 0;
  }
}

/** Whether the role is a column at this viewport (and the user did not
 * collapse it). */
export function paneVisible(
  role: PaneRole,
  viewportWidthPx: number,
  collapsed: boolean = false,
): boolean {
  if (collapsed) return false;
  return viewportWidthPx >= paneCollapseBelowPx(role);
}

/** The keyboard step of a command, resolved to the role's clamps: a step is a
 * delta, Home/End are the column's own floor/ceiling. */
export function stepPaneWidth(
  widthPx: number,
  command: ResizeHandleCommand,
  range: PaneRange,
): number {
  if (command === "min") return range.minWidthPx;
  if (command === "max") return range.maxWidthPx;
  const delta = resizeHandleStepPx(command) ?? 0;
  return widthPx + delta;
}

/** A column's token floor (its smallest width, whatever the shell). */
export function paneFloor(role: PaneRole): number {
  return role === "leftNav"
    ? paneWidth.leftNav.min
    : role === "secondaryNav"
      ? paneWidth.secondaryNav.min
      : paneWidth.extensionRail.min;
}

/** A column's opening width before any clamp: its role default, or the
 * extension rail's 45% share of the shell. */
export function tokenPaneWidth(role: PaneRole, shellWidthPx: number): number {
  if (role === "extensionRail") {
    return Math.round(
      Math.max(paneWidth.extensionRail.min, shellWidthPx * paneMaxRatio.extensionRailDefault),
    );
  }
  return role === "leftNav" ? paneWidth.leftNav.default : paneWidth.secondaryNav.default;
}

/** A column's resolved bounds: what the pane may be, here and now. */
export interface PaneRange {
  minWidthPx: number;
  maxWidthPx: number;
}

/** A column's token/ratio ceiling at this shell width (no room reserve). */
export function paneTokenMax(role: PaneRole, shellWidthPx: number): number {
  const roleWidth =
    role === "leftNav" ? paneWidth.leftNav : role === "secondaryNav" ? paneWidth.secondaryNav : paneWidth.extensionRail;
  const ratio =
    role === "secondaryNav" ? paneMaxRatio.secondaryNav : role === "extensionRail" ? paneMaxRatio.extensionRail : null;
  const ratioMaxPx = ratio !== null && shellWidthPx > 0 ? Math.round(shellWidthPx * ratio) : Number.POSITIVE_INFINITY;
  return Math.min(roleWidth.max, ratioMaxPx);
}

/**
 * A column's range at this shell width: its token floor/ceiling, its ratio
 * ceiling, and the room the other columns' current widths and the main
 * column's floor leave. `othersWidthPx` is the other visible columns'
 * intended widths (their token/ratio ceilings applied, not the resolved
 * sizes), so a range never depends on another pane's resolved range and the
 * layout cannot oscillate. Pure, so the clamps are checkable without a window.
 */
export function paneRange(
  role: PaneRole,
  shellWidthPx: number,
  othersWidthPx: number,
  mainMinWidthPx: number,
  /**
   * The layout width the splitters themselves take (`PANE_SEPARATOR_LAYOUT_PX`
   * per boundary). NSH lays a 1px band per boundary and overlays the rest of
   * its hit area, so a pane's room must leave it: without this the last pane
   * overflows the viewport by one pixel per boundary.
   */
  separatorsPx: number = 0,
): PaneRange {
  const roleWidth =
    role === "leftNav" ? paneWidth.leftNav : role === "secondaryNav" ? paneWidth.secondaryNav : paneWidth.extensionRail;
  const roomPx =
    shellWidthPx > 0
      ? shellWidthPx - mainMinWidthPx - othersWidthPx - separatorsPx
      : Number.POSITIVE_INFINITY;
  const maxWidthPx = Math.min(paneTokenMax(role, shellWidthPx), roomPx);
  // A shell too small for the floor still gets the floor: NSH shares the
  // shortage between the panels; a negative range would make the column
  // collapse instead of narrowing.
  return {
    minWidthPx: roleWidth.min,
    maxWidthPx: Math.max(roleWidth.min, Math.round(maxWidthPx)),
  };
}

/** Clamp a width into a column's resolved range. */
export function clampPaneWidth(widthPx: number, range: PaneRange): number {
  return Math.round(Math.max(range.minWidthPx, Math.min(widthPx, range.maxWidthPx)));
}

/** A column's opening width (and its reset target). The extension rail opens
 * at its share of the shell (45%), clamped to its range; the navigation
 * columns open at their token default. */
export function defaultPaneWidth(role: PaneRole, shellWidthPx: number, range: PaneRange): number {
  return clampPaneWidth(tokenPaneWidth(role, shellWidthPx), range);
}

/** One storage key per column. `Storage` is the device's own store (the web's
 * localStorage): per user/device, and independent of capabilities. */
export const PANE_WIDTH_STORAGE_KEYS: Readonly<Record<PaneRole, string>> = {
  leftNav: "keel:pane:left-nav-width-px",
  secondaryNav: "keel:pane:secondary-nav-width-px",
  extensionRail: "keel:pane:extension-rail-width-px",
};

/** What screen readers say for each column's splitter. */
export const PANE_HANDLE_LABELS: Readonly<Record<PaneRole, string>> = {
  leftNav: "调整左侧导航宽度",
  secondaryNav: "调整二级导航宽度",
  extensionRail: "调整右侧扩展栏宽度",
};
