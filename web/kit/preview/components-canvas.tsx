import { Clipboard, ErrorBoundary, Scroll, Text, UrlScheme, View, cleanup, effect, keymap, setColorScheme, signal, windowSize, type JSX, type ViewRef } from "nsh";
import { Button } from "../../src/ui/kit/components/button";
import { Input } from "../../src/ui/kit/components/input";
import { Select } from "../../src/ui/kit/components/select";
import { alpha, color, radius, space, typeScale, weight } from "../../src/ui/kit/tokens";
import { kitComponents } from "../kit-registry.generated";
import { previewComponents } from "./preview-registry.generated";
import { COMPONENTS_MANIFEST, PREVIEW_SECTIONS, PREVIEW_SOURCE_LABELS, type PreviewEntry, type PreviewSection } from "./preview-manifest";
import { weightRegistry } from "../../src/weights/registry";
import { KIT_GROUPS, PREVIEW_STATES } from "../kit-manifest";
import { CANVAS_CARD_STEP_KEYS, cardStepIndex } from "./canvas-card-step";
import {
  PREVIEW_OVERLAY_NAMES,
  PREVIEW_OVERLAY_QUERY_PARAM,
  isPreviewOverlayName,
  overlayControlOpen,
  overlayControlState,
  overlayUrlFor,
  parseOverlayControl,
  setOverlayControlState,
  type PreviewOverlayControl,
  type PreviewOverlayName,
  type PreviewOverlayState,
} from "./overlay-control";
import { holdPreviewLayerWhile, previewLayerOpen, watchPreviewLayersEffect } from "./preview-layer";

export { CANVAS_CARD_STEP_KEYS, cardStepIndex } from "./canvas-card-step";

/** Anchored popups whose native anchor coordinates are measured against layout space; the transformed canvas would misplace them, so their live preview runs in the untransformed bay. */
const ANCHORED_POPUP_BAY_NAMES: readonly PreviewOverlayName[] = ["Popover", "DropdownMenu", "ContextMenu", "Tooltip", "Toast", "Select", "Combobox", "Command"];
const isAnchoredPopupBay = (id: string) => (ANCHORED_POPUP_BAY_NAMES as readonly string[]).includes(id);
/** Modal overlays whose preview now opens inside a positioned canvas card (`layer="container"`). */
const MODAL_OVERLAY_NAMES: readonly PreviewOverlayName[] = ["Dialog", "AlertDialog", "Sheet"];
const isModalOverlay = (id: string): id is PreviewOverlayName => (MODAL_OVERLAY_NAMES as readonly string[]).includes(id);

/** Preview-local canvas scheme: `?theme=light` opts into the light tokens; every other URL keeps the default dark scheme. Never reads or writes production appearance storage. */
export const canvasSchemeFromSearch = (search: string): "dark" | "light" => new URLSearchParams(search).get("theme") === "light" ? "light" : "dark";

export type Camera = { scale: number; panX: number; panY: number };
export type CanvasSize = { width: number; height: number };
export type CanvasGroup = { id: string; label: string; section: PreviewSection };
/** Pages and Composites are canvas rows of their own; Components keeps the
 * kit's six groups inside its section. The order is the review order. */
export const CANVAS_GROUPS: readonly CanvasGroup[] = [
  ...PREVIEW_SECTIONS.filter((section) => section.id !== "components").map((section) => ({ id: section.id, label: section.label, section: section.id })),
  ...KIT_GROUPS.map((group) => ({ id: group.id, label: group.label, section: "components" as const })),
];
/** The one section→row mapping: page entries use their section id, kit entries
 * use their kit group, preview/composite entries use their section id. */
export const entryGroup = (entry: PreviewEntry): string => entry.section === "components" ? entry.group : entry.section;
export const canvasGroupLabel = (id: string): string => CANVAS_GROUPS.find((group) => group.id === id)?.label ?? id;
export const entriesInCanvasGroup = (id: string): PreviewEntry[] => COMPONENTS_MANIFEST.filter((entry) => entryGroup(entry) === id);
/** Finite first-pass world bounds derived from all eight fixed group rows and world-grid widths. Actual host-measured card geometry remains UNCOVERED. */
export const CANVAS_WORLD_BOUNDS = { width: 1600, height: 8 * 480 } as const;
/** Canvas card body cap: a card taller than this scrolls inside its own bounded viewport (the card is not clipped by the world). */
export const CANVAS_CARD_BODY_MAX_HEIGHT = 420;
export const CANVAS_WORLD_MEASUREMENT = "UNCOVERED: NSH canvas card/world layout geometry has not been measured in a packaged host";
/** Keep a focused card's heading edge this far inside the viewport when it is wider/taller than one screen. This is a maximum gutter, not a minimum: a card that fits the viewport is centered with whatever symmetric gutter the leftover space allows. */
export const CANVAS_FOCUS_INSET = space.lg;
/** The viewport inset Fit must leave on every axis it can (design: "Fit with a 32 CSS-pixel viewport inset"). */
export const CANVAS_FIT_INSET = 32;
/** The lowest scale a camera may reach before Fit's own bounds ask for less. Fit uses `min(0.1, fitScale)`, so a narrow viewport is not forced up to 0.1 and stripped of its 32px inset. */
export const CANVAS_ZOOM_FLOOR = 0.1;
/** The transform wrapper's declared top/left inset inside the viewport (its layout origin, `space.lg`). The measured `onLayout` frame wins at runtime; this constant only mirrors the style. */
export const CANVAS_CAMERA_ORIGIN = { x: space.lg, y: space.lg } as const;
/** At a clamped world edge at least a quarter of the scaled world stays inside the viewport. */
export const CANVAS_PAN_REVEAL_RATIO = 0.25;
/** ...but never require more than half the viewport: on a huge world the edge stops at the viewport center. */
export const CANVAS_PAN_REVEAL_VIEW_RATIO = 0.5;
/** One wheel notch's scale factor. In and out are exact reciprocals (`/x` on the way out), so a round trip restores the camera instead of drifting by 1/0.9 ≈ 1.111 per pair. */
export const CANVAS_WHEEL_ZOOM = 1.1;
export const clampScale = (scale: number, min: number, max = 2) => Math.min(max, Math.max(min, scale));
/** The persistent 32 CSS px Fit inset, per axis: the scale that leaves exactly that inset on the tighter axis. Axes too small to hold the inset cannot drive the fit (they keep the 0 gutter instead of collapsing the scale to 0). */
export const fitScale = (world: CanvasSize, viewport: CanvasSize, inset = CANVAS_FIT_INSET) => {
  const axis = (available: number, size: number) => available > 0 ? available / Math.max(1, size) : null;
  const candidates = [axis(viewport.width - inset * 2, world.width), axis(viewport.height - inset * 2, world.height)].filter((value): value is number => value !== null);
  return candidates.length ? Math.min(...candidates) : 0;
};
/** Zoom limits are `[min(0.1, fitScale), 2]`: on a viewport whose Fit already sits below the 0.1 floor, the floor follows Fit instead of rejecting it (a − click must not zoom *in* from the settled overview). */
export const zoomFloor = (world: CanvasSize, viewport: CanvasSize) => Math.min(CANVAS_ZOOM_FLOOR, fitScale(world, viewport));
/** Zoom around `anchor` (a point in the untransformed viewport, as wheel `position` and button centers are): the world point under it stays under it. The wrapper's own `origin` inset must come out of both sides, or every scale change shifts the content by `origin * (nextScale / scale - 1)`. */
export const zoomAt = (camera: Camera, nextScale: number, anchor: { x: number; y: number }, origin: { x: number; y: number } = CANVAS_CAMERA_ORIGIN, floor = CANVAS_ZOOM_FLOOR): Camera => {
  const scale = clampScale(nextScale, floor);
  const worldX = (anchor.x - origin.x - camera.panX) / camera.scale;
  const worldY = (anchor.y - origin.y - camera.panY) / camera.scale;
  return { scale, panX: anchor.x - origin.x - worldX * scale, panY: anchor.y - origin.y - worldY * scale };
};
/**
 * Bound the camera against the measured (or declared) world and viewport, per axis.
 * - A world that fits on an axis (`scaled <= viewport`) is centered on that axis, origin included.
 * - A larger world keeps at least `min(scaled * 0.25, view / 2)` of itself inside the viewport at both extremes: a quarter of the content, capped so a huge world's edge stops at the viewport center (half the viewport remains content).
 * A deliberate edge clamp is the only case where an anchor may drift beyond tolerance; callers report it instead of claiming an exact anchor.
 */
export const clampCamera = (camera: Camera, world: CanvasSize, viewport: CanvasSize, origin: { x: number; y: number } = CANVAS_CAMERA_ORIGIN): Camera => {
  const axis = (pan: number, view: number, size: number, inset: number) => {
    if (!(size > 0) || !(view > 0) || !(camera.scale > 0)) return pan;
    const scaled = size * camera.scale;
    if (scaled <= view) return (view - scaled) / 2 - inset;
    const reveal = Math.min(scaled * CANVAS_PAN_REVEAL_RATIO, view * CANVAS_PAN_REVEAL_VIEW_RATIO);
    // pan where the world's end is `reveal` past the viewport start; pan where its start is `reveal` before the viewport end.
    return Math.min(view - reveal - inset, Math.max(reveal - scaled - inset, pan));
  };
  return { scale: camera.scale, panX: axis(camera.panX, viewport.width, world.width, origin.x), panY: axis(camera.panY, viewport.height, world.height, origin.y) };
};
/**
 * Fit the measured world inside the viewport with a 32 CSS px inset, centered on the measured wrapper origin rather than treating pan as viewport coordinates.
 * `scale = min(0.1, fitScale)` (design's zoom lower bound): on a narrow viewport Fit is allowed below the usual 0.1 floor so it keeps the normative 32 px inset instead of being clamped up and losing it.
 * An axis the world cannot be inset into (the world is smaller than the viewport on that axis) is centered by `clampCamera`, as design requires.
 */
