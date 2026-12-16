import { host, Text, UrlScheme, View, effect, setColorScheme, signal, type ViewRef } from "nsh";
import { alpha, color, radius, space, typeScale, weight } from "../../../src/ui/kit/tokens";
import { Button } from "../../../src/ui/kit/components/button";
import { CanvasCard } from "../components-canvas";
import { COMPONENTS_MANIFEST, type PreviewEntry } from "../preview-manifest";
import { KIT_GROUPS } from "../../kit-manifest";
import { isPresentationLayerOnly } from "./presentation-targets";
import { LayerSpecimen } from "./layer-specimens";
import {
  clampCamera,
  fitCamera,
  focusOffset,
  resizeCamera,
  zoomAt,
  zoomFloor,
  type Camera,
  type CanvasSize,
  type Point,
} from "../components-canvas";
import {
  isPreviewOverlayName,
  overlayControlOpen,
  overlayControlState,
  parseOverlayControl,
  type PreviewOverlayControl,
} from "../overlay-control";
import type { SyncState } from "./chrome-app";

type LayoutFrame = { origin: Point; size: { width: number; height: number } };
type WorldFocusHint = { requiresHorizontalPan: boolean; requiresVerticalPan: boolean };

const ORIGIN: Point = { x: 0, y: 0 };

const post = (name: string, data: unknown) => {
  if (host.available()) host.post(name, data as any);
};

