// L · Sidebar — the workspace's left column, over the kit's Resizable panel.
//
// Parameters from the zcode reference (`WorkspaceShellLayout.tsx`), item by
// item:
//
//   | item                     | value                                                    |
//   |--------------------------|----------------------------------------------------------|
//   | default / minimum width   | 264px / 264px                                            |
//   | maximum width             | 50% of the container (runtime, ratio clamp)              |
//   | keyboard step             | 16px (arrows on the focused handle; Home/End = min/max)  |
//   | collapsed width           | 4px (6px on Windows), 200ms width/opacity transition     |
//   | persistence               | `keel:pane:secondary-nav-width-px` (alpha: no old key)    |
//   | splitter                  | grip + arrows/Home/End + double-click reset (issue #147)  |
//
// The width lives here (it is the sidebar's own), the collapse flag lives with
// the shell (window resizes and the single-column breakpoint decide it), hence
// `collapsed` + `onCollapsedChange`.
//
// Platform notes:
//   · terminal: percentage ceilings and 0.5px lines are laid out on the cell
//     grid (no pixel layout), hover does not exist — the collapsed strip's
//     hover-expand is then reached with a press (Enter/Space on it) instead.
//   · Windows: the collapsed strip is 6px and the panel radius 6px, as in the
//     reference (`resolveWorkspaceShellPanelRadiusPx`).
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { effect, platform, signal, Storage, Text, untracked, View, windowSize } from "nsh";
import { color, paneMaxRatio, paneWidth, radius as kitRadius, typeScale } from "../tokens";
import { focusRing } from "../components/styles";
import { currentShellHost, resolveShellMaterial, shellSurfaceStyle } from "./materials";
import {
  clampMaxSize,
  handleDragJustEnded,
  ResizableFocusedHandle,
  ResizableGroupWidth,
  ResizablePanel,
  ResizeHandleKeyBindings,
  ResizePaneGrip,
  resizeHandleStepPx,
  type ResizeHandleCommand,
} from "./resizable";
import { PANE_HANDLE_LABELS, PANE_WIDTH_STORAGE_KEYS } from "./resizable-pane";

export const WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX = paneWidth.secondaryNav.default;
export const WORKSPACE_SIDEBAR_MIN_WIDTH_PX = paneWidth.secondaryNav.min;
export const WORKSPACE_SIDEBAR_MAX_RATIO = paneMaxRatio.secondaryNav;
export const WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_PX = 4;
export const WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_WINDOWS_PX = 6;
/** zcode: `duration-200` on the collapsed panel's width/opacity. */
export const WORKSPACE_SIDEBAR_COLLAPSE_TRANSITION_MS = 200;
/** zcode: the sidebar is the group's first panel, so its boundary is handle 0. */
export const SIDEBAR_HANDLE_INDEX = 0;

/** The collapsed strip's width: 4px, 6px on Windows (zcode's branch). */
export function workspaceSidebarCollapsedWidthPx(): number {
  return platform.os === "windows"
    ? WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_WINDOWS_PX
    : WORKSPACE_SIDEBAR_COLLAPSED_WIDTH_PX;
}

/** Clamp a width into [264, container × 50%] (zcode's `clampWorkspaceSidebarWidth`). */
export function clampWorkspaceSidebarWidth(widthPx: number, containerWidthPx?: number): number {
  const maxWidthPx =
    containerWidthPx !== undefined && containerWidthPx > 0
      ? Math.max(WORKSPACE_SIDEBAR_MIN_WIDTH_PX, containerWidthPx * WORKSPACE_SIDEBAR_MAX_RATIO)
      : Number.POSITIVE_INFINITY;
  return Math.round(Math.max(WORKSPACE_SIDEBAR_MIN_WIDTH_PX, Math.min(widthPx, maxWidthPx)));
}

export interface SidebarProps {
  /** Collapsed: the panel shrinks to its 4px (Windows 6px) strip. */
  collapsed: boolean;
  onCollapsedChange?: (collapsed: boolean) => void;
  /** The width the sidebar settled on (restored, dragged, stepped). */
  onWidthChange?: (widthPx: number) => void;
  /** The split's own width, when the owner measures it (the workspace shell
   * does). NSH 0.9.0's `ResizableGroupWidth` context is frozen at its first
   * value, so a panel that needs the live width asks its owner instead. */
  groupWidthPx?: () => number;
  /** The room the other columns leave this one (the shell knows the rail's
   * width and the main column's floor), so a step never asks for a width the
   * split must squeeze. */
  roomWidthPx?: () => number;
  children?: JSX.Element;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  /** Preview-only: keep the layout interactive without reading/writing device storage. */
  persist?: boolean;
}