export const fitCamera = (world: CanvasSize, viewport: CanvasSize, origin: { x: number; y: number } = CANVAS_CAMERA_ORIGIN, inset = CANVAS_FIT_INSET): Camera => {
  const fitted = fitScale(world, viewport, inset);
  // The 0.1 floor only applies when Fit can actually clear it; a viewport too small to hold the inset at all keeps the previous floor rather than a zero scale.
  const scale = fitted > 0 ? clampScale(fitted, zoomFloor(world, viewport)) : CANVAS_ZOOM_FLOOR;
  return clampCamera({ scale, panX: (viewport.width - world.width * scale) / 2 - origin.x, panY: (viewport.height - world.height * scale) / 2 - origin.y }, world, viewport, origin);
};
/**
 * Where a focused card's top-left edge sits inside the viewport, and whether that is a deliberate clamp.
 * A card that fits the viewport is centered exactly. `CANVAS_FOCUS_INSET` is a *maximum* gutter, never a floor: at 375 a 360 card cannot hold 12 px on both sides, so it keeps the symmetric 7.5 px the leftover space allows and its center lands on the viewport center (the old `max(inset, …)` floor pushed it to left=12 and 4.5 px off center).
 * A card larger than the viewport is unchanged: its heading edge stays `CANVAS_FOCUS_INSET` inside and the rest is an explicit drag target.
 */
export const focusOffset = (viewportExtent: number, cardExtent: number): { position: number; clamped: boolean } =>
  cardExtent <= viewportExtent
    ? { position: (viewportExtent - cardExtent) / 2, clamped: false }
    : { position: CANVAS_FOCUS_INSET, clamped: true };
/** The next scale for a plain modifier wheel: reciprocal in/out factors, clamped to the declared zoom bounds. */
export const wheelScale = (scale: number, deltaY: number, floor = CANVAS_ZOOM_FLOOR) => clampScale(deltaY < 0 ? scale * CANVAS_WHEEL_ZOOM : scale / CANVAS_WHEEL_ZOOM, floor);

export type Point = { x: number; y: number };

/** A trackpad pinch (`onPinch`): `delta` is the host's fractional scale change for this step, so `1 + delta` is this step's distance ratio. The pinch's own position is the two-touch centroid, and it must stay on the same world point. */
export const pinchAt = (camera: Camera, delta: number, anchor: Point, world: CanvasSize, viewport: CanvasSize, origin: Point = CANVAS_CAMERA_ORIGIN): Camera => {
  const floor = zoomFloor(world, viewport);
  return clampCamera(zoomAt(camera, clampScale(camera.scale * (1 + delta), floor), anchor, origin, floor), world, viewport, origin);
};

/**
 * A two-finger touch pinch, from the responder's own touch samples: the world point under the start centroid (`from`) must land under the current centroid (`to`), scaled by the touches' distance ratio.
 * `start` is the camera when the gesture began, so an intermediate frame never accumulates rounding.
 */
export const pinchTouches = (start: Camera, ratio: number, from: Point, to: Point, world: CanvasSize, viewport: CanvasSize, origin: Point = CANVAS_CAMERA_ORIGIN): Camera => {
  const floor = zoomFloor(world, viewport);
  const zoomed = zoomAt(start, clampScale(start.scale * ratio, floor), from, origin, floor);
  return clampCamera({ scale: zoomed.scale, panX: zoomed.panX + (to.x - from.x), panY: zoomed.panY + (to.y - from.y) }, world, viewport, origin);
};

/**
 * Resize preservation: the world point that sat under the old viewport center must sit under the new center at the same scale.
 * `center` is the preserved world point; `clamped` flags an axis where the finite world edge moved it (the only case where the center may drift).
 */
export const resizeCamera = (camera: Camera, previous: CanvasSize, next: CanvasSize, world: CanvasSize, origin: Point = CANVAS_CAMERA_ORIGIN): { camera: Camera; center: Point; clamped: { x: boolean; y: boolean } } => {
  if (!(camera.scale > 0) || !(previous.width > 0) || !(previous.height > 0)) return { camera, center: { x: 0, y: 0 }, clamped: { x: false, y: false } };
  const center = { x: (previous.width / 2 - origin.x - camera.panX) / camera.scale, y: (previous.height / 2 - origin.y - camera.panY) / camera.scale };
  const desired = { scale: camera.scale, panX: next.width / 2 - origin.x - center.x * camera.scale, panY: next.height / 2 - origin.y - center.y * camera.scale };
  const bounded = clampCamera(desired, world, next, origin);
  return { camera: bounded, center, clamped: { x: Math.abs(bounded.panX - desired.panX) > 0.5, y: Math.abs(bounded.panY - desired.panY) > 0.5 } };
};

const unsupported = (entry: PreviewEntry, reason: string) => <View style={{ padding: space.lg, gap: space.xs, borderWidth: 1, borderColor: color.warning, borderRadius: radius.md }}><Text style={{ color: color.warning, fontWeight: weight.semibold }}>{entry.id} · BLOCKED</Text><Text style={{ color: color.mutedForeground }}>{reason}</Text></View>;

type PreviewComponent = (props: Record<string, unknown>) => JSX.Element;

/**
 * One-shot renderer failure injection for the card-local error/retry evidence run (`?failCard=<id>`).
 * The first attempt for that card throws inside its ErrorBoundary; the retry renders normally.
 */
let injectedFailureConsumed = false;
const consumeInjectedFailure = (entryId: string) => {
  if (injectedFailureConsumed) return;
  let failCard: string | null = null;
  try { failCard = new URL(UrlScheme.url() ?? "", "http://local").searchParams.get("failCard"); } catch { failCard = null; }
  if (failCard === entryId) {
    injectedFailureConsumed = true;
    throw new Error(`injected card renderer failure (${entryId})`);
  }
};

/** Preview-local controlled state for the Button demo: pressing the real Button increments a visible readout. */
function PreviewButton(props: { Component: PreviewComponent; scenarioProps: Record<string, unknown> }) {
  const Component = props.Component;
  const presses = signal(0);
  return <View style={{ gap: space.xs, alignItems: "flex-start" }}>
    <Component {...props.scenarioProps} testID="canvas-button-demo" onPress={() => presses.set(presses() + 1)} />
    <Text testID="canvas-button-presses" style={{ color: color.mutedForeground }}>{`按下 ${presses()} 次`}</Text>
  </View>;
}

/** Preview-local controlled state for the Checkbox demo: pressing the real control flips its checked state. */
function PreviewCheckbox(props: { Component: PreviewComponent; scenarioProps: Record<string, unknown> }) {
  const Component = props.Component;
  const checked = signal(false);
  return <View style={{ alignItems: "flex-start" }}>
    <Component {...props.scenarioProps} testID="canvas-checkbox-demo" checked={checked()} onChange={(next: boolean) => checked.set(next)} />
  </View>;
}

/** Preview-local controlled state for the Switch demo: pressing the real control flips its checked state. */
function PreviewSwitch(props: { Component: PreviewComponent; scenarioProps: Record<string, unknown> }) {
  const Component = props.Component;
  const checked = signal(false);
  return <View style={{ alignItems: "flex-start" }}>
    <Component {...props.scenarioProps} testID="canvas-switch-demo" checked={checked()} onChange={(next: boolean) => checked.set(next)} />
  </View>;
}

type OverlayOpenGetter = () => boolean | undefined;

/** Preview-local controlled state for the Select demo: choosing an option updates the trigger title. In the transformed canvas an anchored popup is requested in the untransformed bay instead of opening at the wrong coordinates. */
function PreviewSelect(props: { entryId: string; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void }) {
  const Component = props.Component;
  const initial = typeof props.scenarioProps.value === "string" ? props.scenarioProps.value : null;
  const selected = signal<string | null>(initial);
  return <View style={{ alignItems: "stretch" }}>
    <Component
      {...props.scenarioProps}
      open={props.anchoredRequest ? false : props.overlayOpen?.()}
      onOpenChange={(open: boolean) => { if (props.anchoredRequest && open) props.anchoredRequest(props.entryId); }}
      testID="canvas-select-demo"
      value={selected()}
      onChange={(value: string | null) => selected.set(value)}
    />
  </View>;
}

/** Preview-local controlled state for the Combobox demo: selecting items toggles the visible value. */
function PreviewCombobox(props: { entryId: string; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void }) {
  const Component = props.Component;
  const initial = Array.isArray(props.scenarioProps.value) ? [...props.scenarioProps.value] as string[] : [];
  const selected = signal<string[]>(initial);
  const scenarioProps = { ...props.scenarioProps };
  delete scenarioProps.value;
  return <View style={{ alignItems: "stretch" }}>
    <Component
      {...scenarioProps}
      open={props.anchoredRequest ? false : props.overlayOpen?.()}
      onOpenChange={(event: { open: boolean }) => { if (props.anchoredRequest && event.open) props.anchoredRequest(props.entryId); }}
      value={selected()}
      onChange={(values: string[]) => selected.set(values)}
    />
  </View>;
}

/** Preview-only ScrollArea demo with enough rows to make the real nested Scroll scroll under the transformed camera. */
function PreviewScrollArea(props: { Component: PreviewComponent; scenarioProps: Record<string, unknown> }) {
  const Component = props.Component;
  return <Component {...props.scenarioProps} testID="canvas-scrollarea" contentStyle={{ gap: space.xs }}>
    {Array.from({ length: 24 }, (_, index) => <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{`滚动项 ${index + 1}`}</Text>)}
  </Component>;
}

/** Dialog/AlertDialog/Sheet preview. The ComponentsPreview canvas card opts into the
 * additive sg-v2.12.0 `layer="container"` layer inside the card's own positioned
 * stage (the CanvasCard passes `modalLayer: "container"`); every other host — the
 * default PreviewPanel specimen and the isolated Presentation World — keeps the
 * native window layer (`layer="window"`, the sg default), so its real Modal opens
 * at the window level as before. The trigger owns open unless the preview URL
 * forces a state; a legacy `windowPopupRequest` route is still reported by the
 * canvas card. The stage is only sized while open (a 220 pt bounded box, clipped)
 * so closed cards keep their previous height. */