function LayerSpecimenCard(props: { entry: PreviewEntry; focused?: boolean; overlayState?: string; variantId?: string; stateId?: string; onLayout?: (event: { bounds: LayoutFrame }) => void; onPresent: () => void }) {
  const entry = props.entry;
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
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${entry.source === "preview" ? "Preview" : "Kit"} · ${entry.tags.join(" / ")}`}</Text>
      </View>
      <View style={{ paddingHorizontal: space.sm, paddingVertical: space.xxs, borderRadius: radius.pill, backgroundColor: alpha(color.primary, 0.14) }}>
        <Text style={{ fontSize: typeScale.xs, fontWeight: weight.semibold, color: color.primary }}>{`TopLayer${props.overlayState ? ` · ${props.overlayState}` : ""}`}</Text>
      </View>
    </View>
    {entry.note ? <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{entry.note}</Text> : null}
    <LayerSpecimen entryId={entry.id} variantId={props.variantId} stateId={props.stateId} />
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
      <Text style={{ flex: 1, fontSize: typeScale.xs, color: color.mutedForeground }}>结果图层 · 点击“展示”体验真实交互</Text>
      <Button testID={`canvas-present-${entry.id}`} size="sm" variant="outline" label="展示" accessibilityLabel={`打开展示 ${entry.id} playground`} onPress={props.onPresent} />
    </View>
  </View>;
}

/** World player: the card world only. Its whole NSH root is CSS-transformed by the page. */
export function CanvasWorldApp() {
  const initialUrl = UrlScheme.url() ?? "/";
  const initialSearch = new URL(initialUrl, "http://local").search;
  const initialParams = new URLSearchParams(initialSearch);
  const theme = signal<"dark" | "light">(initialParams.get("theme") === "light" ? "light" : "dark");
  setColorScheme(theme());

  const overlayControl = signal<PreviewOverlayControl>(parseOverlayControl(initialSearch));
  const focusId = signal<string | null>(null);
  const stateId = signal("default");
  const variantId = signal("no-variants");

  const world = signal<CanvasSize>({ width: 1600, height: 4200 });
  const viewport = signal<CanvasSize>({ width: 1440, height: 700 });
  const camera = signal<Camera>({ scale: 0.75, panX: 24, panY: 24 });
  const fitMode = signal(false);
  const focusHint = signal<WorldFocusHint | null>(null);
  const surfaceFocused = signal(false);
  const worldMeasured = signal(false);
  const viewportKnown = signal(false);
  const cameraReady = signal(false);
  const pendingFocus = signal<string | null>(null);

  const frames: {
    world?: LayoutFrame;
    groups: Partial<Record<string, LayoutFrame>>;
    rows: Partial<Record<string, LayoutFrame>>;
    cards: Partial<Record<string, LayoutFrame>>;
  } = { groups: {}, rows: {}, cards: {} };
  let surface: ViewRef | null = null;
  type GestureCapture = { x: number; y: number };

  const centerOnCard = (id: string, view = viewport()) => {
    const entry = COMPONENTS_MANIFEST.find((candidate) => candidate.id === id);
    if (!entry) return false;
    const worldFrame = frames.world;
    const group = frames.groups[entry.group];
    const row = frames.rows[entry.group];
    const card = frames.cards[id];
    if (!worldFrame || !group || !row || !card) return false;
    const cardLeft = worldFrame.origin.x + group.origin.x + row.origin.x + card.origin.x;
    const cardTop = worldFrame.origin.y + group.origin.y + row.origin.y + card.origin.y;
    const horizontal = focusOffset(view.width, card.size.width);
    const vertical = focusOffset(view.height, card.size.height);
    fitMode.set(false);
    camera.set(clampCamera({ scale: 1, panX: horizontal.position - cardLeft, panY: vertical.position - cardTop }, world(), view, ORIGIN));
    focusHint.set({
      requiresHorizontalPan: card.size.width > view.width - 12,
      requiresVerticalPan: card.size.height > view.height - 12,
    });
    return true;
  };

  const maybeStartCamera = () => {
    if (cameraReady() || !worldMeasured() || !viewportKnown()) return;
    cameraReady.set(true);
    fitMode.set(false);
    camera.set(clampCamera({ scale: 0.75, panX: 24, panY: 24 }, world(), viewport(), ORIGIN));
  };

  const focusRequest = (id: string) => {
    post("preview.focusRequest", { id });
  };

  const moveCamera = (dx: number, dy: number) => {
    fitMode.set(false);
    camera.set(clampCamera({ ...camera(), panX: camera().panX + dx, panY: camera().panY + dy }, world(), viewport(), ORIGIN));
  };

  const setScale = (next: number, anchor: Point = { x: viewport().width / 2, y: viewport().height / 2 }) => {
    fitMode.set(false);
    camera.set(clampCamera(zoomAt(camera(), next, anchor, ORIGIN, zoomFloor(world(), viewport())), world(), viewport(), ORIGIN));
  };

  if (host.available()) {
    host.on("preview.sync", (raw) => {
      const data = raw as Partial<SyncState> | null;
      if (!data) return;
      if (data.theme === "light" || data.theme === "dark") {
        theme.set(data.theme);
        setColorScheme(data.theme);
      }
      if (data.overlayControl) overlayControl.set(data.overlayControl);
      const previousFocus = focusId();
      focusId.set(data.focusId ?? null);
      stateId.set(data.stateId ?? "default");
      variantId.set(data.variantId ?? "no-variants");
      if (data.focusId) {
        if (data.focusId !== previousFocus) {
          if (!centerOnCard(data.focusId)) pendingFocus.set(data.focusId);
        }
      } else {
        focusHint.set(null);
        pendingFocus.set(null);
      }
    });
    host.on("preview.command", (raw) => {
      const command = raw as { type?: string; id?: string; value?: number } | null;
      if (!command) return;
      if (command.type === "fit") {
        focusHint.set(null);
        pendingFocus.set(null);
        fitMode.set(true);
        camera.set(fitCamera(world(), viewport(), ORIGIN, 32));
      } else if (command.type === "setScale") {
        setScale(command.value ?? 1);
      } else if (command.type === "focus" && command.id) {
        if (!centerOnCard(command.id)) pendingFocus.set(command.id);
      }
    });
    host.on("preview.gesture", (raw) => {
      const gesture = raw as { type?: string; dx?: number; dy?: number; anchor?: Point; factor?: number; ratio?: number } | null;
      if (!gesture) return;
      if (gesture.type === "pan") {
        moveCamera(gesture.dx ?? 0, gesture.dy ?? 0);
      } else if (gesture.type === "zoom" && gesture.anchor) {
        const factor = gesture.factor ?? 1;
        setScale(camera().scale * factor, gesture.anchor);
      } else if (gesture.type === "pinch" && gesture.anchor) {
        fitMode.set(false);
        const zoomed = zoomAt(camera(), camera().scale * (gesture.ratio ?? 1), gesture.anchor, ORIGIN, zoomFloor(world(), viewport()));
        camera.set(clampCamera({ scale: zoomed.scale, panX: zoomed.panX + (gesture.dx ?? 0), panY: zoomed.panY + (gesture.dy ?? 0) }, world(), viewport(), ORIGIN));
      }
    });
    host.on("preview.viewport", (raw) => {
      const data = raw as { width?: number; height?: number } | null;
      if (!data || !(data.width && data.height)) return;
      const next = { width: data.width, height: data.height };
      const previous = viewport();
      viewport.set(next);
      viewportKnown.set(true);
      if (!cameraReady()) {
        maybeStartCamera();
        return;
      }
      if (fitMode()) {
        camera.set(fitCamera(world(), next, ORIGIN, 32));
      } else if (previous.width > 0 && previous.height > 0) {
        const focused = focusId();
        if (!(focused && centerOnCard(focused, next))) {
          camera.set(resizeCamera(camera(), previous, next, world(), ORIGIN).camera);
        }
      }
    });
  }

  effect(() => {
    const cam = camera();
    post("preview.camera", { ...cam, fitMode: fitMode(), focusHint: focusHint() });
  });

  const overlayOpenFor = (id: string) => overlayControlOpen(overlayControl(), id);

  const background = <View testID="canvas-world-surface" ref={(node) => { surface = node; }} focusable accessibilityLabel="components canvas background" style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0, zIndex: 0, width: 1600, height: world().height }} focusStyle={{ borderWidth: 1, borderColor: color.primary }}
    onPress={() => surface?.focus()}
    onFocus={() => surfaceFocused.set(true)}
    onBlur={() => surfaceFocused.set(false)}
    onKeyDown={(event) => {
      if (event.key === "+" || event.key === "=") setScale(camera().scale * 1.2);
      else if (event.key === "-") setScale(camera().scale / 1.2);
      else if (event.key === "f" || event.key === "F") { fitMode.set(true); camera.set(fitCamera(world(), viewport(), ORIGIN, 32)); }
      else if (event.key === "ArrowLeft") moveCamera(48, 0);
      else if (event.key === "ArrowRight") moveCamera(-48, 0);
      else if (event.key === "ArrowUp") moveCamera(0, 48);
      else if (event.key === "ArrowDown") moveCamera(0, -48);
    }}
  />;

  return <View testID="canvas-world-root" style={{ flex: 1, width: 1600, backgroundColor: color.background }}>
    {background}
    <View testID="canvas-world-content" onLayout={(event) => {
      frames.world = event.bounds;
      world.set({ width: event.bounds.size.width, height: event.bounds.size.height });
      worldMeasured.set(true);
      post("preview.worldSize", { width: event.bounds.size.width, height: event.bounds.size.height });
      const waiting = pendingFocus();
      if (waiting) {
        pendingFocus.set(null);
        if (centerOnCard(waiting)) return;
      }
      maybeStartCamera();
    }} style={{ width: 1600, padding: space["2xl"], gap: space["2xl"], pointerEvents: "box-none", zIndex: 1 }}>
      {KIT_GROUPS.map((group) => <View onLayout={(event) => { frames.groups[group.id] = event.bounds; }} style={{ gap: space.lg, pointerEvents: "box-none" }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.xs }}>
          <View style={{ width: 3, height: typeScale.lg, borderRadius: radius.pill, backgroundColor: color.primary }} />
          <Text style={{ fontSize: typeScale.xl, fontWeight: weight.bold, color: color.foreground }}>{group.label}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{`${entriesByGroup(group.id).length} 个组件`}</Text>
        </View>
        <View onLayout={(event) => { frames.rows[group.id] = event.bounds; }} style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "flex-start", gap: space.xl, pointerEvents: "box-none" }}>
          {entriesByGroup(group.id).map((entry) => isPresentationLayerOnly(entry.id)
            ? <LayerSpecimenCard entry={entry} focused={focusId() === entry.id} overlayState={isPreviewOverlayName(entry.id) ? overlayControlState(overlayControl(), entry.id) : "layer"} variantId={focusId() === entry.id ? variantId() : ""} stateId={focusId() === entry.id ? stateId() : "default"} onLayout={(event) => { frames.cards[entry.id] = event.bounds; }} onPresent={() => post("preview.presentRequest", { entryId: entry.id })} />
            : <CanvasCard entry={entry} focused={focusId() === entry.id} options={focusId() === entry.id ? { stateId, variantId } : undefined} overlayOpen={() => overlayOpenFor(entry.id)} onFocus={() => focusRequest(entry.id)} onPresent={() => post("preview.presentRequest", { entryId: entry.id })} onLayout={(event) => { frames.cards[entry.id] = event.bounds; }} />)}
        </View>
      </View>)}
    </View>
  </View>;
}

function entriesByGroup(group: string): PreviewEntry[] {
  return COMPONENTS_MANIFEST.filter((entry) => entry.group === group);
}
