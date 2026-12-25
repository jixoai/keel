// L · Resizable — the kit's split primitives, thin wrappers over NSH's own
// `ResizablePanelGroup` / `ResizablePanel` (`nsh/base`), carrying the shell
// parameters the product spec fixed from the zcode reference:
//
//   | item                          | value                                  |
//   |-------------------------------|----------------------------------------|
//   | drag handle band (drawn)       | 4px (zcode `w-1`)                      |
//   | indicator line, hover/active…  | 0.5px (zcode `after:w-0.5`), fading    |
//   | cursor                         | `ew-resize`                            |
//   | keyboard step                  | 16px (arrows; Home/End to min/max)     |
//   | clamp                          | runtime, `maxRatio` of the group width |
//
// What NSH owns and this file does not: the drag itself runs in the core (frame
// by frame, no JS round trip), sizes are reported once a drag ends (`onResize`),
// and the native band is 9 points thick (more on touch screens) with the
// `adjustable` role, so screen readers can step it. The 4px band here is the
// *drawn* band inside NSH's native hit area — never a narrower target.
//
// Keyboard: NSH reports keys only to inputs and to app-level bindings, and a
// handle cannot tell that the arrows are meant for it, so the kit does what the
// reference app does by hand: the band is focusable and tracks its own focus
// (the group publishes the focused handle's index through
// `ResizableFocusedHandle`), and the panel's owner binds arrows/Home/End with
// `ResizeHandleKeyBindings` while its own handle is focused. Only the owner
// knows the panel's min/max and what to persist.
//
// Platform notes (the blocks below reference these):
//   · terminal (`platform.idiom === "terminal"`): the host draws the boundary
//     itself (a cell-wide divider) and does not lay out `renderHandle`'s content
//     or `handleStyle` at all (verified on the TUI host), and there is no pointer
//     hover, so `state === "hovered"` never arrives; the handle is reached by the
//     native handle's own name (`handleAccessibilityLabel`) and role
//     (`adjustable`), not by the drawn band.
//   · web/desktop: full fidelity — pointer hover, focus, the resize cursor.
import type { JSX, Signal, StyleProp, ViewRef, ViewStyle } from "nsh";
import type { MacOSProps } from "nsh/types";
import { context, effect, keymap, platform, signal, View } from "nsh";
import type { ResizeHandleContext } from "nsh/base";
import {
  ResizablePanel as NshResizablePanel,
  ResizablePanelGroup as NshResizablePanelGroup,
} from "nsh/base";
import { alpha, color, motion, useMotion } from "../tokens";
import { focusRing } from "../components/styles";

/** The layout width one splitter boundary takes (its 9pt hit area overlays the
 * panels; the band itself is 1px in the flow). */
export const PANE_SEPARATOR_LAYOUT_PX = 1;
/** The drawn band, in points. zcode's handle is `w-1` (4px). */
export const RESIZE_HANDLE_BAND_PX = 4;
/** The in-flow width one boundary takes on this host. A terminal does not lay
 * out `handleStyle`, so NSH's native 9pt handle itself sits in the flow; it
 * measures 8px between panels. Web/desktop keep the 1px band. */
export function paneSeparatorLayoutPx(): number {
  return platform.idiom === "terminal" ? 8 : PANE_SEPARATOR_LAYOUT_PX;
}
/** The indicator hairline shown while hovered/pressed/dragged/focused. */
export const RESIZE_HANDLE_INDICATOR_PX = 0.5;
/** The interactive splitter grip's width: a pointer target just inside the
 * pane, beside the native band it resizes. */
export const RESIZE_HANDLE_GRIP_PX = 8;
/** The grip's inset from the pane edge: the native band's hit area overlays
 * half of the 9pt band inside each pane, so the grip starts past it. */
export const RESIZE_HANDLE_GRIP_INSET_PX = 5;
/** The grip's pointer/touch slop beyond its 8px face (24px total): enough to
 * reach it without aiming at the native band, without covering pane content. */
export const RESIZE_HANDLE_GRIP_HIT_SLOP_PX = 8;
/** One arrow-key step, in points (zcode's sidebar step). */
export const RESIZE_HANDLE_KEYBOARD_STEP_PX = 16;
/** One coarse step (Shift+arrow), in points: four keyboard steps. */
export const RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX = 64;
/** One fine step (Alt/Option+arrow), in points: a quarter keyboard step. */
export const RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX = 4;