function PreviewWindowOverlay(props: { entryId: string; kind: "Dialog" | "AlertDialog" | "Sheet"; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; windowPopupRequest?: (entryId: string) => void; initialOpen?: boolean; modalLayer: "window" | "container" }) {
  const Component = props.Component;
  const open = signal(props.initialOpen === true);
  const forced = () => props.overlayOpen?.();
  const isOpen = () => forced() ?? open();
  const setLocal = (value: boolean) => { if (forced() === undefined) open.set(value); };
  const close = () => setLocal(false);
  // A window-layer dialog covers the window; the contained (`layer=container`)
  // modal is still a top layer over the canvas card — either way the camera
  // shortcuts must not fire while it is open (#738 P2-1).
  holdPreviewLayerWhile(isOpen);
  // Explicit window-layer mode: the legacy route (a caller-supplied
  // windowPopupRequest) keeps its trigger-only forward; otherwise the real
  // component mounts with the sg default layer and opens on the window layer.
  if (props.modalLayer === "window") {
    if (props.windowPopupRequest) {
      return <View style={{ gap: space.sm, alignItems: "flex-start" }}>
        <Button testID={`canvas-overlay-trigger-${props.entryId}`} size="sm" variant="outline" label={`打开 ${props.entryId}`} onPress={() => props.windowPopupRequest?.(props.entryId)} />
      </View>;
    }
    return <View style={{ gap: space.sm, alignItems: "flex-start" }}>
      <Button testID={`canvas-overlay-trigger-${props.entryId}`} size="sm" variant="outline" label={`打开 ${props.entryId}`} onPress={() => setLocal(true)} />
      {props.kind === "AlertDialog"
        ? <Component {...props.scenarioProps} open={isOpen()} onCancel={close} onConfirm={close} />
        : <Component {...props.scenarioProps} open={isOpen()} onOpenChange={(open: boolean) => setLocal(open)} />}
    </View>;
  }
  // `layer="container"` is the additive sg-v2.12.0 layer; a Sheet keeps its own
  // width, capped to the stage so it stays inside the card.
  const containerProps = () => ({
    ...props.scenarioProps,
    layer: "container",
    ...(props.kind === "Sheet" && props.scenarioProps.width === undefined ? { width: 248 } : {}),
  });
  const trigger = () => {
    props.windowPopupRequest?.(props.entryId);
    setLocal(true);
  };
  return <View style={{ gap: space.sm, alignItems: "stretch", width: "100%" }}>
    <View style={{ flexDirection: "row", alignItems: "flex-start" }}>
      <Button testID={`canvas-overlay-trigger-${props.entryId}`} size="sm" variant="outline" label={`打开 ${props.entryId}`} onPress={trigger} />
    </View>
    <View testID={`canvas-overlay-stage-${props.entryId}`} style={isOpen()
      ? { position: "relative", width: "100%", height: 220, overflow: "hidden", borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }
      : { position: "relative", width: "100%", height: 0, overflow: "hidden" }}>
      {props.kind === "AlertDialog"
        ? <Component {...containerProps()} open={isOpen()} onCancel={close} onConfirm={close} />
        : <Component {...containerProps()} open={isOpen()} onOpenChange={(open: boolean) => setLocal(open)} />}
    </View>
  </View>;
}

/** Solid Glass reports `onOpenChange(open: boolean)`; the not-yet-migrated
 * Keel popups still report `{ open }`. Accept both so the gallery drives the
 * real component in either slice. */
const openValue = (value: boolean | { open: boolean }): boolean =>
  typeof value === "boolean" ? value : value.open;

/** Trigger + controlled popup: the real trigger works when no URL directive forces the popup, and a directive forces open/closed. */
function PreviewTriggerPopup(props: { entryId: string; triggerLabel: string; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void; initialOpen?: boolean }) {
  const Component = props.Component;
  const open = signal(props.initialOpen === true);
  const forced = () => props.overlayOpen?.();
  const isOpen = () => forced() ?? open();
  const setLocal = (value: boolean) => { if (forced() === undefined) open.set(value); };
  return <View style={{ alignItems: "flex-start" }}>
    <Component
      {...props.scenarioProps}
      open={props.anchoredRequest ? false : isOpen()}
      onOpenChange={(value: boolean | { open: boolean }) => {
        const next = openValue(value);
        if (props.anchoredRequest && next) props.anchoredRequest(props.entryId);
        else setLocal(next);
      }}
      trigger={<Button testID={`canvas-overlay-trigger-${props.entryId}`} size="sm" variant="outline" label={props.triggerLabel} />}
    />
  </View>;
}

/** Context menu keeps its right-click area trigger; force-open is exercised from the preview URL/inspector. */
function PreviewContextMenu(props: { entryId: string; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void; initialOpen?: boolean }) {
  const Component = props.Component;
  const open = signal(props.initialOpen === true);
  const forced = () => props.overlayOpen?.();
  const isOpen = () => forced() ?? open();
  const setLocal = (value: boolean) => { if (forced() === undefined) open.set(value); };
  return <Component
    {...props.scenarioProps}
    open={props.anchoredRequest ? false : isOpen()}
    onOpenChange={(value: boolean | { open: boolean }) => {
      const next = openValue(value);
      if (props.anchoredRequest && next) props.anchoredRequest(props.entryId);
      else setLocal(next);
    }}
  />;
}

/** Tooltip stays hover/focus-driven unless a preview URL forces it shown or hidden. sg's Tooltip is the anchor form: the button is its child. */
function PreviewTooltip(props: { entryId: string; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void; initialOpen?: boolean }) {
  const Component = props.Component;
  const tooltipOpen = () => props.overlayOpen?.() === undefined ? (props.initialOpen === true ? true : undefined) : Boolean(props.overlayOpen?.());
  return <View style={{ alignItems: "flex-start" }}>
    <Component {...props.scenarioProps} open={props.anchoredRequest ? false : tooltipOpen()}>
      <Button testID="canvas-overlay-trigger-Tooltip" size="sm" variant="outline" label="悬停或聚焦查看提示" onPress={() => props.anchoredRequest?.(props.entryId)} />
    </Component>
  </View>;
}

/** Inline layers without a native open prop (Toast, Command): preview mounts/unmounts the real component from local or URL state. */
function PreviewLocalOverlay(props: { entryId: string; triggerLabel: string; closeProp: "onDismiss" | "onClose" | "onCancel"; Component: PreviewComponent; scenarioProps: Record<string, unknown>; overlayOpen?: OverlayOpenGetter; anchoredRequest?: (entryId: string) => void; initialOpen?: boolean }) {
  const Component = props.Component;
  const open = signal(props.initialOpen === true);
  const forced = () => props.overlayOpen?.();
  const isOpen = () => forced() ?? open();
  const setLocal = (value: boolean) => { if (forced() === undefined) open.set(value); };
  const close = () => setLocal(false);
  const closeProps = () => props.closeProp === "onDismiss" ? { onDismiss: close } : props.closeProp === "onClose" ? { onClose: close } : { onCancel: close };
  return <View style={{ gap: space.sm, alignItems: "flex-start" }}>
    <Button testID={`canvas-overlay-trigger-${props.entryId}`} size="sm" variant="outline" label={props.triggerLabel} onPress={() => props.anchoredRequest ? props.anchoredRequest(props.entryId) : setLocal(true)} />
    <If when={isOpen()}><View testID={`canvas-local-overlay-${props.entryId}`}><Component {...props.scenarioProps} {...closeProps()} /></View></If>
  </View>;
}

function renderScenario(entry: PreviewEntry, Component: PreviewComponent, scenarioProps: Record<string, unknown>, overlayOpen?: OverlayOpenGetter, anchoredRequest?: (entryId: string) => void, windowPopupRequest?: (entryId: string) => void, initialOpen?: boolean, modalLayer: "window" | "container" = "window") {
  if (entry.name === "Button") return <PreviewButton Component={Component} scenarioProps={scenarioProps} />;
  if (entry.name === "Checkbox") return <PreviewCheckbox Component={Component} scenarioProps={scenarioProps} />;
  if (entry.name === "Switch") return <PreviewSwitch Component={Component} scenarioProps={scenarioProps} />;
  if (entry.name === "Select") return <PreviewSelect entryId={entry.id} Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} />;
  if (entry.name === "Combobox") return <PreviewCombobox entryId={entry.id} Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} />;
  if (entry.name === "ScrollArea") return <PreviewScrollArea Component={Component} scenarioProps={scenarioProps} />;
  if (entry.name === "Dialog") return <PreviewWindowOverlay entryId={entry.id} kind="Dialog" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} windowPopupRequest={windowPopupRequest} initialOpen={initialOpen} modalLayer={modalLayer} />;
  if (entry.name === "AlertDialog") return <PreviewWindowOverlay entryId={entry.id} kind="AlertDialog" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} windowPopupRequest={windowPopupRequest} initialOpen={initialOpen} modalLayer={modalLayer} />;
  if (entry.name === "Sheet") return <PreviewWindowOverlay entryId={entry.id} kind="Sheet" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} windowPopupRequest={windowPopupRequest} initialOpen={initialOpen} modalLayer={modalLayer} />;
  if (entry.name === "Popover") return <PreviewTriggerPopup entryId={entry.id} triggerLabel="打开 Popover" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  if (entry.name === "DropdownMenu") return <PreviewTriggerPopup entryId={entry.id} triggerLabel="打开 DropdownMenu" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  if (entry.name === "ContextMenu") return <PreviewContextMenu entryId={entry.id} Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  if (entry.name === "Tooltip") return <PreviewTooltip entryId={entry.id} Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  if (entry.name === "Toast") return <PreviewLocalOverlay entryId={entry.id} triggerLabel="显示 Toast" closeProp="onClose" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  if (entry.name === "Command") return <PreviewLocalOverlay entryId={entry.id} triggerLabel="打开 Command" closeProp="onCancel" Component={Component} scenarioProps={scenarioProps} overlayOpen={overlayOpen} anchoredRequest={anchoredRequest} initialOpen={initialOpen} />;
  return <Component {...scenarioProps} />;
}

function resolve(entry: PreviewEntry, previewRegistry?: Record<string, unknown>) {
  const registry = entry.source === "kit" ? kitComponents : previewRegistry ?? previewComponents;
  const name = [entry.name, ...(entry.aliases ?? [])].find((candidate) => registry[candidate]);
  return { registry, name, Component: name ? registry[name] as ((props: Record<string, unknown>) => JSX.Element) : undefined };
}

/** Provider-owned sg InputGroup demo: the inline 36pt single-line form with
 * prefix/suffix addons and the stacked composer frame with block addons. */
