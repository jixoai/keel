import { expect, open, test } from "nsh/test";

/** Target probe (same pattern as src/ui/kit/components/b2-forms.test.tsx):
 * the TUI host lays inputs out on a character grid (the inner control is one
 * 16px text cell), so the sg 36pt/34pt pixel height assertion runs on
 * headless/web where the pixel geometry is real; the terminal keeps the
 * role/label/count assertions and the TUI-truth height check. */
async function targetTerminal(): Promise<boolean> {
  const probe = await open("../src/screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return (JSON.parse(probe.texts().join("\n")) as { idiom?: string }).idiom === "terminal";
}
import { resolvedEntrySource } from "./ComponentsPreview";
import { KIT_MANIFEST } from "./kit-manifest";
import { CANVAS_CAMERA_ORIGIN, CANVAS_CARD_STEP_KEYS, CANVAS_FOCUS_INSET, canvasSchemeFromSearch, cardStepIndex, clampCamera, fitCamera, fitScale, focusOffset, pinchAt, pinchTouches, resizeCamera, wheelScale, zoomAt, zoomFloor, type Camera } from "./preview/components-canvas";

const anchorDrift = (camera: Camera, anchor: { x: number; y: number }, next: Camera) => {
  const world = { x: (anchor.x - CANVAS_CAMERA_ORIGIN.x - camera.panX) / camera.scale, y: (anchor.y - CANVAS_CAMERA_ORIGIN.y - camera.panY) / camera.scale };
  return {
    x: Math.abs(next.panX + CANVAS_CAMERA_ORIGIN.x + world.x * next.scale - anchor.x),
    y: Math.abs(next.panY + CANVAS_CAMERA_ORIGIN.y + world.y * next.scale - anchor.y),
  };
};

test("zoomAt keeps a pointer anchor fixed for unclamped modifier-wheel steps", () => {
  const camera = { scale: 1, panX: 432, panY: 123.5 };
  const anchor = { x: 40, y: 620 };
  for (const next of [1.1, 1.21, 0.9, 0.72, 0.5]) {
    const zoomed = zoomAt(camera, next, anchor);
    const drift = anchorDrift(camera, anchor, zoomed);
    expect(zoomed.scale).toBe(next);
    expect(drift.x).toBeLessThanOrEqual(1e-9);
    expect(drift.y).toBeLessThanOrEqual(1e-9);
  }
});

test("zoomAt keeps the viewport center fixed for the +/− buttons", () => {
  const camera = { scale: 1, panX: 432, panY: 123.5 };
  const center = { x: 640, y: 446.5 };
  const zoomed = zoomAt(camera, 1.2, center);
  const drift = anchorDrift(camera, center, zoomed);
  expect(drift.x).toBeLessThanOrEqual(1e-9);
  expect(drift.y).toBeLessThanOrEqual(1e-9);
  // The 12px wrapper origin is the whole point: ignoring it drifts by origin * (nextScale − 1).
  const withoutOrigin = zoomAt(camera, 1.2, center, { x: 0, y: 0 });
  expect(Math.abs(Math.abs(withoutOrigin.panX - zoomed.panX) - 2.4)).toBeLessThanOrEqual(1e-9);
});

test("clampCamera centers a world smaller than the viewport", () => {
  const camera = clampCamera({ scale: 0.5, panX: -500, panY: 500 }, { width: 100, height: 100 }, { width: 400, height: 300 }, { x: 12, y: 12 });
  expect(camera.panX).toBe(163);
  expect(camera.panY).toBe(113);
});

test("clampCamera keeps a quarter of the scaled world visible, capped at half the viewport", () => {
  const world = { width: 1000, height: 800 };
  const viewport = { width: 400, height: 300 };
  const origin = { x: 12, y: 12 };
  // scaled 1000x800 > viewport: quarter is 250x200, but viewport half caps at 200x150.
  const leftTop = clampCamera({ scale: 1, panX: -10000, panY: -10000 }, world, viewport, origin);
  expect(origin.x + leftTop.panX + world.width).toBe(200);
  expect(origin.y + leftTop.panY + world.height).toBe(150);
  const rightBottom = clampCamera({ scale: 1, panX: 10000, panY: 10000 }, world, viewport, origin);
  expect(origin.x + rightBottom.panX).toBe(200);
  expect(origin.y + rightBottom.panY).toBe(150);
  // scaled 500x400: a quarter of the scaled world is 125x100, both below half the viewport.
  const scaled = clampCamera({ scale: 0.5, panX: 10000, panY: 10000 }, world, viewport, origin);
  expect(origin.x + scaled.panX).toBe(400 - 125);
  expect(origin.y + scaled.panY).toBe(300 - 100);
});

test("fitCamera keeps the normative 32px inset on a narrow viewport instead of clamping up to 0.1", () => {
  // The measured 375x667 packaged geometry: viewport 375x336, world 1600x3185, Fit driven by height.
  const world = { width: 1600, height: 3185 };
  const viewport = { width: 375, height: 336 };
  const origin = { x: 12, y: 12 };
  const camera = fitCamera(world, viewport, origin);
  const bounds = { left: origin.x + camera.panX, top: origin.y + camera.panY, right: origin.x + camera.panX + world.width * camera.scale, bottom: origin.y + camera.panY + world.height * camera.scale };
  // fitScale = (336 − 64)/3185 ≈ 0.0854, below the 0.1 floor; Fit must use min(0.1, fitScale) and keep the 32px top/bottom inset.
  expect(Math.abs(camera.scale - (viewport.height - 64) / world.height)).toBeLessThanOrEqual(1e-9);
  expect(camera.scale).toBeLessThan(0.1);
  expect(Math.abs(bounds.top - 32)).toBeLessThanOrEqual(1);
  expect(Math.abs(viewport.height - bounds.bottom - 32)).toBeLessThanOrEqual(1);
  // Height drove the fit, so width has leftover space; the world is still centered horizontally.
  expect(fitScale(world, viewport)).toBeLessThan(0.1);
  expect(Math.abs((bounds.left + bounds.right) / 2 - viewport.width / 2)).toBeLessThanOrEqual(1);
});

test("fitCamera still floors at 0.1 on a viewport Fit can clear", () => {
  const world = { width: 1600, height: 3185 };
  const viewport = { width: 390, height: 513 };
  const camera = fitCamera(world, viewport, { x: 12, y: 12 });
  // fitScale ≈ 0.141 is above 0.1, so Fit keeps it and the tighter (height) axis holds 32px on both sides.
  expect(Math.abs(camera.scale - 0.140973)).toBeLessThanOrEqual(1e-6);
  const top = 12 + camera.panY;
  expect(Math.abs(top - 32)).toBeLessThanOrEqual(1);
  expect(Math.abs(513 - (12 + camera.panY + world.height * camera.scale) - 32)).toBeLessThanOrEqual(1);
});

test("fitCamera centers the measured world origin in the usable viewport", () => {
  const world = { width: 1600, height: 3000 };
  const viewport = { width: 1260, height: 600 };
  const origin = { x: 12, y: 12 };
  const camera = fitCamera(world, viewport, origin);
  expect(origin.x + camera.panX + world.width * camera.scale / 2).toBe(viewport.width / 2);
  expect(origin.y + camera.panY + world.height * camera.scale / 2).toBe(viewport.height / 2);
  expect(world.width * camera.scale).toBeLessThanOrEqual(viewport.width - 64);
  expect(world.height * camera.scale).toBeLessThanOrEqual(viewport.height - 64);
});

test("focusOffset centers a 360px card in the 375px viewport (7.5px symmetric gutter, 0px center error)", () => {
  // The reviewer finding: with a 12px floor on both sides a 360px card landed at left=12 (center 192 vs 187.5: 4.5px error).
  const horizontal = focusOffset(375, 360);
  expect(horizontal.position).toBe(7.5);
  expect(horizontal.clamped).toBe(false);
  const cardCenter = horizontal.position + 360 / 2;
  expect(Math.abs(cardCenter - 375 / 2)).toBeLessThanOrEqual(1);
  // The same rule on the vertical axis: a short card centers, not clamps.
  const vertical = focusOffset(336, 139);
  expect(vertical.position).toBe((336 - 139) / 2);
  expect(vertical.clamped).toBe(false);
  expect(Math.abs(vertical.position + 139 / 2 - 336 / 2)).toBeLessThanOrEqual(1);
});

test("focusOffset preserves the wide-card left clamp and the 12px heading inset", () => {
  // A 760px card in a 390px viewport cannot fit: its heading edge stays at the 12px inset and the rest is a drag target.
  expect(focusOffset(390, 760)).toEqual({ position: CANVAS_FOCUS_INSET, clamped: true });
  expect(focusOffset(390, 760).position).toBe(12);
  // Exactly-fitting and roomy viewports still hold the max gutter and center exactly.
  expect(focusOffset(384, 360)).toEqual({ position: 12, clamped: false });
  expect(focusOffset(1280, 360)).toEqual({ position: 460, clamped: false });
  // A viewport narrower than the card on the vertical axis clamps identically.
  expect(focusOffset(496, 760).clamped).toBe(true);
});

test("wheelScale uses reciprocal zoom steps without round-trip drift", () => {
  expect(wheelScale(wheelScale(1, -1), 1)).toBe(1);
  expect(Math.abs(wheelScale(wheelScale(1.1, 1), -1) - 1.1)).toBeLessThanOrEqual(1e-9);
});

test("resolved alias reports its generated registry source", () => {
  expect(resolvedEntrySource("kit", "ResizablePanelGroup")).toBe("../src/ui/kit/index");
});

test("S2-B deleted the settings shell and the settings pane container", () => {
  const names = KIT_MANIFEST.map((entry) => entry.name);
  expect(names).not.toContain("SettingsShell");
  expect(names).not.toContain("ResizablePane");
});

test("S2-C deleted the workspace shell, sidebar and side pane", () => {
  const names = KIT_MANIFEST.map((entry) => entry.name);
  expect(names).not.toContain("WorkspaceShell");
  expect(names).not.toContain("Sidebar");
  expect(names).not.toContain("SidePane");
});

test("pinchAt keeps the trackpad centroid fixed and applies the host's fractional delta", () => {
  const camera = { scale: 0.8, panX: -40, panY: 96 };
  const world = { width: 1600, height: 2880 };
  const viewport = { width: 900, height: 500 };
  const centroid = { x: 210, y: 330 };
  const zoomed = pinchAt(camera, 0.25, centroid, world, viewport);
  const drift = anchorDrift(camera, centroid, zoomed);
  expect(Math.abs(zoomed.scale - 1)).toBeLessThanOrEqual(1e-9);
  expect(drift.x).toBeLessThanOrEqual(1e-9);
  expect(drift.y).toBeLessThanOrEqual(1e-9);
});

test("pinchAt clamps at the declared zoom bounds instead of overshooting", () => {
  const world = { width: 1600, height: 2880 };
  const viewport = { width: 900, height: 500 };
  const camera = { scale: 4, panX: 0, panY: 0 };
  const outward = pinchAt(camera, 1.5, { x: 10, y: 10 }, world, viewport);
  expect(outward.scale).toBe(2);
  expect(pinchAt({ scale: 0.2, panX: 0, panY: 0 }, -1.2, { x: 10, y: 10 }, world, viewport).scale).toBe(0.1);
});

test("pinchTouches anchors the start centroid's world point under the moving centroid", () => {
  const start = { scale: 1, panX: -120, panY: -64 };
  const world = { width: 1600, height: 2880 };
  const viewport = { width: 800, height: 600 };
  const from = { x: 300, y: 240 };
  const to = { x: 360, y: 210 };
  const next = pinchTouches(start, 1.5, from, to, world, viewport);
  expect(Math.abs(next.scale - 1.5)).toBeLessThanOrEqual(1e-9);
  // The world point under `from` must land exactly under `to`.
  const worldAtFrom = { x: (from.x - CANVAS_CAMERA_ORIGIN.x - start.panX) / start.scale, y: (from.y - CANVAS_CAMERA_ORIGIN.y - start.panY) / start.scale };
  expect(Math.abs(CANVAS_CAMERA_ORIGIN.x + next.panX + worldAtFrom.x * next.scale - to.x)).toBeLessThanOrEqual(1e-9);
  expect(Math.abs(CANVAS_CAMERA_ORIGIN.y + next.panY + worldAtFrom.y * next.scale - to.y)).toBeLessThanOrEqual(1e-9);
});

test("pinchTouches holds the camera for a stationary two-finger touch (ratio 1, no centroid move)", () => {
  const start = { scale: 1.3, panX: -88, panY: -210 };
  const viewport = { width: 390, height: 500 };
  const world = { width: 1600, height: 2880 };
  const next = pinchTouches(start, 1, { x: 120, y: 300 }, { x: 120, y: 300 }, world, viewport);
  // A round trip through the anchor formula leaves floating-point noise at most, never a real move.
  expect(Math.abs(next.scale - start.scale)).toBeLessThanOrEqual(1e-9);
  expect(Math.abs(next.panX - start.panX)).toBeLessThanOrEqual(1e-9);
  expect(Math.abs(next.panY - start.panY)).toBeLessThanOrEqual(1e-9);
});

test("resizeCamera keeps the old center's world point at the new viewport center", () => {
  const camera = { scale: 1, panX: -400, panY: -1200 };
  const world = { width: 4096, height: 4096 };
  const previous = { width: 800, height: 500 };
  const next = { width: 600, height: 420 };
  const resized = resizeCamera(camera, previous, next, world);
  const center = { x: (previous.width / 2 - CANVAS_CAMERA_ORIGIN.x - camera.panX) / camera.scale, y: (previous.height / 2 - CANVAS_CAMERA_ORIGIN.y - camera.panY) / camera.scale };
  expect(resized.center).toEqual(center);
  expect(Math.abs(CANVAS_CAMERA_ORIGIN.x + resized.camera.panX + center.x * resized.camera.scale - next.width / 2)).toBeLessThanOrEqual(1e-9);
  expect(Math.abs(CANVAS_CAMERA_ORIGIN.y + resized.camera.panY + center.y * resized.camera.scale - next.height / 2)).toBeLessThanOrEqual(1e-9);
  expect(resized.camera.scale).toBe(camera.scale);
  expect(resized.clamped).toEqual({ x: false, y: false });
});

test("resizeCamera reports the axis the finite world edge clamped", () => {
  // Preserving a center the finite world edge cannot reach is the one legitimate drift: it must be reported, not hidden.
  const world = { width: 2000, height: 2000 };
  const resized = resizeCamera({ scale: 1, panX: 10000, panY: 10000 }, { width: 400, height: 400 }, { width: 900, height: 900 }, world);
  expect(resized.clamped).toEqual({ x: true, y: true });
  // A 2000px world at 900px viewport: quarter (500) is capped at half the viewport (450), so the edge sits at the center.
  expect(CANVAS_CAMERA_ORIGIN.x + resized.camera.panX).toBe(450);
  expect(CANVAS_CAMERA_ORIGIN.y + resized.camera.panY).toBe(450);
});

test("resizeCamera reports clamping per axis instead of coupling both axes", () => {
  const world = { width: 2000, height: 2000 };
  const previous = { width: 400, height: 400 };
  const next = { width: 900, height: 900 };
  const xOnly = resizeCamera({ scale: 1, panX: 10000, panY: -100 }, previous, next, world);
  expect(xOnly.clamped).toEqual({ x: true, y: false });
  const yOnly = resizeCamera({ scale: 1, panX: 100, panY: 10000 }, previous, next, world);
  expect(yOnly.clamped).toEqual({ x: false, y: true });
});

test("cardStepIndex wraps both ways and opens the sequence when nothing is focused", () => {
  expect(cardStepIndex(-1, 1, 5)).toBe(0);
  expect(cardStepIndex(-1, -1, 5)).toBe(4);
  expect(cardStepIndex(4, 1, 5)).toBe(0);
  expect(cardStepIndex(0, -1, 5)).toBe(4);
  expect(cardStepIndex(2, 1, 5)).toBe(3);
  expect(cardStepIndex(0, 1, 0)).toBe(-1);
});

test("card step keys are not the pagination demo's 上一页/下一页 labels", () => {
  // The capture's negative control rejects next/previous affordances labelled like the pagination kit; the camera keys must never read as those controls.
  expect(CANVAS_CARD_STEP_KEYS.next).toBe("]");
  expect(CANVAS_CARD_STEP_KEYS.previous).toBe("[");
});

test("TUI: ContainerProof renders its real 720px 2-column renderer", async () => {
  const app = await open("./ComponentsCanvasHarness.tsx", { width: 1440, height: 2400 });
  const page = app.texts().join("\n");
  expect(page).toContain("Preview · Composites · 复合组件");
  expect(page).toContain("720px 容器 · 2 列");
  expect(page).not.toContain("ContainerProof · BLOCKED");
  expect(page).not.toContain("BLOCKED · storage isolation unavailable");
  // sg InputGroup's button is an icon-only IconButton named by its label; the
  // text is not painted, the accessible name carries it.
  expect(page).toContain("https://");
  expect(app.count("id:canvas-inputgroup-input")).toBe(1);
  expect(app.count("id:canvas-inputgroup-textarea")).toBe(1);
  expect(app.count("id:canvas-inputgroup-button")).toBe(1);
  expect(app.accessibility("id:canvas-inputgroup-input")?.label).toBe("api.example.test");
  expect(app.accessibility("id:canvas-inputgroup-textarea")?.label).toBe("输入说明…");
  expect(app.accessibility("id:canvas-inputgroup-button")?.label).toBe("检查");
  // The default InputGroup preview variant is the sg inline 36pt row; the
  // inner control is 34pt on a pixel target. The terminal grid reports one
  // 16px text cell instead, so the height assertion is pixel-target only.
  const inputHeight = app.layout("id:canvas-inputgroup-input")?.height;
  if (await targetTerminal()) {
    expect(inputHeight).toBe(16);
  } else {
    expect(inputHeight).toBe(34);
  }
});

test("TUI: controlled demos respond through their real controls", async () => {
  const app = await open("./ComponentsCanvasHarness.tsx", { width: 1440, height: 2400 });
  await app.press("id:canvas-button-demo");
  await app.waitFor("text:按下 1 次");
  // sg Checkbox/Switch have no testID; the preview's no-paint wrapper carries
  // the testID and the role selector reaches the real control.
  expect(app.accessibility("role:checkbox[复选]")?.checked).toBe("false");
  await app.press("id:canvas-checkbox-demo >> role:checkbox");
  expect(app.accessibility("role:checkbox[复选]")?.checked).toBe("true");
  expect(app.accessibility("role:switch[开关]")?.checked).toBe("false");
  await app.press("id:canvas-switch-demo >> role:switch");
  expect(app.accessibility("role:switch[开关]")?.checked).toBe("true");
});

test("TUI: window overlays start closed and open via their real trigger inside the card stage (layer=container)", async () => {
  const app = await open("./ComponentsCanvasOverlaysHarness.tsx");
  expect(app.shows("text:对话框内容")).toBe(false);
  expect(app.shows("text:删除这个会话？")).toBe(false);
  expect(app.shows("text:抽屉内容")).toBe(false);
  expect(app.count("id:canvas-overlay-trigger-Dialog")).toBe(1);
  expect(app.count("id:canvas-overlay-trigger-AlertDialog")).toBe(1);
  expect(app.count("id:canvas-overlay-trigger-Sheet")).toBe(1);
  // The real contained layers live inside the positioned stage (never the window layer):
  // the stage-scoped selector proves containment, not just visibility.
  expect(app.count("id:canvas-overlay-stage-Dialog >> role:dialog[对话框]")).toBe(0);
  await app.press("id:canvas-overlay-trigger-Dialog");
  await app.waitFor("text:对话框内容");
  const dialog = app.layout("id:canvas-overlay-stage-Dialog >> role:dialog[对话框]");
  const dialogStage = app.layout("id:canvas-overlay-stage-Dialog")!;
  expect(dialog).not.toBe(null);
  expect(dialog!.x >= dialogStage.x && dialog!.y >= dialogStage.y && dialog!.x + dialog!.width <= dialogStage.x + dialogStage.width && dialog!.y + dialog!.height <= dialogStage.y + dialogStage.height).toBe(true);
  await app.press("id:canvas-overlay-stage-Dialog >> label:关闭");
  await app.waitFor("text:对话框内容", { state: "gone" });
  await app.press("id:canvas-overlay-trigger-AlertDialog");
  await app.waitFor("text:删除这个会话？");
  const alertStage = app.layout("id:canvas-overlay-stage-AlertDialog")!;
  const alert = app.layout("id:canvas-overlay-stage-AlertDialog >> role:alertdialog");
  expect(alert).not.toBe(null);
  expect(alert!.x >= alertStage.x && alert!.y >= alertStage.y && alert!.x + alert!.width <= alertStage.x + alertStage.width && alert!.y + alert!.height <= alertStage.y + alertStage.height).toBe(true);
  await app.press("id:canvas-overlay-stage-AlertDialog >> label:取消");
  await app.waitFor("text:删除这个会话？", { state: "gone" });
  await app.press("id:canvas-overlay-trigger-Sheet");
  await app.waitFor("text:抽屉内容");
  const sheetStage = app.layout("id:canvas-overlay-stage-Sheet")!;
  const sheet = app.layout("id:canvas-overlay-stage-Sheet >> role:dialog");
  expect(sheet).not.toBe(null);
  expect(sheet!.x >= sheetStage.x && sheet!.y >= sheetStage.y && sheet!.x + sheet!.width <= sheetStage.x + sheetStage.width && sheet!.y + sheet!.height <= sheetStage.y + sheetStage.height).toBe(true);
  await app.press("id:canvas-overlay-stage-Sheet >> label:关闭");
  await app.waitFor("text:抽屉内容", { state: "gone" });
});

test("canvasSchemeFromSearch selects light only from ?theme=light and otherwise stays dark", () => {
  expect(canvasSchemeFromSearch("")).toBe("dark");
  expect(canvasSchemeFromSearch("?mode=canvas")).toBe("dark");
  expect(canvasSchemeFromSearch("?mode=canvas&theme=dark")).toBe("dark");
  expect(canvasSchemeFromSearch("?mode=canvas&theme=light")).toBe("light");
  expect(canvasSchemeFromSearch("?theme=light&mode=canvas")).toBe("light");
});