/** A handle's keyboard command, in the axis' own terms. */
export type ResizeHandleCommand =
  | "decrease"
  | "increase"
  | "min"
  | "max"
  | "decreaseCoarse"
  | "increaseCoarse"
  | "decreaseFine"
  | "increaseFine";

/** The signed points a step command moves; `null` for min/max (the owner
 * resolves those against the column's clamps). */
export function resizeHandleStepPx(command: ResizeHandleCommand): number | null {
  switch (command) {
    case "decrease":
      return -RESIZE_HANDLE_KEYBOARD_STEP_PX;
    case "increase":
      return RESIZE_HANDLE_KEYBOARD_STEP_PX;
    case "decreaseCoarse":
      return -RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX;
    case "increaseCoarse":
      return RESIZE_HANDLE_KEYBOARD_COARSE_STEP_PX;
    case "decreaseFine":
      return -RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX;
    case "increaseFine":
      return RESIZE_HANDLE_KEYBOARD_FINE_STEP_PX;
    default:
      return null;
  }
}

/** When the last handle drag ended, in `Date.now()` terms (0 = never). A
 * module value, not a signal: it is only read inside event handlers, and making
 * it reactive would re-run every panel's report for one drag. */
let lastHandleDragAt = 0;
let handleWasDragging = false;
function recordHandleState(state: string) {
  if (state === "dragging") {
    handleWasDragging = true;
    lastHandleDragAt = Date.now();
    return;
  }
  if (handleWasDragging) {
    handleWasDragging = false;
    lastHandleDragAt = Date.now();
  }
}
/**
 * Whether the `onResize` a panel just received is the end of a pointer drag.
 * NSH also reports the sizes a group resize squeezed panels to, and those must
 * never be stored as the reader's choice.
 *
 * Non-consuming on purpose: one drag report reaches every panel in the group
 * (the dragged column and its fixed neighbours). A consuming latch would let
 * the first fixed neighbour swallow it and leave the dragged column
 * unpersisted — exactly the stale value the review found. A panel additionally
 * checks that its own size moved, so a fixed neighbour never rewrites its
 * width. The window is short (a quarter second): the report follows the release
 * immediately, and a viewport resize after it is the shell policy's move, not
 * the reader's.
 */
export function handleDragJustEnded(maxAgeMs: number = 250): boolean {
  // Still dragging covers hosts where the release and `onResize` are not
  // ordered with the state change; the timestamp covers the normal case.
  return handleWasDragging || (lastHandleDragAt > 0 && Date.now() - lastHandleDragAt <= maxAgeMs);
}

/** What a splitter reports as its accessible value: the column's width. */
export interface ResizeHandleValue {
  min: number;
  max: number;
  now: number;
}

/** The group's own width, measured from its layout — 0 until the first layout
 * pass. A panel reads it to clamp a `maxRatio` at runtime. */
export const ResizableGroupWidth = context<number>(0);

/** The index of the handle the user is on (a boundary, after the `index`th
 * visible panel), or `null`. NSH's handle owns focus and keys but does not
 * report either, so the kit's band publishes the focus half here. */
const orphanFocusedHandle = signal<number | null>(null);
export const ResizableFocusedHandle = context<Signal<number | null>>(orphanFocusedHandle);

export interface KitResizablePanelGroupProps {
  axis?: "horizontal" | "vertical";
  /** No drags: the handles stay where they are. */
  disabled?: boolean;
  /** How far the indicator is inset from both ends of the boundary, in points
   * (zcode: the panel radius + 4; +6 on Windows). */
  handleInsetPx?: number;
  /** What screen readers say for each handle: what it resizes. */
  handleAccessibilityLabel?: string;
  /** A drag of a handle ended: every visible panel's size, in order. */
  onResize?: (event: { sizes: number[] }) => void;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  children?: JSX.Element;
}

