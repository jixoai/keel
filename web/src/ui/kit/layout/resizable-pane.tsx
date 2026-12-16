// L · ResizablePane — the app's three columns over one container.
//
// Issue #147 (the UI track #161): the left navigation (the chapter rail), the
// secondary navigation (the session list) and the right extension rail (the
// status pane) are one container with one behavior each:
//
//   | item                    | value                                              |
//   |-------------------------|----------------------------------------------------|
//   | columns                 | leftNav · secondaryNav · main · extensionRail       |
//   | default width           | `paneWidth` roles (208 / 264 / 45% of the shell)    |
//   | clamp                   | `paneWidth` floor–ceiling, `paneMaxRatio`, and the  |
//   |                         | shell's main-column floor (320)                     |
//   | keyboard (focused band) | ←/→ 16px · ⇧ 64px · ⌥ 4px · Home/End = min/max      |
//   | double click/tap        | reset to the default width (and persist it)         |
//   | persistence             | one device-storage key per column (capability-      |
//   |                         | neutral: no `can()`, no server read)                |
//   | breakpoints             | 1280 · 1024 · 768 · 390                             |
//   | collapse rules          | rail <1024 · secondary <768 · left nav never         |
//   | drag                    | NSH's native group moves it in the core, frame by   |
//   |                         | frame; the band animates opacity/transform only,    |
//   |                         | through `useMotion()`                               |
//
// The conversation between the panes is the `main` slot: it is a
// `ResizablePanel` with the shell's 320px floor, and no pane handle ever has
// it as a target. A screen puts a conversation component in it unchanged —
// this file never reaches into it.
//
// Breakpoint policy: `paneStep` names the four widths and `paneVisible` is the
// one truth for "is this column a column here". The left navigation never
// collapses; below 768 the books shell keeps it as the phone's bottom bar, so
// the container at that width simply has no left pane. A hidden pane is not
// rendered at all: it takes no width and leaves no splitter.
//
// Platform notes:
//   · terminal: NSH draws the boundary itself and does not lay out the drawn
//     band's content, so the splitter is reached through the native handle's
//     own accessible name (the `handleLabel` of the column) rather than by a
//     focusable 4px view; presses and double taps on the drawn band are a
//     pointer-host affordance (the terminal has no pointer).
//   · web/desktop: full fidelity — hover, focus, the resize cursor, keyboard
//     stepping, double-click reset, `aria-valuenow` on the range role.
import type { JSX, Signal, StyleProp, ViewStyle } from "nsh";
import { effect, platform, signal, Storage, View, windowSize } from "nsh";
import { paneMaxRatio, paneWidth } from "../tokens";
import { ResizablePanel, ResizablePanelGroup } from "./resizable";
import {
  handleDragJustEnded,
  PANE_SEPARATOR_LAYOUT_PX,
  paneSeparatorLayoutPx,
  ResizableFocusedHandle,
  ResizeHandleKeyBindings,
  ResizePaneGrip,
  resizeHandleStepPx,
  type ResizeHandleCommand,
  type ResizeHandleValue,
} from "./resizable";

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

/** A column of the container. */
export interface ResizablePaneColumn {
  children?: JSX.Element;
  testID?: string;
  /** Collapsed by its owner (the shell's flag): it is not a column and takes
   * no width. */
  collapsed?: boolean;
  /** The width it settled on (restored, dragged, stepped, reset). */
  onWidthChange?: (widthPx: number) => void;
  /** No drag and no keyboard: a fixed column (still clamped). */
  fixed?: boolean;
  /** Its own style, over the panel's. */
  style?: StyleProp<ViewStyle>;
}

export interface ResizablePaneProps {
  /** The left navigation (the chapter rail). */
  leftNav?: ResizablePaneColumn;
  /** The second column (the session list / the settings sections). */
  secondaryNav?: ResizablePaneColumn;
  /** The right extension rail (the status pane), open by the owner's flag. */
  extensionRail?: ResizablePaneColumn;
  /** The content between the columns; it is never a resize target. */
  main: JSX.Element;
  /** The main column's floor (the shell's `320`), so a pane never squeezes the
   * conversation past it. */
  mainMinWidthPx: number;
  /** The main column panel's test id (the shell's own name, e.g.
   * `workspace-main`). */
  mainTestID?: string;
  /** The handle inset (the panel radius + 4), drawn by the group. */
  handleInsetPx?: number;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  /** Preview-only: keep panes interactive without reading/writing device storage. */
  persist?: boolean;
  /** Preview-only: lay out against this width instead of the real window width. */
  viewportWidthPx?: number | (() => number);
}