function InputGroupPreviewDemo(props: { orientation: () => string; supportProps: Record<string, unknown> }) {
  const endpoint = signal("api.example.test");
  const note = signal("");
  const checked = signal(false);
  const Group = kitComponents.InputGroup as (props: Record<string, unknown>) => JSX.Element;
  const Addon = kitComponents.InputGroupAddon as (props: Record<string, unknown>) => JSX.Element;
  const AddonText = kitComponents.InputGroupText as (props: Record<string, unknown>) => JSX.Element;
  const Input = kitComponents.InputGroupInput as (props: Record<string, unknown>) => JSX.Element;
  const Action = kitComponents.InputGroupButton as (props: Record<string, unknown>) => JSX.Element;
  const Textarea = kitComponents.InputGroupTextarea as (props: Record<string, unknown>) => JSX.Element;
  return <View style={{ gap: space.md, width: "100%" }}>
    <Group orientation={props.orientation()} {...props.supportProps}>
      <Addon align="inline-start"><AddonText>https://</AddonText></Addon>
      <Input testID="canvas-inputgroup-input" value={endpoint()} onChange={endpoint.set} placeholder="api.example.test" accessibilityLabel="api.example.test" />
      <Addon align="inline-end">
        <Action testID="canvas-inputgroup-button" icon="search" label={checked() ? "已检查" : "检查"} variant="secondary" onPress={() => checked.set(true)} />
      </Addon>
    </Group>
    <Group {...props.supportProps}>
      <Addon align="block-start"><AddonText>备注</AddonText></Addon>
      <Textarea testID="canvas-inputgroup-textarea" value={note()} onChange={note.set} placeholder="输入说明…" accessibilityLabel="输入说明…" />
      <Addon align="block-end"><AddonText>{`${note().length} / 200`}</AddonText></Addon>
    </Group>
  </View>;
}

/** Shared default scenario path used by both the single-item inspector and canvas cards. */
export type EntryScenarioOptions = {
  stateId?: string | (() => string);
  variantId?: string | (() => string);
  /** Preview-only controlled open override for popup/overlay entries. */
  overlayOpen?: () => boolean | undefined;
  /** Canvas-only: route anchored popup triggers into the untransformed preview bay instead of opening inside the transformed world. */
  anchoredPopupRequest?: (entryId: string) => void;
  /** Dual-root canvas: route window-layer modal triggers to the untransformed chrome player. */
  windowPopupRequest?: (entryId: string) => void;
  /** Presentation World: open the real overlay once on mount while keeping its close flow interactive. */
  initialOverlayOpen?: boolean;
  /** The preview/page renderer registry. Defaults to the preview-only core so
   * kit-only bundles and tests never import production page wrappers. The full
   * preview host passes the generated page registry. */
  previewRegistry?: Record<string, unknown>;
  /** The preview stage width (world/card/presentation) so layout components respond to their container, not the whole window. */
  stageWidth?: number;
  /** Canvas stage: page/composite wrappers that open a global modal dialog by
   * default keep it closed on a canvas card (a grid of all entries must not
   * stack modals over the window) and expose a trigger instead. */
  canvasStage?: boolean;
  /** Dialog/AlertDialog/Sheet layer: `"container"` is the canvas card's in-card
   * positioned stage; the default `"window"` keeps the native window layer for
   * the single-item PreviewPanel specimen and the Presentation World. */
  modalLayer?: "window" | "container";
};
export function EntryScenario(props: { entry: PreviewEntry; compact?: boolean; options?: EntryScenarioOptions }) {
  const entry = props.entry;
  consumeInjectedFailure(entry.id);
  const stateOption = props.options?.stateId;
  const variantOption = props.options?.variantId;
  const stateId = () => (typeof stateOption === "function" ? stateOption() : stateOption) ?? "default";
  const variantId = () => (typeof variantOption === "function" ? variantOption() : variantOption) ?? "no-variants";
  const support = entry.support[stateId() as keyof typeof entry.support];
  const resolved = resolve(entry, props.options?.previewRegistry);
  if (!support.supported) return unsupported(entry, support.explanation);
  if (!resolved.Component) return unsupported(entry, `未解析到 ${entry.source} renderer；保持 BLOCKED。`);
  if (isUnsafeLayout(entry)) return unsupported(entry, "preview canvas 默认关闭可能写入 pane/layout storage 的 renderer；read-only limitation 未提供隔离 API。此卡状态 BLOCKED；semantic-class evidence UNCOVERED。");
  const variant = entry.variants.find((candidate) => candidate.id === variantId())?.props;
  if (entry.name === "InputGroup") {
    const Group = kitComponents.InputGroup as (props: Record<string, unknown>) => JSX.Element;
    const Addon = kitComponents.InputGroupAddon as (props: Record<string, unknown>) => JSX.Element;
    const AddonText = kitComponents.InputGroupText as (props: Record<string, unknown>) => JSX.Element;
    const orientation = () => {
      const current = entry.variants.find((candidate) => candidate.id === variantId())?.props;
      return typeof current?.orientation === "string" ? current.orientation : "inline";
    };
    return <If when={stateId() === "empty"} else={<InputGroupPreviewDemo orientation={orientation} supportProps={support.props ?? {}} />}>
      <Group orientation={orientation()} {...support.props}><Addon align="inline-start"><AddonText>未配置接口地址</AddonText></Addon></Group>
    </If>;
  }
  if (entry.name === "ContainerProof") {
    const Comp = resolved.Component as PreviewComponent;
    const fallbackWidth = (props.options?.stageWidth ?? 720) >= 720 ? 720 : 320;
    return <Each of={[`${variantId()}:${fallbackWidth}`]}>{(key) => {
      const [selected] = key().split(":");
      const raw = entry.variants.find((candidate) => candidate.id === selected)?.props?.width;
      const width = typeof raw === "number" ? raw : fallbackWidth;
      return <Comp width={width} />;
    }}</Each>;
  }
  const composed = entry.compose?.((child) => kitComponents[child] as (props: Record<string, unknown>) => JSX.Element);
  const state = entry.states?.find((candidate) => candidate.id === stateId())?.props;
  // Page/composite wrappers read the selected variant axis (explicit variant
  // props win; a wrapper that switches on the id still gets it). Kit components
  // keep their own prop vocabulary and never receive the synthetic id.
  const scenarioProps = {
    ...(entry.base ?? {}),
    ...(composed ?? {}),
    ...(entry.source === "kit" ? {} : { variant: variantId(), previewStage: props.options?.canvasStage === true ? "canvas" : "panel" }),
    ...(variant ?? {}),
    ...(support.props ?? {}),
    ...(state ?? {}),
  };
  const overlayOpen = () => props.options?.overlayOpen?.();
  const stageWidth = props.options?.stageWidth;
  if (entry.name === "ConversationColumn" || entry.name === "ComposerDock") return <resolved.Component {...scenarioProps} windowWidthPx={stageWidth ?? 1280} />;
  return renderScenario(entry, resolved.Component as PreviewComponent, scenarioProps, overlayOpen, props.options?.anchoredPopupRequest, props.options?.windowPopupRequest, props.options?.initialOverlayOpen === true, props.options?.modalLayer ?? "window");
}

type LayoutFrame = { origin: { x: number; y: number }; size: { width: number; height: number } };
type FocusHint = { width: number; height: number; left: number; top: number; requiresHorizontalPan: boolean; requiresVerticalPan: boolean; wide: boolean; clampedLeft: boolean; clampedTop: boolean };
/** What the background responder owns: a pointer/finger pan, or a two-finger touch pinch baselined on its grant sample. */
type GestureCapture = { mode: "pan"; x: number; y: number } | { mode: "pinch"; camera: Camera; distance: number; from: Point };
type TouchLike = { pageX: number; pageY: number; locationX: number; locationY: number; pointerType: string };
/** Fingers only: a mouse or pen pointer in `touches` must never turn a drag into a pinch. */
const fingersOf = (event: { touches?: TouchLike[] }) => (event.touches ?? []).filter((touch) => touch.pointerType === "touch");
/**
 * Two-finger sample in the camera surface's own frame.
 * A touch's `locationX`/`locationY` is where it went down *in its target view*, so `pageX - locationX` is that target's origin in the page frame: when both fingers target the same view (the camera surface, which carries no transform), the centroid can be moved into that view's coordinates exactly. Fingers that hit different targets (one over a card) make the conversion ambiguous, and the sample says so instead of guessing.
 */
const touchSample = (fingers: TouchLike[]) => {
  const [a, b] = fingers;
  const centroid = { x: (a.pageX + b.pageX) / 2, y: (a.pageY + b.pageY) / 2 };
  const origin = { x: a.pageX - a.locationX, y: a.pageY - a.locationY };
  const other = { x: b.pageX - b.locationX, y: b.pageY - b.locationY };
  return {
    distance: Math.hypot(a.pageX - b.pageX, a.pageY - b.pageY),
    centroid,
    sameTarget: Math.abs(origin.x - other.x) <= 1 && Math.abs(origin.y - other.y) <= 1,
    surface: { x: centroid.x - origin.x, y: centroid.y - origin.y },
  };
};