/** The left column: a fixed panel of the shell's split, 264px by default. */
export function Sidebar(props: SidebarProps) {
  const widthPx = signal<number>(WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX);
  // Width transitions run only for a collapse/expand, never during a drag: a
  // transition while the core moves the width frame by frame would make the
  // panel trail the pointer (the reference app keeps the same rule).
  const animatingWidth = signal(false);

  // The split's width: the owner's measurement when it has one (the shell
  // does), else NSH's context (frozen once), else the window stand-in.
  const groupWidthPx = () => {
    const measured = props.groupWidthPx ? props.groupWidthPx() : ResizableGroupWidth();
    return measured > 0 ? measured : windowSize().width;
  };

  // Restore the persisted width once. Alpha is zero-compat: only this build's
  // key is read; the old `zcode:` keys are not migrated (issue #147 review).
  effect(() => {
    if (props.persist === false) return;
    void (async () => {
      const stored = await Storage.getItem(PANE_WIDTH_STORAGE_KEYS.secondaryNav);
      if (stored === null) return;
      const parsed = Number(stored);
      if (!Number.isFinite(parsed) || parsed <= 0) return;
      const restored = untracked(() => Math.min(clampWorkspaceSidebarWidth(parsed, groupWidthPx()), maxWidthPx()));
      widthPx.set(restored);
      props.onWidthChange?.(restored);
    })();
  });

  const commitWidth = (nextWidthPx: number, options: { persist: boolean }) => {
    const containerWidthPx = untracked(groupWidthPx);
    const ratioClamped = clampWorkspaceSidebarWidth(nextWidthPx, containerWidthPx);
    const resolvedWidthPx = untracked(() => Math.min(ratioClamped, maxWidthPx()));
    widthPx.set(resolvedWidthPx);
    props.onWidthChange?.(resolvedWidthPx);
    if (options.persist && props.persist !== false) {
      void Storage.setItem(PANE_WIDTH_STORAGE_KEYS.secondaryNav, String(resolvedWidthPx));
    }
  };

  // The splitter's live range for `aria-valuemin/max` and Home/End: the token
  // floor (264) and ceiling (400), the 50% split ceiling, and the room the
  // other columns leave (so a step never asks for a width the split squeezes).
  const maxWidthPx = () =>
    Math.max(
      WORKSPACE_SIDEBAR_MIN_WIDTH_PX,
      Math.min(
        paneWidth.secondaryNav.max,
        clampMaxSize(null, WORKSPACE_SIDEBAR_MAX_RATIO, groupWidthPx()) ?? paneWidth.secondaryNav.max,
        props.roomWidthPx ? props.roomWidthPx() : Number.POSITIVE_INFINITY,
      ),
    );

  // The keyboard step the spec fixed: arrows move 16px (Shift = 64px coarse,
  // Alt = 4px fine), Home/End go straight to the minimum / the 50% ceiling.
  const stepWidth = (command: ResizeHandleCommand) => {
    if (props.collapsed) return;
    if (command === "min") {
      commitWidth(WORKSPACE_SIDEBAR_MIN_WIDTH_PX, { persist: true });
    } else if (command === "max") {
      commitWidth(maxWidthPx(), { persist: true });
    } else {
      const stepPx = resizeHandleStepPx(command);
      if (stepPx !== null) commitWidth(widthPx() + stepPx, { persist: true });
    }
  };

  // A double click/tap on the splitter: back to the default width, persisted.
  const resetWidth = () => {
    if (props.collapsed) return;
    commitWidth(WORKSPACE_SIDEBAR_DEFAULT_WIDTH_PX, { persist: true });
  };

  // A collapsed column's grip is gone: it must not keep the keyboard scope
  // alive (Home/End would keep resizing an invisible column).
  const focusedHandle = ResizableFocusedHandle();
  effect(() => {
    if (props.collapsed && focusedHandle() === SIDEBAR_HANDLE_INDEX) focusedHandle.set(null);
  });

  const setCollapsed = (next: boolean) => {
    if (props.collapsed === next) return;
    animatingWidth.set(true);
    setTimeout(() => animatingWidth.set(false), WORKSPACE_SIDEBAR_COLLAPSE_TRANSITION_MS);
    props.onCollapsedChange?.(next);
  };

  // Collapsed, the panel is hidden (a hidden panel takes no space and no
  // handle) and the 4px strip is the shell's — see the note on
  // `SidebarCollapseStrip` for why the strip is not a 4px panel here: nsh 0.4.0
  // lays a panel's children out nowhere once the app drives its size down to a
  // hairline in a group of three or more panels (verified on the TUI host: the
  // panel keeps its space, its children get no layout at all, so the strip is
  // invisible and unreachable).
  const material = () => resolveShellMaterial({ host: currentShellHost(), surface: "nav", version: platform.version });
  return (
    <ResizablePanel
      testID={props.testID}
      macos={material().macos}
      // Fixed: the group's own resizes leave the sidebar at its width; only its
      // handle's drag (and the app's `size`) move it.
      fixed
      visible={!props.collapsed}
      size={widthPx()}
      minSize={WORKSPACE_SIDEBAR_MIN_WIDTH_PX}
      maxSize={paneWidth.secondaryNav.max}
      maxRatio={WORKSPACE_SIDEBAR_MAX_RATIO}
      onResize={(event) => {
        // A drag of the collapsed strip is meaningless: only the expand
        // affordance brings it back.
        if (props.collapsed) return;
        // Only the end of a pointer drag is the reader's choice; a group
        // resize (a breakpoint trip) is not, and is ignored.
        if (!handleDragJustEnded()) return;
        if (Math.round(event.size) === Math.round(widthPx())) return;
        commitWidth(event.size, { persist: true });
      }}
      style={[
        {
          // Issue #381 item 1: the session column is one of the shell's chrome
          // surfaces, so it takes the resolved material instead of a painted
          // `color.sidebar`. The plan is host-constant; the tokens inside
          // `shellSurfaceStyle` are read per render.
          ...shellSurfaceStyle(material()),
          borderRightWidth: 1,
          borderColor: color.sidebarBorder,
          // A sidebar is a pane standing on its edge: lit where it faces the
          // page (vendor `[data-slot="sidebar-inner"]`).
          boxShadow: `inset -1px 0 0 ${color.glassEdge}`,
          // 200ms width/opacity, only while a collapse/expand is running (a
          // transition during a drag would make the panel trail the pointer).
          transitionProperty: animatingWidth() ? "width, opacity" : undefined,
          transitionDuration: animatingWidth() ? WORKSPACE_SIDEBAR_COLLAPSE_TRANSITION_MS : undefined,
          transitionTimingFunction: animatingWidth() ? "ease-out" : undefined,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
      <If when={!props.collapsed}>
        <ResizePaneGrip
          handleIndex={SIDEBAR_HANDLE_INDEX}
          side="start"
          label={PANE_HANDLE_LABELS.secondaryNav}
          value={() => ({
            min: WORKSPACE_SIDEBAR_MIN_WIDTH_PX,
            max: maxWidthPx(),
            now: widthPx(),
          })}
          onReset={resetWidth}
        />
        <ResizeHandleKeyBindings handleIndex={SIDEBAR_HANDLE_INDEX} onCommand={stepWidth} />
      </If>
    </ResizablePanel>
  );
}

/**
 * The collapsed sidebar's only affordance: a 4px (6px on Windows) strip that
 * expands on hover (a pointer) or press (keyboard, screen reader, terminal).
 * The shell lays it on its own left edge — where the collapsed panel was — so
 * it never takes a press meant for the main column: it is exactly the strip's
 * width.
 *
 * Why the shell draws it instead of the sidebar shrinking to 4px: nsh 0.4.0
 * lays a panel's children out nowhere once the app drives its `size` down to a
 * hairline inside a group of three or more panels (verified on the TUI host —
 * the panel keeps its space, its children get no layout, so a 4px strip would
 * be invisible and unreachable there). Hiding the panel and overlaying the
 * strip keeps the spec's 4–6px entry in every group size.
 */
export function SidebarCollapseStrip(props: {
  onExpand: () => void;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID ?? "sidebar-collapse-strip"}
      focusable
      role="button"
      accessibilityLabel="展开侧栏"
      onPress={() => props.onExpand()}
      onMouseEnter={() => props.onExpand()}
      // Hovered with a pointer it lifts to the hover wash, so the 4px target is
      // visible; pressed it arms (zcode's handle states).
      hoverStyle={{ backgroundColor: color.hover }}
      activeStyle={{ backgroundColor: color.glassStateArmed }}
      // A keyboard user must see where the focus is: this 4px strip is the only
      // way back to an expanded sidebar.
      focusStyle={focusRing()}
      style={[
        { alignItems: "center", justifyContent: "center", ...shellSurfaceStyle(resolveShellMaterial({ host: currentShellHost(), surface: "nav", version: platform.version })) },
        props.style ?? null,
      ]}
    >
      <If
        when={platform.idiom === "terminal"}
        else={
          /* A quiet grip mark: the strip is 4px wide, so it reads as a line. */
          <View
            style={{
              width: 2,
              height: 28,
              borderRadius: 1,
              borderCurve: "continuous",
              backgroundColor: color.mutedForeground,
              opacity: 0.6,
            }}
          />
        }
      >
        {/* In a terminal a view with no characters is not addressable at all
            (no cells to hit or to name by testID; verified on the TUI host), so
            the strip carries a real glyph there instead of the drawn grip. */}
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>›</Text>
      </If>
    </View>
  );
}

/** The panel radius the workspace chrome rounds its panels with (zcode:
 * Windows 6px, elsewhere 12px — `resolveWorkspaceShellPanelRadiusPx`). */
export const workspacePanelRadiusPx = () =>
  platform.os === "windows" ? kitRadius.sm : kitRadius.inset;

/** The resize indicator's inset from both ends of a boundary (radius + 4,
 * radius + 6 on Windows — `resolveWorkspaceShellResizeHandleInsetPx`). */
export const workspaceResizeHandleInsetPx = () =>
  workspacePanelRadiusPx() + (platform.os === "windows" ? 6 : 4);