/** A row (or column) of panels with draggable boundaries between them. */
export function ResizablePanelGroup(props: KitResizablePanelGroupProps) {
  // Read in JSX only, so the body stays a once-only script.
  const widthPx = signal(0);
  const focusedHandleIndex = signal<number | null>(null);

  return (
    <NshResizablePanelGroup
      axis={props.axis ?? "horizontal"}
      disabled={props.disabled}
      testID={props.testID}
      // A split fills its parent (NSH's default) and never lets a panel's
      // minimum push the group wider.
      style={[{ flex: 1, minWidth: 0, minHeight: 0 }, props.style ?? null]}
      onLayout={(event) => widthPx.set(event.bounds.size.width)}
      onResize={props.onResize}
      handleAccessibilityLabel={props.handleAccessibilityLabel}
      // The indicator is the part the app draws, 1 point across by default:
      // widen it to the spec's 4px band so the drawn band (and the terminal's
      // divider glyph) have room inside the native hit area.
      handleStyle={
        props.axis === "vertical"
          ? { height: RESIZE_HANDLE_BAND_PX, width: "100%", backgroundColor: "transparent" }
          : { width: RESIZE_HANDLE_BAND_PX, height: "100%", backgroundColor: "transparent" }
      }
      renderHandle={(handle: ResizeHandleContext) => (
        <ResizeHandleBand handle={handle} insetPx={props.handleInsetPx ?? 0} />
      )}
    >
      <ResizableGroupWidth.Provider value={widthPx()}>
        <ResizableFocusedHandle.Provider value={focusedHandleIndex}>
          {props.children}
        </ResizableFocusedHandle.Provider>
      </ResizableGroupWidth.Provider>
    </NshResizablePanelGroup>
  );
}

/** The drawn band + indicator inside NSH's own handle band.
 *
 * Visual only: the drag is the native handle's, and the column's accessible
 * control is `ResizePaneGrip` inside the pane next to this band. NSH 0.9.0's
 * web runtime rebuilds a dragged handle without its `renderHandle` content, so
 * anything a user must reach (focus, value, reset) lives in the pane, not here.
 */
function ResizeHandleBand(props: {
  handle: ResizeHandleContext;
  insetPx: number;
}) {
  // Feedback is opacity/transform only, on the tokens' durations and curve;
  // the width itself is the core's to move, so nothing here transitions it.
  const feedback = useMotion();
  effect(() => {
    // "dragging" arrives when the gesture starts; the end is the state leaving
    // it. `onResize` follows the release, so the panels read the end marker.
    recordHandleState(props.handle.state);
  });
  // Owner feedback (v0.17): a splitter that is invisible until the pointer is
  // already on it is not discoverable. The idle hairline is a quiet but real
  // affordance; hover/press/drag/focus lift it to the foreground ink and the
  // band's own wash. The cursor is the native band's, set on both the band and
  // the grip, so it changes before the pointer reaches the 1px line.
  const active = () => props.handle.state !== "idle";
  return (
    <View
      testID={`pane-divider-${props.handle.index}`}
      style={{
        width: props.handle.axis === "horizontal" ? RESIZE_HANDLE_BAND_PX : "100%",
        height: props.handle.axis === "horizontal" ? "100%" : RESIZE_HANDLE_BAND_PX,
        alignItems: "center",
        justifyContent: "center",
        cursor: props.handle.axis === "horizontal" ? "ew-resize" : "ns-resize",
      }}
      hoverStyle={{ backgroundColor: alpha(color.foreground, 0.08) }}
      activeStyle={{ backgroundColor: alpha(color.foreground, 0.14) }}
    >
      <View
        style={{
          width: props.handle.axis === "horizontal" ? RESIZE_HANDLE_INDICATOR_PX : "100%",
          height: props.handle.axis === "horizontal" ? "100%" : RESIZE_HANDLE_INDICATOR_PX,
          marginVertical: props.handle.axis === "horizontal" ? props.insetPx : 0,
          marginHorizontal: props.handle.axis === "horizontal" ? 0 : props.insetPx,
          borderRadius: RESIZE_HANDLE_INDICATOR_PX,
          borderCurve: "continuous",
          backgroundColor: active() ? color.foreground : alpha(color.mutedForeground, 0.35),
          // The idle hairline is visible (discoverable); hover, press, drag
          // and keyboard focus lift it to a high-contrast line.
          opacity: active() ? 1 : 0.7,
          ...(feedback.transition("opacity", motion.fast) as ViewStyle),
        }}
      />
    </View>
  );
}

/**
 * One column's splitter as an interactive control: a focusable strip inside
 * the pane, next to the native band it resizes. It publishes which handle the
 * keyboard is on (so the pane's arrow bindings fire), names the column, and
 * carries the value screen readers read (`aria-valuenow` on the web's range
 * role). A double click/tap resets the column; a press focuses it, so the
 * arrows work right after the click.
 *
 * It is inside the pane rather than in `renderHandle` because NSH 0.9.0's web
 * runtime rebuilds a dragged handle without its rendered content: the pane's
 * own child survives every drag.
 */