export function CanvasCard(props: { entry: PreviewEntry; focused?: boolean; onLayout?: (event: { bounds: LayoutFrame }) => void; options?: EntryScenarioOptions; overlayOpen?: () => boolean | undefined; onFocus?: () => void; onPresent?: () => void }) {
  const entry = props.entry;
  const liveStateId = () => {
    const raw = props.options?.stateId;
    return (typeof raw === "function" ? raw() : raw) ?? "default";
  };
  const liveVariantId = () => {
    const raw = props.options?.variantId;
    return (typeof raw === "function" ? raw() : raw) ?? "no-variants";
  };
  const liveOptions: EntryScenarioOptions = {
    ...(props.options ?? {}),
    stageWidth: entry.wide ? 720 : 320,
    stateId: liveStateId,
    variantId: liveVariantId,
    canvasStage: true,
    modalLayer: "container",
    overlayOpen: props.overlayOpen,
  };
  const failure = (error: unknown, reset: () => void) => <View testID={`canvas-render-error-${entry.id}`} style={{ padding: space.lg, gap: space.xs, borderWidth: 1, borderColor: color.warning, borderRadius: radius.md, alignItems: "flex-start" }}>
    <Text style={{ color: color.warning, fontWeight: weight.semibold }}>{`${entry.id} 渲染失败 · 卡片级隔离`}</Text>
    <Text style={{ color: color.mutedForeground }}>{error instanceof Error ? error.message : String(error)}</Text>
    <Button testID={`canvas-render-retry-${entry.id}`} size="sm" variant="outline" label="重试" onPress={() => reset()} />
  </View>;
  return <View testID={`canvas-card-${entry.id}`} onLayout={props.onLayout} style={[{
    width: entry.wide ? 760 : 360,
    padding: space.xl,
    gap: space.md,
    borderWidth: 1,
    borderColor: props.focused ? color.ring : alpha(color.border, 0.7),
    borderRadius: radius.xl,
    backgroundColor: color.card,
  }, props.focused ? { outlineStyle: "solid", outlineWidth: 2, outlineColor: color.ring, outlineOffset: 0 } : null]}>
    <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
      <View style={{ flex: 1, gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{entry.id}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${PREVIEW_SOURCE_LABELS[entry.source]} · ${canvasGroupLabel(entryGroup(entry))}`}</Text>
      </View>
      {props.onPresent ? <Button testID={`canvas-card-present-${entry.id}`} size="sm" variant="ghost" label="展示" accessibilityLabel={`打开展示 ${entry.id} playground`} onPress={props.onPresent} /> : null}
      {props.onFocus ? <Button testID={`canvas-card-focus-${entry.id}`} size="sm" variant="ghost" label={props.focused ? "已聚焦" : "查看"} disabled={props.focused} accessibilityLabel={`查看 ${entry.id}`} onPress={props.onFocus} /> : null}
    </View>
    {entry.note ? <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{entry.note}</Text> : null}
    {isUnsafeLayout(entry)
      ? <View style={{ padding: space.lg, gap: space.xs, borderWidth: 1, borderColor: alpha(color.warning, 0.35), borderRadius: radius.lg, backgroundColor: alpha(color.warning, 0.06) }}>
          <Text style={{ fontSize: typeScale.sm, color: color.warning, fontWeight: weight.medium }}>此预览不自动挂载</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>此布局预览触发的存储写入尚未隔离，避免污染生产设置。</Text>
        </View>
      : <Scroll testID={`canvas-card-body-${entry.id}`} style={{ width: "100%", minHeight: 92, maxHeight: CANVAS_CARD_BODY_MAX_HEIGHT, borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }} contentStyle={{ padding: entry.id === "ContainerProof" ? space.xs : space.xl, gap: space.sm, minHeight: 92, justifyContent: "center" }}>
          <ErrorBoundary fallback={failure}><EntryScenario entry={entry} compact options={liveOptions} /></ErrorBoundary>
        </Scroll>}
  </View>;
}

// Layout/block previews pass `persist: false` (device storage disabled) where
// their real components accept it, so every canonical entry now mounts live.
export const isUnsafeLayout = (_entry: PreviewEntry) => false;
const isLiveEntry = (_entry: PreviewEntry) => true;

export function ComponentsCanvas(props: { previewRegistry?: Record<string, unknown>; section?: () => PreviewSection | "all" } = {}) {
  const initialRawUrl = UrlScheme.url();
  const initialParsedUrl = new URL(initialRawUrl ?? "/", "http://local");
  const initialOverlayControl = parseOverlayControl(initialParsedUrl.search);
  const theme = signal<"dark" | "light">(canvasSchemeFromSearch(initialParsedUrl.search));
  setColorScheme(theme());
  // S2-D: the review shell's section rail drives which groups the canvas
  // mounts. Without the prop (standalone canvas/tests) every group shows.
  const sectionScope = (): PreviewSection | "all" => props.section ? props.section() : "all";
  const visibleGroups = () => sectionScope() === "all" ? CANVAS_GROUPS : CANVAS_GROUPS.filter((group) => group.section === sectionScope());
  const visibleEntries = () => COMPONENTS_MANIFEST.filter((entry) => visibleGroups().some((group) => group.id === entryGroup(entry)));
  const overlayControl = signal<PreviewOverlayControl>(initialOverlayControl);
  const overlayTarget = signal<PreviewOverlayName>(PREVIEW_OVERLAY_NAMES.find((name) => initialOverlayControl[name] !== undefined) ?? "Dialog");
  const overlayUrlText = signal(`${initialParsedUrl.pathname}${initialParsedUrl.search}${initialParsedUrl.hash}` || "/");
  const overlayUrlBase = signal(initialRawUrl ?? "/");
  const overlayCopied = signal(false);
  const toggleTheme = () => { const next = theme() === "dark" ? "light" : "dark"; theme.set(next); setColorScheme(next); };
  const overlayTargetState = () => overlayControlState(overlayControl(), overlayTarget());
  const applyOverlayState = (state: PreviewOverlayState, target: PreviewOverlayName = overlayTarget()) => {
    overlayTarget.set(target);
    overlayControl.set(setOverlayControlState(overlayControl(), target, state));
    if (state === "open" && isModalOverlay(target) && worldMeasured()) focusModalCard(target);
    const nextUrl = overlayUrlFor(overlayUrlBase(), target, state);
    overlayUrlBase.set(nextUrl.url);
    overlayUrlText.set(nextUrl.display);
    if (UrlScheme.url()) UrlScheme.setUrl(nextUrl.url, { history: "replace" });
    overlayCopied.set(false);
  };
  const openAnchoredPopupBay = (entryId: string) => {
    if (!isAnchoredPopupBay(entryId) || !isPreviewOverlayName(entryId)) return;
    applyOverlayState("open", entryId);
  };
  const anchoredBayEntry = () => {
    const target = overlayTarget();
    return isAnchoredPopupBay(target) && overlayControlState(overlayControl(), target) === "open"
      ? COMPONENTS_MANIFEST.find((entry) => entry.id === target) ?? null
      : null;
  };
  const copyOverlayUrl = () => {
    void Clipboard.writeText(overlayUrlText()).then((result) => overlayCopied.set(result !== "failed"), () => overlayCopied.set(false));
  };
  const overlayOpenFor = (entryId: string) => overlayControlOpen(overlayControl(), entryId);
  // (#738 P2-1) Preview-owned layers: a forced overlay (Dialog/AlertDialog/
  // Sheet open, or an anchored popup bay) and any contained modal card report
  // their open state so the camera keys drop while they are up.
  const forcedModalOpen = () => MODAL_OVERLAY_NAMES.some((name) => overlayControlState(overlayControl(), name) === "open");
  holdPreviewLayerWhile(forcedModalOpen);
  holdPreviewLayerWhile(() => anchoredBayEntry() !== null);
  const camera = signal<Camera>({ scale: 0.65, panX: 32, panY: 32 });
  const viewport = signal({ width: 800, height: 600 });
  const world = signal<{ width: number; height: number }>({ width: CANVAS_WORLD_BOUNDS.width, height: CANVAS_WORLD_BOUNDS.height });
  const worldMeasured = signal(false);
  const query = signal("");
  const focusId = signal<string | null>(null);
  const stateId = signal("default");
  const variantId = signal("no-variants");
  const focusHint = signal<FocusHint | null>(null);
  const surfaceFocused = signal(false);
  const initialView = signal(true);
  const fitOnLayout = signal(false);
  /** Fit is the whole-board overview; opening at a readable working scale keeps specimens useful on first paint while Fit stays one click away. */
  const fitMode = signal(false);
  const focusOnLayout = signal<string | null>(null);
  const frames: {
    camera?: LayoutFrame;
    world?: LayoutFrame;
    groups: Partial<Record<string, LayoutFrame>>;
    rows: Partial<Record<string, LayoutFrame>>;
    cards: Partial<Record<string, LayoutFrame>>;
  } = { groups: {}, rows: {}, cards: {} };
  let surface: ViewRef | null = null;
  // The camera-key arm function (#738 P1-6); assigned by the keymap effect
  // below and re-invoked by a section switch so page cards that mount with the
  // new section cannot stay newer than the canvas camera bindings.
  let armCameraKeys: (() => void) | null = null;
  // onLayout 是未变换的父级坐标；逐层相加，包含 viewport 内 padding，不能重复扣除。
  const centerOnCard = (id = COMPONENTS_MANIFEST[0].id, view = viewport(), modal = false) => {
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id);
    if (!entry) return false;
    const { camera: frame, world: worldFrame } = frames;
    const group = frames.groups[entryGroup(entry)];
    const row = frames.rows[entryGroup(entry)];
    const card = frames.cards[id];
    if (!frame || !worldFrame || !group || !row || !card) return false;
    const cardLeft = frame.origin.x + worldFrame.origin.x + group.origin.x + row.origin.x + card.origin.x;
    const cardTop = frame.origin.y + worldFrame.origin.y + group.origin.y + row.origin.y + card.origin.y;
    // 小卡精确居中；宽/高超过一屏的卡在 scale=1 下把标题边夹到 inset 内，保证标题与主内容可达，右侧/下方靠拖动查看。375 视口放不下两侧 12px，改用对称余量，中心不偏移。
    const horizontal = focusOffset(view.width, card.size.width);
    // A modal card taller than the view keeps its heading edge inset normally;
    // when a contained modal layer is open, align the card's bottom instead so
    // the stage near the card's bottom (not the header) stays inside the view.
    const vertical = modal && card.size.height > view.height
      ? { position: view.height - CANVAS_FOCUS_INSET - card.size.height, clamped: true }
      : focusOffset(view.height, card.size.height);
    const left = horizontal.position;
    const top = vertical.position;
    fitOnLayout.set(false);
    fitMode.set(false);
    camera.set(clampCamera({ scale: 1, panX: left - cardLeft, panY: top - cardTop }, world(), view, cameraOrigin()));
    focusHint.set({
      width: card.size.width,
      height: card.size.height,
      left,
      top,
      requiresHorizontalPan: card.size.width > view.width - CANVAS_FOCUS_INSET,
      requiresVerticalPan: card.size.height > view.height - CANVAS_FOCUS_INSET,
      wide: entry.wide === true,
      clampedLeft: horizontal.clamped,
      clampedTop: vertical.clamped,
    });
    return true;
  };
  /**
   * Center a card now and leave it pending for the next viewport layout: writing the status text reflows the header, so the first center can be measured against a size one layout event out of date.
   * A manual camera move (`manual()`) clears that pending request, so an ordinary resize preserves the center instead of re-centering on a stale card.
   */
  const focusEntry = (id: string, modal = false): boolean => {
    if (!centerOnCard(id, viewport(), modal)) return false;
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id);
    focusOnLayout.set(id);
    focusId.set(id);
    query.set("");
    stateId.set("default");
    variantId.set(entry?.variants[0]?.id ?? "no-variants");
    return true;
  };
  /** Forced `overlay=Dialog|AlertDialog|Sheet:open` on first paint or toolbar: bring the
   * owning card into view so the contained layer is visible inside the canvas instead of
   * sitting in an off-screen card of the 1600 px world. */
  cleanup(() => clearModalTimers());
  let autoFocusedModal: string | null = null;
  let modalTimers: ReturnType<typeof setTimeout>[] = [];
  const clearModalTimers = () => { for (const timer of modalTimers) clearTimeout(timer); modalTimers = []; };
  // Layout on the web host arrives asynchronously; re-center the modal card at a
  // few bounded steps after focusing so the grown stage stays inside the view.
  // These timers own the retry loop (never a reactive effect), so a camera or
  // status reflow cannot feed layout back into an unbounded update cycle.
  const scheduleModalRecenters = (target: string) => {
    clearModalTimers();
    for (const delay of [0, 80, 200, 450, 900]) {
      modalTimers.push(setTimeout(() => {
        if (focusId() !== target) return;
        if (!worldMeasured()) return;
        if (!frames.cards[target]) return;
        centerOnCard(target, viewport(), true);
      }, delay));
    }
  };
  const focusModalCard = (target: string): boolean => {
    if (!focusEntry(target, true)) return false;
    scheduleModalRecenters(target);
    return true;
  };
  const focusForcedModalOnce = () => {
    if (autoFocusedModal !== null) return;
    const control = overlayControl();
    const target = MODAL_OVERLAY_NAMES.find((name) => control[name] === true) ?? null;
    if (!target) { autoFocusedModal = ""; return; }
    if (!worldMeasured() || initialView()) return;
    if (focusEntry(target, true)) {
      autoFocusedModal = target;
      scheduleModalRecenters(target);
    }
  };
  /** Next/previous card navigation: wraps through the visible section's manifest order and always centers at readable scale. */
  const stepCard = (direction: -1 | 1) => {
    const entries = visibleEntries();
    if (entries.length === 0) return;
    focusEntry(entries[cardStepIndex(entries.findIndex((entry) => entry.id === focusId()), direction, entries.length)].id);
  };
  // First paint only: a URL `?overlay=Dialog|AlertDialog|Sheet:open` directive
  // focuses the owning card once the card frames exist so the contained layer
  // is in view; later toolbar toggles leave the camera where the user put it.
  // Called from the plain onLayout callbacks (not a reactive effect) after the
  // viewport/world/card frames settle: the autoFocusedModal guard makes it
  // idempotent and keeps a camera write from feeding back into a reactive loop.
  const maybeFocusForcedModal = () => { focusForcedModalOnce(); };
  // Reset restores the first-paint overview camera (75% at the world origin)
  // instead of focusing the first card (which on the large world put that card
  // at the top edge and pushed everything else thousands of points away).
  const reset = () => { clearModalTimers(); focusOnLayout.set(null); fitOnLayout.set(false); fitMode.set(false); focusId.set(null); focusHint.set(null); query.set(""); camera.set(clampCamera({ scale: 0.75, panX: space["2xl"], panY: space["2xl"] }, world(), viewport(), cameraOrigin())); };
  const fit = () => { clearModalTimers(); focusOnLayout.set(null); fitOnLayout.set(true); fitMode.set(true); focusId.set(null); focusHint.set(null); query.set(""); camera.set(fitCamera(world(), viewport(), cameraOrigin())); };
  // A rail section change filters the world; drop a focus that is no longer
  // mounted and return to the overview instead of keeping a stale inspector.
  let lastSection = sectionScope();
  effect(() => {
    const scope = sectionScope();
    if (scope === lastSection) return;
    lastSection = scope;
    fit();
    setTimeout(() => armCameraKeys?.(), 0);
  });
  // Escape 的 keydown 在 web host 会被已挂载浮层预览的 overlay 取消绑定抢先消费；keyup 不受 keymap 影响，故背景面在释放时回总览。
  const capture = signal<GestureCapture | null>(null);
  // 相机包裹层自身在 viewport 内的布局原点（top/left: space.lg）。onLayout 未经 transform，量到的值优先；常量只是样式的镜像。
  const cameraOrigin = () => frames.camera?.origin ?? CANVAS_CAMERA_ORIGIN;
  // Any deliberate camera move leaves Fit mode, so a later resize keeps the user's view rather than silently refitting it.
  const manual = () => { focusOnLayout.set(null); fitOnLayout.set(false); fitMode.set(false); };
  const moveCamera = (dx: number, dy: number) => { manual(); clearModalTimers(); camera.set(clampCamera({ ...camera(), panX: camera().panX + dx, panY: camera().panY + dy }, world(), viewport(), cameraOrigin())); };
  const setScale = (next: number, anchor = { x: viewport().width / 2, y: viewport().height / 2 }) => { manual(); clearModalTimers(); camera.set(clampCamera(zoomAt(camera(), next, anchor, cameraOrigin(), zoomFloor(world(), viewport())), world(), viewport(), cameraOrigin())); };
  // KeyEvent/WheelEvent 没有 target；相机监听只挂在不含任何真实控件的兄弟背景面上，键盘/滚轮从控件冒泡到的是其内容祖先，不会进入相机链。
  const handleCameraKey = (key: string) => {
    if (key === "+" || key === "=") setScale(camera().scale * 1.2);
    else if (key === "-") setScale(camera().scale / 1.2);
    else if (key === "0") reset();
    else if (key === "f" || key === "F") fit();
    else if (key === "ArrowLeft") moveCamera(48, 0);
    else if (key === "ArrowRight") moveCamera(-48, 0);
    else if (key === "ArrowUp") moveCamera(0, 48);
    else if (key === "ArrowDown") moveCamera(0, -48);
    else if (key === "Home") reset();
    else if (key === "End" || key === "Escape") fit();
    else if (key === CANVAS_CARD_STEP_KEYS.next) stepCard(1);
    else if (key === CANVAS_CARD_STEP_KEYS.previous) stepCard(-1);
  };
  const onCameraKey = (event: { key: string }) => {
    if (previewLayerOpen()) return;
    handleCameraKey(event.key);
  };
  // Escape's fit is the key-up path (the web host's overlay cancels the keydown
  // binding while a dialog is up, keyup is not a keymap binding); it must be
  // gated on the same layer flag so Escape under a forced Dialog cannot fit
  // the camera and drop the focused card (#738 P2-1).
  const onCameraKeyUp = (event: { key: string }) => {
    if (event.key !== "Escape" || previewLayerOpen()) return;
    fit();
  };
  // Camera keymap (#738 P1-6): the canvas is a tool surface whose camera keys
  // must work as soon as it loads and after a click on any non-focusable card
  // content. Raw `onKeyDown` on the focused camera surface only runs after the
  // app's global shortcuts, and mounted page cards (RecordsChapter) register
  // `notEditing` arrow keys while they render — so the camera keys are bound
  // app-level while the canvas is mounted, newest: text inputs keep their keys
  // (`notEditing`), a focused component's own bindings (an open Select listbox,
  // a board card's own keys) win because they bind without `overFocused`, and
  // any key a focused control owns (Return/Space press) is decided first.
  // Page cards mount asynchronously after the canvas, so the binding is
  // re-asserted a few bounded times to stay the newest binding, the same
  // bounded-retry pattern as the modal recenter timers above. Escape stays on
  // the surface's raw `onKeyUp` so an open dialog's own Escape is never
  // swallowed.
  // (#738 P2-1) The bindings DROP while any modal/sheet/popup layer is open
  // (`previewLayerOpen()`): a forced `overlay=Dialog:open` or a real window
  // dialog must not see `=`/arrows pan the camera behind it; closing the layer
  // re-arms them. The raw surface `onKeyDown` also checks the same flag, since
  // the focused surface keeps focus under a contained dialog layer.
  watchPreviewLayersEffect();
  effect(() => {
    // Reading `previewLayerOpen()` in the effect body subscribes to both the
    // preview-held layer count and the web-host DOM flag: a layer opening drops
    // the bindings; closing re-arms them.
    if (previewLayerOpen()) {
      armCameraKeys = null;
      return;
    }
    let unbind: Array<() => void> = [];
    const drop = () => {
      for (const remove of unbind) remove();
      unbind = [];
    };
    const arm = () => {
      drop();
      if (previewLayerOpen()) return;
      const bindings: Array<[string, () => void]> = [
        ["plus", () => handleCameraKey("+")],
        ["minus", () => handleCameraKey("-")],
        ["0", () => handleCameraKey("0")],
        ["f", () => handleCameraKey("f")],
        ["left", () => handleCameraKey("ArrowLeft")],
        ["right", () => handleCameraKey("ArrowRight")],
        ["up", () => handleCameraKey("ArrowUp")],
        ["down", () => handleCameraKey("ArrowDown")],
        ["home", () => handleCameraKey("Home")],
        ["end", () => handleCameraKey("End")],
        ["[", () => handleCameraKey(CANVAS_CARD_STEP_KEYS.previous)],
        ["]", () => handleCameraKey(CANVAS_CARD_STEP_KEYS.next)],
      ];
      for (const [stroke, handler] of bindings) {
        try {
          unbind.push(keymap.bind(stroke, handler, { when: "notEditing", repeat: true }));
        } catch {
          // A reserved or invalid keystroke leaves that one on the raw surface path.
        }
      }
    };
    armCameraKeys = arm;
    arm();
    // Re-assert after async page-card mounts (same bounded pattern as the modal
    // recenter timers); each tick re-reads the layer flag and skips while blocked.
    const timers = [250, 700, 1500].map((delay) => setTimeout(() => {
      if (!previewLayerOpen()) arm();
    }, delay));
    return () => {
      for (const pending of timers) clearTimeout(pending);
      armCameraKeys = null;
      drop();
    };
  });
  const onWheel = (event: { delta: { x: number; y: number }; deltaMode: "points" | "lines"; position: { x: number; y: number }; modifiers: { control: boolean; platform: boolean } }) => {
    if (capture() !== null) return;
    const multiplier = event.deltaMode === "lines" ? 16 : 1;
    if (event.modifiers.control || event.modifiers.platform) setScale(wheelScale(camera().scale, event.delta.y, zoomFloor(world(), viewport())), event.position);
    else moveCamera(-event.delta.x * multiplier, -event.delta.y * multiplier);
  };
  /**
   * Trackpad pinch. macOS Safari reports it as `onPinch` (`delta` is this step's fractional scale change, `position` the pinch centroid in this view); other hosts send it as Control + wheel, which `onWheel` already zooms about the pointer, so this path never double-applies.
   */
  const onPinch = (event: { position: { x: number; y: number }; delta: number; phase: "start" | "move" | "end" }) => {
    if (event.phase !== "move" || capture() !== null) return;
    manual();
    clearModalTimers();
    camera.set(pinchAt(camera(), event.delta, event.position, world(), viewport(), cameraOrigin()));
  };
  /** Begin a gesture from the responder's own sample: two fingers pinch, anything else pans. */
  const beginGesture = (event: { pageX: number; pageY: number; touches?: TouchLike[] }) => {
    const fingers = fingersOf(event);
    if (fingers.length >= 2) {
      const sample = touchSample(fingers);
      capture.set({ mode: "pinch", camera: camera(), distance: Math.max(1, sample.distance), from: sample.surface });
      return;
    }
    capture.set({ mode: "pan", x: event.pageX, y: event.pageY });
  };
  const moveGesture = (event: { pageX: number; pageY: number; touches?: TouchLike[] }) => {
    const held = capture();
    if (!held) return;
    const fingers = fingersOf(event);
    if (held.mode === "pinch") {
      // A finger lifted: the pinch is over. Ending it cleanly beats guessing a new baseline for the remaining finger.
      if (fingers.length < 2) { capture.set(null); return; }
      const sample = touchSample(fingers);
      manual();
      clearModalTimers();
      const ratio = sample.distance / held.distance;
      // The centroid is in the surface's untransformed frame, so its motion is a plain viewport translation on top of the zoom about the start centroid.
      camera.set(pinchTouches(held.camera, ratio, held.from, sample.surface, world(), viewport(), cameraOrigin()));
      return;
    }
    // A second finger turning a started drag into a pinch re-baselines on the current camera.
    if (fingers.length >= 2) {
      const sample = touchSample(fingers);
      capture.set({ mode: "pinch", camera: camera(), distance: Math.max(1, sample.distance), from: sample.surface });
      return;
    }
    const dx = event.pageX - held.x;
    const dy = event.pageY - held.y;
    moveCamera(dx, dy);
    capture.set({ mode: "pan", x: event.pageX, y: event.pageY });
  };
  const endGesture = () => capture.set(null);
  const entriesByGroup = entriesInCanvasGroup;
  const matches = () => { const needle = query().trim().toLowerCase(); const entries = visibleEntries(); return needle ? entries.filter((entry) => entry.id.toLowerCase().includes(needle) || (entry.aliases ?? []).some((alias) => alias.toLowerCase().includes(needle))) : entries; };
  /** Search Enter: jump to the first match when there is one; with no match the world, camera and query stay exactly as they are (the no-results row owns the recovery copy). */
  const submitSearch = () => { const first = matches()[0]; if (first) focusEntry(first.id); };
  /** Clear search recovery: clear the query without touching the camera (Fit stays Fit, a manual view keeps its center). */
  const clearSearch = () => query.set("");
  const groupLabel = canvasGroupLabel;
  const focusedEntry = () => { const id = focusId(); if (!id) return null; const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id) ?? null; return entry && visibleGroups().some((group) => group.id === entryGroup(entry)) ? entry : null; };
  const supportedStates = (entry: PreviewEntry | null) => entry ? PREVIEW_STATES.filter((id) => entry.support[id].supported) : [];
  const compact = () => windowSize().width < 768;
  const status = () => {
    const needle = query().trim();
    if (needle) { const count = matches().length; return count === 0 ? `搜索 “${needle}” · 0 个匹配` : `搜索 “${needle}” · ${count} 个匹配 · Enter 跳到首个结果`; }
    const focused = focusedEntry();
    if (focused) { const hint = focusHint(); const hintText = `${hint?.requiresHorizontalPan ? " · 横向拖动查看右侧" : ""}${hint?.requiresVerticalPan ? " · 纵向拖动查看下方" : ""}`; return `已聚焦 · ${focused.id} · ${groupLabel(entryGroup(focused))} · ${Math.round(camera().scale * 100)}%${hintText}`; }
    // No resize prose here on purpose: the status line's height feeds the viewport height, so reporting a resize in it would re-measure the very geometry the row asserts. The capture reads the geometry from the DOM instead.
    return `浏览 · ${visibleEntries().length} 个组件 · ${visibleGroups().length} 组 · 拖拽画布、搜索或按组浏览${surfaceFocused() ? " · 键盘已聚焦背景" : ""}`;
  };
  /** Next/previous card buttons, beside Fit/Reset: same centering as search and keyboard, and the status keeps naming the focused card. `canvas-nav-*` never collides with the `canvas-card-*` card inventory the capture counts. */
  const previousControl = <Button testID="canvas-nav-previous" size="sm" variant="ghost" icon="chevron-left" accessibilityLabel="上一张卡" tooltip={<Text style={{ color: color.popoverForeground }}>上一张卡 · 键盘 [</Text>} onPress={() => stepCard(-1)} />;
  const nextControl = <Button testID="canvas-nav-next" size="sm" variant="ghost" icon="chevron-right" accessibilityLabel="下一张卡" tooltip={<Text style={{ color: color.popoverForeground }}>下一张卡 · 键盘 ]</Text>} onPress={() => stepCard(1)} />;
  const totalCount = visibleEntries().length;
  const weightCount = weightRegistry().length;
  const liveCount = visibleEntries().filter(isLiveEntry).length;
  // A card with no renderer in this host's registry is the honest "blocked"
  // count (the kit-only bundle resolves only the preview core; the full host
  // passes both registries).
  const blockedCount = visibleEntries().filter((entry) => !resolve(entry, props.previewRegistry).Component).length;
  const searching = () => query().trim() !== "";
  const activeGroup = () => { const entry = focusedEntry(); return entry ? entryGroup(entry) : null; };
  return <View testID="canvas-root" accessibilityLabel={`canvas preview-local theme ${theme()}`} style={{ flex: 1, backgroundColor: color.background }}>
    <View testID="canvas-toolbar" style={{ paddingHorizontal: space.xl, paddingTop: space.md, paddingBottom: space.sm, gap: space.sm, borderBottomWidth: 1, borderColor: color.border, backgroundColor: color.panel }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <View style={{ flex: 1, minWidth: 200, gap: space.xxs }}>
          <Text style={{ fontSize: typeScale.lg, fontWeight: weight.bold, color: color.foreground }}>Components Preview</Text>
          <Text testID="canvas-summary" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${totalCount} 个组件 · ${visibleGroups().length} 组 · ${liveCount} live · ${blockedCount} blocked · 另有 ${weightCount} 个 Weight 在面板视图`}</Text>
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xs }}>
          <Button testID="canvas-theme-toggle" size="sm" variant="ghost" label={`主题 ${theme()}`} onPress={toggleTheme} />
          <Button size="sm" variant="ghost" label="−" accessibilityLabel="缩小" onPress={() => setScale(camera().scale / 1.2)} />
          <Button size="sm" variant="ghost" label={`${Math.round(camera().scale * 100)}%`} accessibilityLabel="缩放到 100%" onPress={() => setScale(1)} />
          <Button size="sm" variant="ghost" label="+" accessibilityLabel="放大" onPress={() => setScale(camera().scale * 1.2)} />
          <Button size="sm" variant="outline" label="Fit" onPress={fit} />
          <Button size="sm" variant="outline" label="Reset" onPress={() => reset()} />
          {previousControl}{nextControl}
        </View>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <View style={{ flex: 1, minWidth: 220, flexDirection: "row", alignItems: "center", gap: space.xs }}>
          <Input testID="canvas-focus-search" size="sm" placeholder="搜索组件…" accessibilityLabel="搜索组件并居中 · Enter 跳到首个匹配" value={query()} submitBehavior="submit" onChange={(value) => { query.set(value); }} onSubmit={submitSearch} style={{ flex: 1, minWidth: 0 }} />
          <If when={searching()}>
            <Button testID="canvas-focus-clear" size="sm" variant="outline" label="清空" accessibilityLabel="清空搜索" onPress={clearSearch} />
          </If>
        </View>
        <If when={matches().length > 0} else={<Text testID="canvas-focus-empty" style={{ fontSize: typeScale.sm, color: color.warning }}>{`无匹配 · ${totalCount} 个组件保持挂载 · 清空搜索可继续浏览`}</Text>}>
          {/* Wrap the group chips instead of a clipped horizontal strip: the
              old hidden-scrollbar Scroll cut labels mid-word at 768/1440 with
              no affordance; wrapping shows every group without clipping. */}
          <View testID="canvas-focus-index" style={{ flex: 1, minWidth: 160, flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
            <If when={searching()} else={<View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>{visibleGroups().map((group) => <Button testID={`canvas-group-jump-${group.id}`} size="sm" variant={activeGroup() === group.id ? "secondary" : "ghost"} label={`${group.label} · ${entriesByGroup(group.id).length}`} accessibilityLabel={`跳到 ${group.label}`} onPress={() => { const first = entriesByGroup(group.id)[0]; if (first) focusEntry(first.id); }} />)}</View>}>
              <View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>{matches().map((entry) => <Button testID={`canvas-focus-item-${entry.id}`} size="sm" variant={focusId() === entry.id ? "secondary" : "outline"} label={entry.id} accessibilityLabel={`居中 ${entry.id}`} onPress={() => focusEntry(entry.id)} />)}</View>
            </If>
          </View>
        </If>
      </View>
      <View testID="canvas-overlay-control" style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", padding: space.sm, borderWidth: 1, borderColor: alpha(color.border, 0.7), borderRadius: radius.lg, backgroundColor: color.card }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>浮层状态</Text>
        <Select testID="canvas-overlay-target" accessibilityLabel="选择浮层组件" size="sm" items={PREVIEW_OVERLAY_NAMES.map((name) => ({ value: name, title: name }))} value={overlayTarget()} onChange={(value) => { if (value && isPreviewOverlayName(value)) overlayTarget.set(value); }} style={{ width: 160 }} />
        {(["default", "open", "closed"] as const).map((state) => (
          <Button
            testID={`canvas-overlay-state-${state}`}
            size="sm"
            variant={overlayTargetState() === state ? "default" : "outline"}
            label={state === "default" ? "默认关闭" : state === "open" ? "打开" : "关闭"}
            accessibilityLabel={`${overlayTarget()} ${state === "default" ? "默认关闭" : state === "open" ? "强制打开" : "强制关闭"}`}
            onPress={() => applyOverlayState(state)}
          />
        ))}
        <Button testID="canvas-overlay-copy" size="sm" variant="ghost" label={overlayCopied() ? "已复制 URL" : "复制 URL"} accessibilityLabel="复制浮层预览 URL" onPress={copyOverlayUrl} />
        <Text testID="canvas-overlay-url" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`URL · ${overlayUrlText()}`}</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`参数 ?${PREVIEW_OVERLAY_QUERY_PARAM}=Name:open|closed；默认关闭，多个用逗号`}</Text>
      </View>
      <Text testID="canvas-focus-status" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{status()}</Text>
    </View>
    <View testID="canvas-viewport" style={{ flex: 1, position: "relative", overflow: "hidden", backgroundColor: color.background }} onWheel={onWheel} onPinch={onPinch} onStartShouldSetResponder={() => false} onStartShouldSetResponderCapture={() => false} onMoveShouldSetResponder={(_event, gesture) => gesture.numberActiveTouches >= 2 || Math.abs(gesture.dx) > 6 || Math.abs(gesture.dy) > 6} onMoveShouldSetResponderCapture={(_event, gesture) => gesture.numberActiveTouches >= 2 || Math.abs(gesture.dx) > 6 || Math.abs(gesture.dy) > 6} onResponderGrant={(event) => { beginGesture(event); return true; }} onResponderMove={moveGesture} onResponderRelease={endGesture} onResponderTerminate={endGesture} onLayout={(event) => {
      const size = { width: event.bounds.size.width, height: event.bounds.size.height };
      const origin = cameraOrigin();
      const previous = viewport();
      viewport.set(size);
      const pendingFit = fitOnLayout();
      const pendingFocus = focusOnLayout();
      if (initialView()) {
        initialView.set(false);
        fitOnLayout.set(false);
        camera.set(clampCamera({ scale: 0.75, panX: space["2xl"], panY: space["2xl"] }, world(), size, origin));
        // The canvas is a keyboard tool surface: give it focus on mount so
        // + - 0 F Home End work without a preliminary background click.
        try { surface?.focus(); } catch { /* a host that cannot focus yet */ }
        maybeFocusForcedModal();
        return;
      }
      maybeFocusForcedModal();
      if (pendingFit) { fitOnLayout.set(false); camera.set(fitCamera(world(), size, origin)); return; }
      if (pendingFocus) { focusOnLayout.set(null); centerOnCard(pendingFocus, size); return; }
      if (!(previous.width > 0) || !(previous.height > 0) || (Math.abs(previous.width - size.width) <= 0.5 && Math.abs(previous.height - size.height) <= 0.5)) return;
      // The viewport changed size (a window resize, or a header reflow). The design's rule is center preservation, so the world point under the old center stays under the new one; Fit mode refits instead.
      // The finite-world clamp is recorded on the row, never silently reported as an exact center.
      if (fitMode()) { camera.set(fitCamera(world(), size, origin)); return; }
      camera.set(resizeCamera(camera(), previous, size, world(), origin).camera);
    }}>
      <View testID="canvas-camera-surface" ref={(node) => { surface = node; }} focusable accessibilityLabel="components canvas 背景 · 滚轮平移/缩放，双指捏合缩放，拖拽平移，键盘 + - 0 F Home End Escape" style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0, zIndex: 0 }} focusStyle={{ borderWidth: 1, borderColor: color.primary }} onKeyDown={onCameraKey} onKeyUp={onCameraKeyUp} onPress={() => surface?.focus()} onFocus={() => surfaceFocused.set(true)} onBlur={() => surfaceFocused.set(false)} />
      <View onLayout={(event) => { frames.camera = event.bounds; }} style={{ position: "absolute", top: space.lg, left: space.lg, zIndex: 1, pointerEvents: "box-none", transformOrigin: "top left", transform: [{ translateX: camera().panX }, { translateY: camera().panY }, { scale: camera().scale }] }}>
        <View testID="canvas-world" style={{ width: CANVAS_WORLD_BOUNDS.width, padding: space["2xl"], gap: space["2xl"], pointerEvents: "box-none" }} onLayout={(event) => { frames.world = event.bounds; world.set({ width: event.bounds.size.width, height: event.bounds.size.height }); worldMeasured.set(true); maybeFocusForcedModal(); }}>
          {visibleGroups().map((group) => <View onLayout={(event) => { frames.groups[group.id] = event.bounds; }} style={{ gap: space.lg, pointerEvents: "box-none" }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.xs }}>
              <View style={{ width: 3, height: typeScale.lg, borderRadius: radius.pill, backgroundColor: color.primary }} />
              <Text style={{ fontSize: typeScale.xl, fontWeight: weight.bold, color: color.foreground }}>{group.label}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${entriesByGroup(group.id).length} 个组件`}</Text>
            </View>
            <View onLayout={(event) => { frames.rows[group.id] = event.bounds; }} style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xl, pointerEvents: "box-none" }}>{entriesByGroup(group.id).map((entry) => <CanvasCard entry={entry} focused={focusId() === entry.id} options={{ ...(focusId() === entry.id ? { stateId, variantId } : {}), anchoredPopupRequest: openAnchoredPopupBay, previewRegistry: props.previewRegistry }} overlayOpen={isAnchoredPopupBay(entry.id) ? undefined : () => overlayOpenFor(entry.id)} onFocus={() => focusEntry(entry.id)} onLayout={(event) => { frames.cards[entry.id] = event.bounds; maybeFocusForcedModal(); }} />)}</View>
          </View>)}
        </View>
      </View>
      <If when={focusedEntry() !== null}>
        <View testID="canvas-inspector" style={compact() ? { position: "absolute", left: space.md, right: space.md, bottom: space.md, zIndex: 2, padding: space.lg, gap: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.panel } : { position: "absolute", top: space.lg, right: space.lg, width: 320, zIndex: 2, padding: space.lg, gap: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.panel }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <View style={{ flex: 1, gap: space.xxs }}>
              <Text testID="canvas-inspector-title" style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{focusedEntry()?.id}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${PREVIEW_SOURCE_LABELS[focusedEntry()?.source ?? "kit"]} · ${focusedEntry()?.category} · ${groupLabel(focusedEntry() ? entryGroup(focusedEntry() as PreviewEntry) : "")}`}</Text>
            </View>
            <Button testID="canvas-inspector-close" size="sm" variant="ghost" label="关闭" accessibilityLabel="关闭详情并返回总览" onPress={fit} />
          </View>
          <Scroll testID="canvas-inspector-body" style={{ maxHeight: compact() ? 300 : 480 }} contentStyle={{ gap: space.md }}>
            <If when={Boolean(focusedEntry()?.note)}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{focusedEntry()?.note}</Text>
            </If>
            <If when={focusedEntry() !== null && isUnsafeLayout(focusedEntry() as PreviewEntry)}>
              <View style={{ padding: space.md, gap: space.xs, borderWidth: 1, borderColor: alpha(color.warning, 0.35), borderRadius: radius.md, backgroundColor: alpha(color.warning, 0.06) }}>
                <Text style={{ fontSize: typeScale.sm, color: color.warning, fontWeight: weight.medium }}>此布局预览不自动挂载</Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>此预览触发的存储写入尚未隔离，避免污染生产设置。</Text>
              </View>
            </If>
            <If when={focusedEntry() !== null && !isUnsafeLayout(focusedEntry() as PreviewEntry)}>
              <View style={{ gap: space.md }}>
                <If when={(focusedEntry()?.variants.length ?? 0) > 1}>
                  <View style={{ gap: space.xs }}>
                    <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`变体 · ${focusedEntry()?.variants.length ?? 0}`}</Text>
                    <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
                      {focusedEntry()?.variants.map((variant) => <Button testID={`canvas-variant-${variant.id}`} size="sm" variant={variantId() === variant.id ? "default" : "outline"} label={variant.id} onPress={() => variantId.set(variant.id)} />)}
                    </View>
                  </View>
                </If>
                <View style={{ gap: space.xs }}>
                  <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{`状态 · ${supportedStates(focusedEntry()).length}`}</Text>
                  <View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
                    {supportedStates(focusedEntry()).map((id) => <Button testID={`canvas-state-${id}`} size="sm" variant={stateId() === id ? "default" : "outline"} label={id} onPress={() => stateId.set(id)} />)}
                  </View>
                </View>
              </View>
            </If>
            <View style={{ gap: space.xxs, paddingTop: space.sm, borderTopWidth: 1, borderColor: alpha(color.border, 0.6) }}>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`来源 · ${focusedEntry()?.source ?? "kit"}`}</Text>
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`所属分组 · ${groupLabel(focusedEntry()?.group ?? "")}`}</Text>
              <If when={focusedEntry()?.id === "ContainerProof"}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>容器宽度 · 320 / 720</Text>
              </If>
              <If when={isPreviewOverlayName(focusedEntry()?.id ?? "")}>
                <View testID="canvas-inspector-overlay" style={{ gap: space.xxs }}>
                  <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{`浮层状态 · ${overlayControlState(overlayControl(), (focusedEntry()?.id ?? "Dialog") as PreviewOverlayName)}`}</Text>
                  <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{`用顶部浮层控制或 URL · ${overlayUrlText()}`}</Text>
                </View>
              </If>
            </View>
          </Scroll>
        </View>
      </If>
      <If when={anchoredBayEntry() !== null}>
        <View testID="canvas-popup-bay" style={compact() ? { position: "absolute", left: space.sm, right: space.sm, top: space.sm, zIndex: 3, padding: space.md, gap: space.sm, borderWidth: 1, borderColor: color.border, borderRadius: radius.lg, backgroundColor: color.panel } : { position: "absolute", left: space.lg, bottom: space.lg, zIndex: 3, width: 420, padding: space.xl, gap: space.md, borderWidth: 1, borderColor: color.border, borderRadius: radius.xl, backgroundColor: color.panel }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <View style={{ flex: 1, gap: space.xxs }}>
              <Text testID="canvas-popup-bay-title" style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{`无变换弹层预览 · ${anchoredBayEntry()?.id ?? ""}`}</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>位于画布 transform 之外，弹出层按真实触发位置锚定</Text>
            </View>
            <Button testID="canvas-popup-bay-close" size="sm" variant="outline" label="关闭" onPress={() => applyOverlayState("closed", overlayTarget())} />
          </View>
          <View style={{ padding: space.lg, borderWidth: 1, borderColor: alpha(color.border, 0.5), borderRadius: radius.lg, backgroundColor: color.background }}>
            <ErrorBoundary fallback={(error, reset) => <View style={{ gap: space.xs }}><Text style={{ fontSize: typeScale.sm, color: color.warning }}>{`弹层预览失败：${error instanceof Error ? error.message : String(error)}`}</Text><Button testID="canvas-popup-bay-retry" size="sm" variant="outline" label="重试" onPress={() => reset()} /></View>}>
              <EntryScenario entry={anchoredBayEntry() as PreviewEntry} options={{ overlayOpen: () => true, previewRegistry: props.previewRegistry }} />
            </ErrorBoundary>
          </View>
        </View>
      </If>
    </View>
    <View testID="canvas-status-bar" style={{ paddingHorizontal: space.xl, paddingVertical: space.sm, borderTopWidth: 1, borderColor: color.border }}><Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>拖拽空白平移 · 滚轮平移 · Ctrl/⌘ + 滚轮缩放 · Fit 返回总览 · Reset 回到初始视图</Text></View>
  </View>;
}
