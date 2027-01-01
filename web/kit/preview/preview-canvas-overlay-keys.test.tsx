// #738 P2-1: canvas camera shortcuts must not fire while a modal/sheet/popup
// layer is open over the canvas — a forced `overlay=Dialog:open` must keep the
// camera still; closing the layer re-arms the camera keys. The same layer state
// is held by a card's contained Dialog/AlertDialog/Sheet, an anchored popup bay
// and a page wrapper's real dialog (`useCanvasModal`), and seen through the
// web-host DOM for top-layer dialogs/popups opened from production state.
//
// Escape is the key-up path (the web host's overlay cancels the keymap binding
// on keydown while a dialog is up, and the surface's raw `onKeyUp` does the
// fit); the delta reviewer caught it firing under a forced Dialog (100% → 4%,
// focus dropped). It is gated on the same `previewLayerOpen()` now. Only a target
// that delivers raw key input (TUI, web, desktops) exercises key-up; the
// headless phone engine never sends it, so the key-up case skips there rather
// than passing vacuously.
import { expect, open, test } from "nsh/test";

/** Target facts, read from the probe harness relative to this test file (the
 * project helper resolves its harness relative to `web/src/screens`). */
async function targetFacts(): Promise<{ os?: string; idiom?: string }> {
  const probe = await open("../../src/screens/native-target-probe.harness.tsx");
  await probe.waitFor("id:native-target-probe");
  return JSON.parse(probe.texts().join("\n")) as { os?: string; idiom?: string };
}

/** The full host bundles both registries (~5.8 MB); on a loaded machine its
 * first render can miss nsh's fixed 5 s headless budget. Retry only that
 * transient timeout, never a real assertion or app error. */
async function openFull(entry: string, attempt = 0): Promise<Awaited<ReturnType<typeof open>>> {
  try {
    return await open(entry, { width: 1280, height: 800, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  } catch (error) {
    if (attempt < 2 && String(error).includes("rendered nothing")) return openFull(entry, attempt + 1);
    throw error;
  }
}

const pct = (app: Awaited<ReturnType<typeof open>>) =>
  app.texts().filter((line) => /^[0-9]+%$/.test(line.trim()));
const status = (app: Awaited<ReturnType<typeof open>>) =>
  app.texts().find((line) => line.startsWith("浏览 ·") || line.startsWith("已聚焦 ·")) ?? "";

/** Key-up (Escape → fit) only reaches the surface on a target that delivers raw
 * key input: the terminal grid and desktop/web hosts do; the default headless
 * phone engine does not, so that one case skips there instead of passing with
 * zero assertions. */
const target = await targetFacts();
const keyUpTest = target.idiom === "terminal" || target.idiom === "desktop" || target.os === "web" ? test : test.skip;

test("TUI: canvas camera keys stay off while a forced Dialog overlay is open and re-arm on close", async () => {
  const app = await openFull("../../preview-canvas-overlay.harness.tsx");
  await app.waitFor("id:canvas-root", { timeout: 30_000 });
  // Wait for the forced overlay's card focus to settle (its center-on-card
  // timer fires after layout); the toolbar scale then reads 100%.
  await app.waitUntil(() => pct(app).join(",") === "100%", { timeout: 10_000 });
  const ids: string[] = [];
  const walk = (nodes: Array<{ testID?: string; children?: unknown[] }>) => { for (const node of nodes ?? []) { if (node.testID) ids.push(node.testID); walk((node.children ?? []) as never); } };
  walk(app.layoutTree() as never);
  // The Dialog card's contained layer stage is mounted while the overlay is open.
  expect(ids.includes("canvas-overlay-stage-Dialog")).toBe(true);
  // `=` and ArrowDown do not move the camera while the dialog is open.
  await app.keyboard.press("=");
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(pct(app).join(",")).toBe("100%");
  await app.keyboard.press("down");
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(pct(app).join(",")).toBe("100%");
  // Close the forced overlay through the toolbar's own state control.
  await app.press("id:canvas-overlay-state-closed");
  await app.waitUntil(() => app.texts().join("\n").includes("overlay=Dialog:closed"), { timeout: 5000 });
  // Keys re-arm: `=` zooms 100% → 120%, `0` returns to the browse overview at 75%.
  await app.keyboard.press("=");
  await app.waitUntil(() => pct(app).join(",") === "120%", { timeout: 5000 });
  await app.keyboard.press("0");
  await app.waitUntil(() => pct(app).join(",") === "75%", { timeout: 5000 });
}, 180_000);

keyUpTest("TUI: Escape→fit stays gated under a forced Dialog overlay and works again after close", async () => {
  const app = await openFull("../../preview-canvas-overlay.harness.tsx");
  await app.waitFor("id:canvas-root", { timeout: 30_000 });
  await app.waitUntil(() => pct(app).join(",") === "100%", { timeout: 10_000 });
  // The surface owns keyboard focus while the forced Dialog is open.
  expect(status(app).startsWith("已聚焦 · Dialog")).toBe(true);
  const before = { pct: pct(app).join(","), status: status(app) };
  // Escape's key-up fit must not fire while the Dialog layer is open: the
  // camera stays at 100% and the focused card is not dropped (#776 delta review).
  await app.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 500));
  expect(pct(app).join(",")).toBe(before.pct);
  expect(status(app)).toBe(before.status);
  // Close the forced overlay; the surface keeps focus, so Escape→fit now runs
  // (the fit world overview) and leaves the focused card for the browse view.
  await app.press("id:canvas-overlay-state-closed");
  await app.waitUntil(() => app.texts().join("\n").includes("overlay=Dialog:closed"), { timeout: 5000 });
  // The toolbar press moves keyboard focus on a terminal grid; refocus the
  // now-uncovered background surface as a user click does.
  await app.press("id:canvas-camera-surface");
  await new Promise((resolve) => setTimeout(resolve, 300));
  await app.keyboard.press("escape");
  await app.waitUntil(() => status(app).startsWith("浏览 · 90 个组件"), { timeout: 5000 });
  expect(pct(app).join(",")).not.toBe("100%");
}, 180_000);

test("TUI: preview layer holds are counted and released (unit: hold + release + nested)", async () => {
  // Pure hold accounting used by cards, page wrappers and the canvas overlay
  // control: a nested hold keeps the layer open until the last release.
  const layer = await import("./preview-layer");
  expect(layer.previewLayerOpen()).toBe(false);
  const first = layer.holdPreviewLayer();
  expect(layer.previewLayerOpen()).toBe(true);
  const second = layer.holdPreviewLayer();
  expect(layer.previewLayerOpen()).toBe(true);
  first();
  expect(layer.previewLayerOpen()).toBe(true);
  second();
  expect(layer.previewLayerOpen()).toBe(false);
  // A double release is a no-op, never negative.
  first();
  expect(layer.previewLayerOpen()).toBe(false);
});