export function ResizePaneGrip(props: {
  /** The boundary's handle index (the boundary after the index-th panel). A
   * getter, because the index shifts when a column before it hides: a frozen
   * number makes the grip focus the wrong boundary after a breakpoint trip. */
  handleIndex: number | (() => number);
  /** Which edge of the pane the boundary is on. */
  side: "start" | "end";
  /** What screen readers say: the column this resizes. */
  label: string;
  /** The value `aria-valuenow` reads. A getter, so it follows drags, keys and
   * resets: a frozen object left `aria-valuenow` at the mounted width. */
  value: ResizeHandleValue | (() => ResizeHandleValue);
  /** The keyboard took the focus (the pane's bindings follow it). */
  onFocus?: () => void;
  onBlur?: () => void;
  /** A double click / double tap: reset the column. */
  onReset: () => void;
}) {
  const focusedHandle = ResizableFocusedHandle();
  const feedback = useMotion();
  const indexOf = () => (typeof props.handleIndex === "function" ? props.handleIndex() : props.handleIndex);
  const valueOf = () => (typeof props.value === "function" ? props.value() : props.value);
  let self: ViewRef | null = null;
  return (
    <View
      ref={(node) => {
        self = node;
      }}
      testID={`pane-grip-${indexOf()}`}
      focusable
      role="adjustable"
      accessibilityLabel={props.label}
      accessibilityValue={valueOf()}
      onFocus={() => {
        focusedHandle.set(indexOf());
        props.onFocus?.();
      }}
      onBlur={() => {
        if (focusedHandle() === indexOf()) focusedHandle.set(null);
        props.onBlur?.();
      }}
      onPress={(event) => {
        // Focus on a press (a pointer user's first click then steps with the
        // arrows), and a double click/tap resets the column.
        self?.focus();
        if (event.clickCount >= 2) props.onReset();
      }}
      activeStyle={feedback.active(1, 0.7)}
      hoverStyle={{ backgroundColor: alpha(color.foreground, 0.16) }}
      focusStyle={focusRing()}
      // The visible grip is 8px; the pointer/touch target is 24px (8px of
      // slop on either side). NSH's native band beside it is the drag target
      // and grows on touch screens; the cluster stays under WCAG 2.5.5's
      // 44px, a documented precision-control exception (splitters are
      // continuous controls, and the keyboard path is the accessible one).
      hitSlop={{ left: RESIZE_HANDLE_GRIP_HIT_SLOP_PX, right: RESIZE_HANDLE_GRIP_HIT_SLOP_PX, top: 0, bottom: 0 }}
      style={{
        position: "absolute",
        top: 0,
        bottom: 0,
        [props.side === "start" ? "right" : "left"]: RESIZE_HANDLE_GRIP_INSET_PX,
        width: RESIZE_HANDLE_GRIP_PX,
        cursor: "ew-resize",
        ...(feedback.transition("opacity") as ViewStyle),
      }}
    />
  );
}

/**
 * Arrow / Home / End bindings for one handle, alive only while that handle has
 * the focus: a binding made while a component renders is removed with the
 * component. Render it from the panel's owner, next to the panel:
 *
 * ```tsx
 * <ResizeHandleKeyBindings handleIndex={0} onCommand={(c) => stepSidebar(c)} />
 * ```
 *
 * The modifiers are the coarse and fine steps (`Shift` = 64px, `Alt` = 4px);
 * the platform hands a modified keystroke to the app only while it is bound,
 * so all four forms have to be bound here.
 */
export function ResizeHandleKeyBindings(props: {
  /** The handle's index: the boundary after the `index`th visible panel. A
   * getter, because hiding a column before it renumbers the boundary. */
  handleIndex: number | (() => number);
  onCommand: (command: ResizeHandleCommand) => void;
  /** The splitter's axis: which arrow pair moves it (horizontal by default). */
  axis?: "horizontal" | "vertical";
  /** An end-side column (the right rail): ← grows it and → shrinks it, because
   * the arrow moves the boundary the reader sees, not the pane's number. */
  invert?: boolean;
}) {
  const indexOf = () => (typeof props.handleIndex === "function" ? props.handleIndex() : props.handleIndex);
  return (
    <If when={ResizableFocusedHandle()() === indexOf()}>
      <ResizeHandleKeyScope
        axis={props.axis ?? "horizontal"}
        invert={props.invert ?? false}
        onCommand={props.onCommand}
      />
    </If>
  );
}

