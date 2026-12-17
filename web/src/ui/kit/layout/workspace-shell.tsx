// L · WorkspaceShell — the workspace's three columns over one split.
//
// Parameters from the zcode reference (`WorkspaceShellLayout.tsx`), item by
// item:
//
//   | item                        | value                                              |
//   |-----------------------------|----------------------------------------------------|
//   | sidebar                     | 264px default/min, 50% container max (see `Sidebar`)|
//   | main column                 | min 320px                                           |
//   | right pane (`SidePane`)     | 45% expanded, 0 collapsed, min 240px, max 65%       |
//   | header / toolbar            | h-12 (48px)                                         |
//   | single column breakpoint    | ≤767px (`windowSize()`, no container queries)       |
//   | auto-collapse               | conversation <480px closes the right pane,          |
//   |                             | <360px closes the sidebar, 300ms resize debounce    |
//
// Two measurements live side by side on purpose: NSH's group measures itself
// for the ratio ceilings (`ResizableGroupWidth`), and the shell measures the
// same box to reason about the conversation column's width — the stand-in for
// the reference's `getBoundingClientRect()` on the conversation panel, which
// NSH has no container-query equivalent of.
//
// Platform notes:
//   · terminal: there is no hover and no container query; the single-column
//     branch, the drawer and every threshold are decided by `windowSize()`, in
//     cells. Widths below a cell are drawn as one cell.
//   · web/desktop: rows and columns as the reference has them.
//   · The panels' corners are not rounded here (NSH panels are the app's to
//     style); `workspacePanelRadiusPx()` from `./sidebar` is the value the
//     chrome rounds with when it draws a panel face.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { effect, platform, signal, Storage, untracked, View, windowSize } from "nsh";
import { color, paneMaxRatio, paneWidth, space, workshop, zIndex } from "../tokens";
import { glassBlur } from "../components/styles";
import { currentShellHost, resolveShellMaterial, shellSurfaceStyle } from "./materials";
import {
  clampMaxSize,
  handleDragJustEnded,
  PANE_SEPARATOR_LAYOUT_PX,
  ResizableFocusedHandle,
  ResizableGroupWidth,
  ResizablePanel,
  ResizablePanelGroup,
  ResizeHandleKeyBindings,
  ResizePaneGrip,
  type ResizeHandleCommand,
} from "./resizable";
import { PANE_HANDLE_LABELS, PANE_WIDTH_STORAGE_KEYS, stepPaneWidth } from "./resizable-pane";
import {
  Sidebar,
  SidebarCollapseStrip,
  WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX,
  WORKSPACE_SIDEBAR_MIN_WIDTH_PX,
  workspaceResizeHandleInsetPx,
  workspaceSidebarCollapsedWidthPx,
} from "./sidebar";

/** #228 · 2026-12-12：Quiet Workshop 的固定标题带。 */
export const WORKSPACE_SHELL_HEADER_HEIGHT_PX = workshop.headerHeight;
/** The main column never gets narrower than this. */
export const WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX = 320;
/** ≤ this, the shell is one column with a drawer (zcode's 767px breakpoint). */
export const WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX = 767;
/** The right pane's expanded size, as a share of the shell. */
export const SIDE_PANE_EXPANDED_RATIO = paneMaxRatio.extensionRailDefault;
export const SIDE_PANE_MIN_WIDTH_PX = paneWidth.extensionRail.min;
export const SIDE_PANE_MAX_RATIO = paneMaxRatio.extensionRail;
/** The conversation width that closes the right pane. */
export const CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX = 480;
/** The conversation width that closes the sidebar. */
export const CONVERSATION_AUTO_COLLAPSE_SIDEBAR_WIDTH_PX = 360;
/** Resize idle time before the auto-collapse policy runs. */
export const CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS = 300;

export interface WorkspaceShellLayoutEvent {
  sidebarCollapsed: boolean;
  sidePaneOpen: boolean;
  sidebarWidthPx: number;
  sidePaneWidthPx: number;
  singleColumn: boolean;
}

/**
 * What the auto-collapse policy does with a conversation column `conversationWidthPx`
 * wide: the right pane closes below 480px, the sidebar below 360px, and a
 * single-column layout has neither to close. Pure, so the thresholds stay
 * checkable without a window.
 */