/**
 * The three-column container: up to three adjustable columns around the main
 * column, each dragged in the core, stepped by the keyboard while its splitter
 * has the focus, reset by a double click/tap, and persisted per device.
 */
export function ResizablePane(props: ResizablePaneProps) {
  // The viewport is the app's own fact (`windowSize`, no container queries);
  // it decides the band and therefore which columns are columns.
  const viewportWidthPx = () => props.viewportWidthPx !== undefined ? (typeof props.viewportWidthPx === "function" ? props.viewportWidthPx() : props.viewportWidthPx) : windowSize().width;
  const columns = () =>
    (["leftNav", "secondaryNav", "extensionRail"] as PaneRole[]).filter(
      (role) => columnOf(props, role) != null,
    );
  const columnOf = (props: ResizablePaneProps, role: PaneRole) =>
    role === "leftNav" ? props.leftNav : role === "secondaryNav" ? props.secondaryNav : props.extensionRail;
  const shown = (role: PaneRole) => {
    const column = columnOf(props, role);
    return column != null && paneVisible(role, viewportWidthPx(), column.collapsed ?? false);
  };
  const visibleRoles = () => columns().filter(shown);

  // The container spans the shell, so the viewport is its width — the app's own
  // fact, available synchronously. A measured width would lag one frame behind
  // a resize, and the panes would be sized against the previous viewport.
  const groupWidthPx = () => viewportWidthPx();
  // The boundary's in-flow width is the host's fact: a terminal lays NSH's
  // native handle out (8px measured), while web/desktop keep the kit's 1px
  // band. The range reserves it so the main column keeps its floor.
  const separatorLayoutPx = paneSeparatorLayoutPx();
  /** The viewport the latest render laid out for. A terminal's group reports a
   * size report both when the reader drags a handle and when a viewport change
   * squeezes the panels; only the first happens at an unchanged viewport. */
  let lastViewportPx = viewportWidthPx();
  effect(() => {
    lastViewportPx = viewportWidthPx();
  });

  // One width signal per column: restored once from the device store, then
  // committed by drags, keys and resets. 0 means "no committed width yet".
  const widths: Record<PaneRole, Signal<number>> = {
    leftNav: signal(0),
    secondaryNav: signal(0),
    extensionRail: signal(0),
  };

  // The columns resolve in a fixed order — the navigation first, the extension
  // rail last — so a column reserves its own width before the rail takes its
  // share, and the rail gives way (it is the extension). A column's room is
  // made of the resolved widths before it and the floors after it: a fixed
  // order, so no range depends on a later pane's resolved range and the
  // layout cannot oscillate.
  const PANE_ORDER: PaneRole[] = ["leftNav", "secondaryNav", "extensionRail"];
  const orderOf = (role: PaneRole) => PANE_ORDER.indexOf(role);
  const desiredOf = (role: PaneRole) =>
    widths[role]() > 0 ? widths[role]() : tokenPaneWidth(role, groupWidthPx());
  const othersFootprintOf = (role: PaneRole) =>
    visibleRoles()
      .filter((other) => other !== role)
      .reduce(
        (sum, other) =>
          sum + (orderOf(other) < orderOf(role) ? resolvedWidthOf(other) : paneFloor(other)),
        0,
      );
  const rangeOf = (role: PaneRole): PaneRange =>
    paneRange(
      role,
      groupWidthPx(),
      othersFootprintOf(role),
      props.mainMinWidthPx,
      visibleRoles().length * separatorLayoutPx,
    );
  const resolvedWidthOf = (role: PaneRole): number => clampPaneWidth(desiredOf(role), rangeOf(role));
  const defaultOf = (role: PaneRole): number =>
    clampPaneWidth(tokenPaneWidth(role, groupWidthPx()), rangeOf(role));
  const clampedWidthOf = (role: PaneRole) => resolvedWidthOf(role);

  // Restore: the pane's own key. A restore never invents a width outside the
  // column's range (the clamp runs at render), and a host without storage keeps
  // the defaults.
  effect(() => {
    if (props.persist === false) return;
    void (async () => {
      for (const role of ["leftNav", "secondaryNav", "extensionRail"] as PaneRole[]) {
        if (columnOf(props, role) == null) continue;
        // Alpha is zero-compat: only this build's own key is read (issue #147's
        // predecessor's key is not migrated).
        const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS[role]).catch(() => null);
        if (stored === null) continue;
        const parsed = Number(stored);
        if (!Number.isFinite(parsed) || parsed <= 0) continue;
        widths[role].set(clampPaneWidth(parsed, rangeOf(role)));
        columnOf(props, role)?.onWidthChange?.(clampedWidthOf(role));
      }
    })();
  });

  // Every commit and restore reports the column's resolved width, so a shell
  // can reason about the space the conversation really gets (the reported
  // width is the drawn one, clamped).
  effect(() => {
    for (const role of ["leftNav", "secondaryNav", "extensionRail"] as PaneRole[]) {
      const column = columnOf(props, role);
      if (!column || !shown(role)) continue;
      column.onWidthChange?.(resolvedWidthOf(role));
    }
  });

  const commitWidth = (role: PaneRole, nextWidthPx: number, options: { persist: boolean }) => {
    const next = clampPaneWidth(nextWidthPx, rangeOf(role));
    widths[role].set(next);
    columnOf(props, role)?.onWidthChange?.(next);
    if (options.persist && props.persist !== false) {
      void Storage.setItem(PANE_WIDTH_STORAGE_KEYS[role], String(next)).catch(() => {
        /* a host without storage just forgets the width */
      });
    }
  };

  // A keyboard step commits and persists: the reader's choice is the stored
  // one, exactly like a drag end.
  const stepWidth = (role: PaneRole, command: ResizeHandleCommand) => {
    const column = columnOf(props, role);
    if (!column || column.collapsed || column.fixed || !shown(role)) return;
    const range = rangeOf(role);
    commitWidth(role, stepPaneWidth(clampedWidthOf(role), command, range), { persist: true });
  };

  // A double click/tap on the splitter: back to the default, persisted.
  const resetWidth = (role: PaneRole) => {
    const column = columnOf(props, role);
    if (!column || column.collapsed || column.fixed) return;
    commitWidth(role, defaultOf(role), { persist: true });
  };

  // The handles are indexed over the visible panels in order (left to right):
  // the boundary after panel i. A start-side column is resized by the boundary
  // after itself; the end-side rail by the boundary before itself.
  const handleOf = (role: PaneRole) => {
    const roles = visibleRoles();
    const panels: Array<PaneRole | "main"> = [];
    if (roles.includes("leftNav")) panels.push("leftNav");
    if (roles.includes("secondaryNav")) panels.push("secondaryNav");
    panels.push("main");
    if (roles.includes("extensionRail")) panels.push("extensionRail");
    const index = panels.indexOf(role);
    return role === "extensionRail" ? index - 1 : index;
  };

  // A grip that stops being on screen must not keep the keyboard scope alive:
  // Home/End would keep resizing an invisible column (the review's swallowed
  // Home). The visible set is tracked, so hiding a pane clears its focus.
  const focusedHandle = ResizableFocusedHandle();
  effect(() => {
    const focused = focusedHandle();
    if (focused === null) return;
    if (!visibleRoles().map((role) => handleOf(role)).includes(focused)) focusedHandle.set(null);
  });

  const panePanel = (role: PaneRole, column: ResizablePaneColumn) => (
    <PanePanel
      role={role}
      column={column}
      live={() => shown(role)}
      width={() => resolvedWidthOf(role)}
      minWidth={() => rangeOf(role).minWidthPx}
      maxWidth={() => paneWidth[role].max}
      handleIndex={() => handleOf(role)}
      onCommit={(size) => {
        if (!shown(role) || column.collapsed) return;
        // Only the reader's drag is a committed width: NSH also reports the
        // sizes a group resize squeezed panels to, and storing those would
        // turn a breakpoint crossing into a remembered width. The latch is
        // non-consuming (a fixed neighbour also receives the report), so the
        // size itself must have moved too.
        //
        // A terminal never mounts the drawn band (the host draws the handle),
        // so the latch cannot be set there. Its group only squeezes panels on
        // a viewport change: a report at the viewport the render laid out is
        // the reader's drag.
        const terminalDrag =
          platform.idiom === "terminal" && viewportWidthPx() === lastViewportPx;
        if (!handleDragJustEnded() && !terminalDrag) return;
        if (Math.round(size) === Math.round(resolvedWidthOf(role))) return;
        commitWidth(role, size, { persist: true });
      }}
      onCommand={(command) => stepWidth(role, command)}
      gripLabel={PANE_HANDLE_LABELS[role]}
      gripSide={role === "extensionRail" ? "end" : "start"}
      gripValue={() => ({
        min: rangeOf(role).minWidthPx,
        max: rangeOf(role).maxWidthPx,
        now: resolvedWidthOf(role),
      })}
      onReset={() => resetWidth(role)}
    />
  );

  // The split is remounted when a column stops or starts being a column:
  // NSH 0.9.0's live group leaves stale splitter bands behind when a panel's
  // visibility changes under it. Static branches (not a keyed list) keep the
  // remount free of per-render retained values.
  const groupFor = (includeSecondary: boolean, includeRail: boolean) => (
    <ResizablePanelGroup
      axis="horizontal"
      testID={props.testID ? `${props.testID}-split` : undefined}
      handleInsetPx={props.handleInsetPx}
      handleAccessibilityLabel="调整面板尺寸（拖动）"
    >
      {props.leftNav ? panePanel("leftNav", props.leftNav) : null}
      {includeSecondary && props.secondaryNav ? panePanel("secondaryNav", props.secondaryNav) : null}
      <ResizablePanel
        testID={props.mainTestID ?? (props.testID ? `${props.testID}-main` : undefined)}
        minSize={props.mainMinWidthPx}
      >
        {props.main}
      </ResizablePanel>
      {includeRail && props.extensionRail ? panePanel("extensionRail", props.extensionRail) : null}
    </ResizablePanelGroup>
  );

  return (
    <View
      testID={props.testID}
      style={[{ flex: 1, minWidth: 0, minHeight: 0 }, props.style ?? null]}
    >
      {groupFor(true, true)}
    </View>
  );
}