/** The bindings themselves, made only while its handle is focused. */
function ResizeHandleKeyScope(props: {
  axis: "horizontal" | "vertical";
  invert: boolean;
  onCommand: (command: ResizeHandleCommand) => void;
}) {
  const horizontal = props.axis === "horizontal";
  // The first arrow of each pair moves the boundary toward the start of the
  // axis; for an end-side pane that grows it, so the pane commands swap.
  const [towardStart, towardEnd] = props.invert
    ? (["increase", "decrease"] as const)
    : (["decrease", "increase"] as const);
  const [coarseStart, coarseEnd] = props.invert
    ? (["increaseCoarse", "decreaseCoarse"] as const)
    : (["decreaseCoarse", "increaseCoarse"] as const);
  const [fineStart, fineEnd] = props.invert
    ? (["increaseFine", "decreaseFine"] as const)
    : (["decreaseFine", "increaseFine"] as const);
  keymap.bind(
    horizontal
      ? {
          left: () => props.onCommand(towardStart),
          right: () => props.onCommand(towardEnd),
          "shift+left": () => props.onCommand(coarseStart),
          "shift+right": () => props.onCommand(coarseEnd),
          "alt+left": () => props.onCommand(fineStart),
          "alt+right": () => props.onCommand(fineEnd),
          home: () => props.onCommand("min"),
          end: () => props.onCommand("max"),
        }
      : {
          up: () => props.onCommand(towardStart),
          down: () => props.onCommand(towardEnd),
          "shift+up": () => props.onCommand(coarseStart),
          "shift+down": () => props.onCommand(coarseEnd),
          "alt+up": () => props.onCommand(fineStart),
          "alt+down": () => props.onCommand(fineEnd),
          home: () => props.onCommand("min"),
          end: () => props.onCommand("max"),
        },
    // A text input keeps its own keys (Home, arrows): a splitter binding must
    // never swallow them while the reader is editing.
    { repeat: true, when: "notEditing" },
  );
  return null;
}

export interface KitResizablePanelProps {
  /** The size it wants along the axis, in points (within its range). */
  size?: number | null;
  minSize?: number;
  /** A size ceiling in points (NSH's native prop). */
  maxSize?: number | null;
  /** A ceiling as a share of the group's measured width: zcode's sidebar max is
   * 50%, the side pane's 65%. Whichever of `maxSize` / `maxRatio` is smaller
   * wins; the ratio is ignored until the group has been laid out once. */
  maxRatio?: number;
  /** Keeps its size when the group grows or shrinks (a sidebar). */
  fixed?: boolean;
  /** A hidden panel takes no space and gives the others its share. */
  visible?: boolean;
  onResize?: (event: { size: number }) => void;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  children?: JSX.Element;
  /** The panel's macOS material (`macos={{ backdrop }}`), forwarded to the
   * native panel. A panel is a host view like any other, and issue #381's
   * vibrancy path needs the prop on the panel itself. */
  macos?: MacOSProps;
}

/** One panel of a `ResizablePanelGroup`. */
export function ResizablePanel(props: KitResizablePanelProps) {
  return (
    <NshResizablePanel
      macos={props.macos}
      size={props.size ?? null}
      minSize={props.minSize}
      maxSize={clampMaxSize(props.maxSize, props.maxRatio, ResizableGroupWidth())}
      fixed={props.fixed}
      visible={props.visible}
      onResize={props.onResize}
      testID={props.testID}
      style={[{ overflow: "hidden" }, props.style ?? null]}
    >
      {props.children}
    </NshResizablePanel>
  );
}

/** The smaller of the point ceiling and the ratio of the measured width. */
export function clampMaxSize(
  maxSize: number | null | undefined,
  maxRatio: number | undefined,
  groupWidthPx: number,
): number | null {
  const ratioMax =
    maxRatio !== undefined && groupWidthPx > 0 ? Math.round(groupWidthPx * maxRatio) : null;
  if (ratioMax === null) return maxSize ?? null;
  if (maxSize === null || maxSize === undefined) return ratioMax;
  return Math.min(maxSize, ratioMax);
}