export function autoCollapseDecision(event: {
  conversationWidthPx: number;
  sidePaneOpen: boolean;
  sidebarCollapsed: boolean;
  singleColumn: boolean;
}): { closeSidePane: boolean; collapseSidebar: boolean } {
  if (event.singleColumn) return { closeSidePane: false, collapseSidebar: false };
  const tooNarrowForSidebar =
    !event.sidebarCollapsed &&
    event.conversationWidthPx < CONVERSATION_AUTO_COLLAPSE_SIDEBAR_WIDTH_PX;
  if (!event.sidePaneOpen) return { closeSidePane: false, collapseSidebar: tooNarrowForSidebar };
  if (event.conversationWidthPx >= CONVERSATION_AUTO_COLLAPSE_SIDE_PANE_WIDTH_PX) {
    return { closeSidePane: false, collapseSidebar: tooNarrowForSidebar };
  }
  // The pane goes first; the sidebar is judged on the same (pre-collapse)
  // width, as the reference does.
  return { closeSidePane: true, collapseSidebar: tooNarrowForSidebar };
}

export interface WorkspaceShellProps {
  /** The h-12 header row (title, tabs, actions) — fixed height, no wrap. */
  header?: JSX.Element;
  /** The sidebar's content; the shell owns the panel and its width. */
  sidebar?: JSX.Element;
  /** The conversation column (usually a `ConversationColumn`). */
  main: JSX.Element;
  /** The right pane's content; without it the shell has no third column. */
  sidePane?: JSX.Element;
  /** A controlled collapse flag; without it the shell owns it and starts from
   * `defaultSidebarCollapsed`. */
  sidebarCollapsed?: boolean;
  onSidebarCollapsedChange?: (collapsed: boolean) => void;
  /** A controlled right-pane flag; without it the shell owns it and starts from
   * `defaultSidePaneOpen`. */
  sidePaneOpen?: boolean;
  onSidePaneOpenChange?: (open: boolean) => void;
  /** The uncontrolled start of both flags. */
  defaultSidebarCollapsed?: boolean;
  defaultSidePaneOpen?: boolean;
  /** Every layout change the shell commits (auto-collapse included). */
  onLayoutChange?: (event: WorkspaceShellLayoutEvent) => void;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  /** Preview-only: keep the shell interactive without reading/writing device storage. */
  persist?: boolean;
  /** Preview-only: disable the automatic collapse policy so the structure stays visible. */
  autoCollapse?: boolean;
}