/** One column: the panel plus its keyboard bindings. A component of its own, so
 * the group's direct children are components (the same shape the kit's
 * `Sidebar`/`SidePane` panels take); NSH 0.9.0 reconciles that shape without
 * appending a splitter per re-render. */
function PanePanel(props: {
  role: PaneRole;
  column: ResizablePaneColumn;
  live: () => boolean;
  width: () => number;
  minWidth: () => number;
  maxWidth: () => number;
  handleIndex: () => number;
  onCommit: (widthPx: number) => void;
  onCommand: (command: ResizeHandleCommand) => void;
  gripLabel: string;
  gripSide: "start" | "end";
  gripValue: () => ResizeHandleValue;
  onReset: () => void;
}) {
  return (
    <ResizablePanel
      testID={props.column.testID}
      visible={props.live()}
      // Fixed: the group's own resizes leave the column at its width; only
      // its handle's drag (and the app's size) move it. The extension rail is
      // the last column: it shares a group change with the main column.
      fixed={props.role !== "extensionRail"}
      size={props.live() ? props.width() : 0}
      minSize={props.minWidth()}
      maxSize={props.maxWidth()}
      onResize={(event) => props.onCommit(event.size)}
      style={props.column.style}
    >
      {props.column.children}
      <If when={props.live()}>
        <ResizePaneGrip
          handleIndex={props.handleIndex}
          side={props.gripSide}
          label={props.gripLabel}
          value={props.gripValue}
          onReset={props.onReset}
        />
      </If>
      <ResizeHandleKeyBindings
        invert={props.role === "extensionRail"}
        handleIndex={props.handleIndex}
        onCommand={props.onCommand}
      />
    </ResizablePanel>
  );
}