/** Sidebar + main (min 320px) + optional right pane, one draggable split. */
export function WorkspaceShell(props: WorkspaceShellProps) {
  // Both flags are controllable-or-not: given `sidebarCollapsed` /
  // `sidePaneOpen`, the shell reports changes and lets the owner hold them;
  // without them the shell holds them itself (starting from the `default*`).
  const ownSidebarCollapsed = signal(props.defaultSidebarCollapsed ?? false);
  const ownSidePaneOpen = signal(props.defaultSidePaneOpen ?? false);
  const sidebarCollapsed = () => props.sidebarCollapsed ?? ownSidebarCollapsed();
  const sidePaneOpen = () => props.sidePaneOpen ?? ownSidePaneOpen();
  const setSidebarCollapsed = (next: boolean) => {
    if (props.sidebarCollapsed === undefined) ownSidebarCollapsed.set(next);
    props.onSidebarCollapsedChange?.(next);
  };
  const setSidePaneOpen = (next: boolean) => {
    if (props.sidePaneOpen === undefined) ownSidePaneOpen.set(next);
    props.onSidePaneOpenChange?.(next);
  };
  const shellWidthPx = signal(0);
  const sidebarWidthPx = signal<number>(WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX);
  const sidePaneWidthPx = signal(0);
  const drawerOpen = signal(false);

  const singleColumn = () => windowSize().width <= WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX;
  // The pane's width as the pane itself resolves it (45% of the shell until the
  // user drags it), so the policy reasons about the space the conversation
  // really gets — the pane only reports a width once a drag pinned one.
  const paneWidthOrZero = () => {
    if (!sidePaneOpen()) return 0;
    if (sidePaneWidthPx() > 0) return sidePaneWidthPx();
    const groupWidthPx = shellWidthPx() > 0 ? shellWidthPx() : windowSize().width;
    return Math.round(Math.max(SIDE_PANE_MIN_WIDTH_PX, groupWidthPx * SIDE_PANE_EXPANDED_RATIO));
  };
  // The conversation column's width, as the reference measures it: everything
  // the shell shows that is not the sidebar or the right pane. The handles are
  // absolutely placed overlays and take no layout width.
  const conversationWidthPx = () =>
    Math.max(
      0,
      (shellWidthPx() > 0 ? shellWidthPx() : windowSize().width) -
        (sidebarCollapsed() ? workspaceSidebarCollapsedWidthPx() : sidebarWidthPx()) -
        paneWidthOrZero(),
    );

  // The room each adjustable column may take without squeezing the main column
  // past its floor: the split's width less the other columns and the two 1px
  // splitter bands. The splitter's own range and Home/End use it, so the width
  // the grip reports is the drawn one.
  const splitWidthPx = () => (shellWidthPx() > 0 ? shellWidthPx() : windowSize().width);
  const visibleSidebarWidthPx = () =>
    sidebarCollapsed()
      ? workspaceSidebarCollapsedWidthPx()
      : sidebarWidthPx() > 0
        ? sidebarWidthPx()
        : WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX;
  const sidebarRoomPx = () =>
    Math.max(
      WORKSPACE_SIDEBAR_MIN_WIDTH_PX,
      splitWidthPx() - paneWidthOrZero() - WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX - 2 * PANE_SEPARATOR_LAYOUT_PX,
    );
  const sidePaneRoomPx = () =>
    Math.max(
      SIDE_PANE_MIN_WIDTH_PX,
      splitWidthPx() - visibleSidebarWidthPx() - WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX - 2 * PANE_SEPARATOR_LAYOUT_PX,
    );

  // The rail's remembered width, restored before the mount policy judges the
  // layout. On a breakpoint trip the shell remounts (the books container
  // returns); without this the policy read the 45% default for a beat and
  // closed both the rail and the sidebar even though the reader's 240px rail
  // left the conversation 565px. Alpha: this build's key only.
  const sidePaneWidthRestored = signal(false);
  effect(() => {
    if (props.persist === false) {
      sidePaneWidthRestored.set(true);
      return;
    }
    void (async () => {
      const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS.extensionRail).catch(() => null);
      if (stored !== null) {
        const parsed = Number(stored);
        if (Number.isFinite(parsed) && parsed > 0) {
          sidePaneWidthPx.set(Math.max(SIDE_PANE_MIN_WIDTH_PX, Math.min(Math.round(parsed), paneWidth.extensionRail.max)));
        }
      }
      sidePaneWidthRestored.set(true);
    })();
  });

  // The auto-collapse policy: at mount, as soon as the shell has a width, and
  // then on window resizes (300ms of idle, as the reference). Mount matters on
  // its own — a pane restored at 1280 already costs the conversation 576px, so
  // the "conversation under 480px closes the pane" rule has to hold from the
  // first layout, not only after the user's first resize.
  const runAutoCollapse = () => {
    const decision = untracked(() =>
      autoCollapseDecision({
        conversationWidthPx: conversationWidthPx(),
        sidePaneOpen: sidePaneOpen(),
        sidebarCollapsed: sidebarCollapsed(),
        singleColumn: singleColumn(),
      }),
    );
    if (decision.closeSidePane) setSidePaneOpen(false);
    if (decision.collapseSidebar) setSidebarCollapsed(true);
  };
  // The mount pass waits on the shell's own measurement and the pane's stored
  // width: before them, every width is the window's and the conversation's
  // share is a guess.
  let mountPolicyRan = false;
  effect(() => {
    if (props.autoCollapse === false) return;
    if (mountPolicyRan) return;
    if (!(shellWidthPx() > 0)) return;
    if (!sidePaneWidthRestored()) return;
    mountPolicyRan = true;
    runAutoCollapse();
  });
  // The resize pass tracks the window width alone: a second tracked read (the
  // shell's) would re-run the effect mid-gesture, and that run's cleanup would
  // clear the pending timer — the policy would never see a resize.
  // The last width is a plain closure variable for the same reason.
  let lastViewportWidthPx = -1;
  effect(() => {
    if (props.autoCollapse === false) return;
    const viewportWidthPx = windowSize().width;
    const previousWidthPx = lastViewportWidthPx;
    lastViewportWidthPx = viewportWidthPx;
    if (previousWidthPx <= 0 || previousWidthPx === viewportWidthPx) return;
    const timer = setTimeout(runAutoCollapse, CONVERSATION_AUTO_COLLAPSE_RESIZE_IDLE_MS);
    return () => clearTimeout(timer);
  });

  // Report every committed layout (also the ones the policy just made).
  effect(() => {
    props.onLayoutChange?.({
      sidebarCollapsed: sidebarCollapsed(),
      sidePaneOpen: sidePaneOpen(),
      sidebarWidthPx: sidebarWidthPx(),
      sidePaneWidthPx: paneWidthOrZero(),
      singleColumn: singleColumn(),
    });
  });

  return (
    <View
      testID={props.testID}
      style={[
        {
          flex: 1,
          minWidth: 0,
          position: "relative",
          // The shell itself is not a surface: its sidebar and header carry the
          // window material, and the main column paints the theme background
          // (issue #381 item 1). A painted root would hide the material.
          backgroundColor: "transparent",
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
      onLayout={(event) => shellWidthPx.set(event.bounds.size.width)}
    >
      <If
        when={singleColumn()}
        else={
          <ResizablePanelGroup
            axis="horizontal"
            testID="workspace-split"
            handleInsetPx={workspaceResizeHandleInsetPx()}
            handleAccessibilityLabel="调整面板尺寸"
          >
            <If when={props.sidebar}>
              <Sidebar
                testID="workspace-sidebar"
                collapsed={sidebarCollapsed()}
                onCollapsedChange={(next) => setSidebarCollapsed(next)}
                onWidthChange={(widthPx) => sidebarWidthPx.set(widthPx)}
                groupWidthPx={() => shellWidthPx()}
                roomWidthPx={sidebarRoomPx}
                persist={props.persist}
              >
                {props.sidebar}
              </Sidebar>
            </If>
            <ResizablePanel testID="workspace-main" minSize={WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX}>
              <ShellColumn header={props.header}>{props.main}</ShellColumn>
            </ResizablePanel>
            <If when={props.sidePane}>
              <SidePane
                testID="workspace-side-pane"
                open={sidePaneOpen()}
                handleIndex={() => (props.sidebar && !sidebarCollapsed() ? 1 : 0)}
                groupWidthPx={() => shellWidthPx()}
                roomWidthPx={sidePaneRoomPx}
                onWidthChange={(widthPx) => sidePaneWidthPx.set(widthPx)}
                persist={props.persist}
              >
                {props.sidePane}
              </SidePane>
            </If>
          </ResizablePanelGroup>
        }
      >
        {/* ≤767px: one column; the sidebar becomes a drawer over the main
            column, opened from a 4px leading strip. The drawer mounts the
            sidebar's children only in this branch, so crossing the breakpoint
            remounts them (documented, and the only way to keep one instance
            alive in both layouts). */}
        <View style={{ flex: 1, minWidth: 0 }}>
          <ShellColumn header={props.header}>{props.main}</ShellColumn>
          <If when={props.sidebar}>
            <If when={drawerOpen()}>
              <View
                testID="workspace-sidebar-drawer-backdrop"
                onPress={() => drawerOpen.set(false)}
                style={{
                  position: "absolute",
                  top: 0,
                  bottom: 0,
                  left: 0,
                  right: 0,
                  backgroundColor: color.glassShade,
                  zIndex: zIndex.backdrop,
                }}
              />
              <View
                testID="workspace-sidebar-drawer"
                style={{
                  position: "absolute",
                  top: 0,
                  bottom: 0,
                  left: 0,
                  width: "85%",
                  maxWidth: WORKSPACE_SHELL_DRAWER_MAX_WIDTH_PX,
                  backgroundColor: color.sidebar,
                  borderRightWidth: 1,
                  borderColor: color.sidebarBorder,
                  zIndex: zIndex.sheet,
                }}
              >
                {props.sidebar}
              </View>
            </If>
            <SidebarCollapseStrip
              testID="workspace-sidebar-strip"
              onExpand={() => drawerOpen.set(true)}
              style={{
                position: "absolute",
                top: 0,
                bottom: 0,
                left: 0,
                width: workspaceSidebarCollapsedWidthPx(),
                zIndex: zIndex.header,
              }}
            />
          </If>
        </View>
      </If>
      {/* Collapsed, wide layout: the 4px (Windows 6px) strip sits on the shell's
          left edge, where the collapsed panel was — the same affordance the
          single-column branch draws. */}
      <If when={props.sidebar && sidebarCollapsed() && !singleColumn()}>
        <SidebarCollapseStrip
          testID="sidebar-collapse-strip"
          onExpand={() => setSidebarCollapsed(false)}
          style={{
            position: "absolute",
            top: 0,
            bottom: 0,
            left: 0,
            width: workspaceSidebarCollapsedWidthPx(),
            zIndex: zIndex.header,
          }}
        />
      </If>
    </View>
  );
}

/** The drawer (single column) never grows past the sidebar's default width. */
export const WORKSPACE_SHELL_DRAWER_MAX_WIDTH_PX = WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX;

/** A column with the fixed h-12 header slot on top and the content below.
 *
 * Issue #381 item 1: the header is top bar chrome, so it no longer paints an
 * opaque base of its own. It takes the shell's top-bar material (the system
 * material on macOS/Windows, the theme's gradient fallback on web/Linux) and
 * keeps only a hairline below it. The content area paints the theme's opaque
 * background, so the transcript never sits on a material and legibility does
 * not depend on a wallpaper. */
function ShellColumn(props: { header?: JSX.Element; children: JSX.Element }) {
  const material = resolveShellMaterial({
    host: currentShellHost(),
    surface: "topbar",
    version: platform.version,
  });
  return (
    <View style={{ flex: 1, minWidth: 0, flexDirection: "column" }}>
      <If when={props.header}>
        <View
          testID="workspace-header"
          macos={material.macos}
          style={{
            height: WORKSPACE_SHELL_HEADER_HEIGHT_PX,
            flexShrink: 0,
            position: "relative",
            borderBottomWidth: 1,
            borderColor: color.headerBorder,
            ...shellSurfaceStyle(material),
          }}
        >
          <View
            style={{
              position: "relative",
              zIndex: zIndex.content,
              flex: 1,
              minWidth: 0,
              flexDirection: "row",
              alignItems: "center",
              paddingHorizontal: space.xl,
              gap: space.md,
            }}
          >
            {props.header}
          </View>
        </View>
      </If>
      <View style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>{props.children}</View>
    </View>
  );
}

export interface SidePaneProps {
  /** Expanded (45% by default) or collapsed (0: no space, no handle). */
  open: boolean;
  /** A width in px the pane's owner fixed; without one the pane remembers the
   * user's drag, else takes 45% of the shell. */
  widthPx?: number;
  onWidthChange?: (widthPx: number) => void;
  /** The boundary's handle index (1 with a visible sidebar, else 0). A getter:
   * collapsing the sidebar renumbers it. */
  handleIndex?: number | (() => number);
  /** The split's own width, measured by the owner (the shell does). NSH
   * 0.9.0's `ResizableGroupWidth` context is frozen at its first value. */
  groupWidthPx?: () => number;
  /** The room the sidebar and the main column's floor leave the rail. */
  roomWidthPx?: () => number;
  children?: JSX.Element;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  /** Preview-only: keep the pane interactive without reading/writing device storage. */
  persist?: boolean;
}

/** The right pane: 45% expanded, 0 collapsed, min 240px, max 65%/560px. */
export function SidePane(props: SidePaneProps) {
  const draggedWidthPx = signal(0);
  const groupWidthPx = () => {
    const measured = props.groupWidthPx ? props.groupWidthPx() : ResizableGroupWidth();
    return measured > 0 ? measured : windowSize().width;
  };
  // The pane's role ceiling: the token's 560 and the shell's 65% share, whichever
  // is smaller. The floor is the token's 240.
  const maxWidthPx = () => {
    const ratioMax = clampMaxSize(null, SIDE_PANE_MAX_RATIO, groupWidthPx()) ?? Number.POSITIVE_INFINITY;
    const roomMax = props.roomWidthPx ? props.roomWidthPx() : Number.POSITIVE_INFINITY;
    return Math.max(SIDE_PANE_MIN_WIDTH_PX, Math.min(paneWidth.extensionRail.max, ratioMax, roomMax));
  };
  const clampWidth = (widthPx: number) =>
    Math.round(Math.max(SIDE_PANE_MIN_WIDTH_PX, Math.min(widthPx, maxWidthPx())));
  const expandedSizePx = () => {
    if (props.widthPx !== undefined) return props.widthPx;
    if (draggedWidthPx() > 0) return draggedWidthPx();
    // The group reports its width on its first layout; until then the window is
    // the shell's own stand-in (the same fallback `paneWidthOrZero` uses), so
    // the pane opens at its 45% instead of clamping to the 240px minimum — the
    // shell already reports that 45% in its layout event, so the drawn pane and
    // the reported one agree.
    return clampWidth(Math.round(groupWidthPx() * SIDE_PANE_EXPANDED_RATIO));
  };
  const resolvedWidthPx = () => clampWidth(expandedSizePx());

  const commitWidth = (nextWidthPx: number, options: { persist: boolean }) => {
    const next = clampWidth(nextWidthPx);
    draggedWidthPx.set(next);
    props.onWidthChange?.(next);
    if (options.persist && props.persist !== false) {
      void Storage.setItem(PANE_WIDTH_STORAGE_KEYS.extensionRail, String(next));
    }
  };

  // Restore the reader's last width once (alpha: this build's key only).
  effect(() => {
    if (props.persist === false) return;
    void (async () => {
      const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS.extensionRail);
      if (stored === null) return;
      const parsed = Number(stored);
      if (!Number.isFinite(parsed) || parsed <= 0) return;
      const restored = clampWidth(parsed);
      draggedWidthPx.set(restored);
      props.onWidthChange?.(restored);
    })();
  });

  // Arrow/Home/End on the focused splitter, in the boundary's own direction:
  // ← widens the rail (the boundary moves left), → narrows it.
  const stepWidth = (command: ResizeHandleCommand) => {
    if (!props.open) return;
    commitWidth(
      stepPaneWidth(resolvedWidthPx(), command, {
        minWidthPx: SIDE_PANE_MIN_WIDTH_PX,
        maxWidthPx: maxWidthPx(),
      }),
      { persist: true },
    );
  };
  // A double click/tap on the splitter: back to the 45% share, persisted.
  const resetWidth = () => {
    if (!props.open) return;
    commitWidth(Math.round(groupWidthPx() * SIDE_PANE_EXPANDED_RATIO), { persist: true });
  };

  // The rail closing hides its grip: it must not keep the keyboard scope alive.
  const focusedHandle = ResizableFocusedHandle();
  const handleIndexOf = () => (typeof props.handleIndex === "function" ? props.handleIndex() : (props.handleIndex ?? 1));
  effect(() => {
    if (!props.open && focusedHandle() === handleIndexOf()) focusedHandle.set(null);
  });

  return (
    <ResizablePanel
      testID={props.testID}
      visible={props.open}
      size={props.open ? resolvedWidthPx() : 0}
      minSize={SIDE_PANE_MIN_WIDTH_PX}
      maxSize={maxWidthPx()}
      maxRatio={SIDE_PANE_MAX_RATIO}
      onResize={(event) => {
        // Only the end of a pointer drag is the reader's choice. NSH also
        // reports the sizes a group resize squeezed the pane to (the trip
        // through a breakpoint), which must not overwrite the stored width.
        if (!handleDragJustEnded()) return;
        const next = Math.round(event.size);
        if (next === Math.round(resolvedWidthPx())) return;
        commitWidth(next, { persist: true });
      }}
      style={[
        {
          backgroundColor: color.panel,
          backdropFilter: glassBlur(),
          borderLeftWidth: 1,
          borderColor: color.border,
          boxShadow: `inset 1px 0 0 ${color.glassEdge}, inset 0 1px 0 ${color.glassInner}`,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
      <If when={props.open}>
        <ResizePaneGrip
          handleIndex={handleIndexOf}
          side="end"
          label={PANE_HANDLE_LABELS.extensionRail}
          value={() => ({
            min: SIDE_PANE_MIN_WIDTH_PX,
            max: maxWidthPx(),
            now: resolvedWidthPx(),
          })}
          onReset={resetWidth}
        />
        <ResizeHandleKeyBindings
          invert
          handleIndex={handleIndexOf}
          onCommand={stepWidth}
        />
      </If>
    </ResizablePanel>
  );
}
