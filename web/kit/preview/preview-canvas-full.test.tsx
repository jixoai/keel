// Full preview host in ?mode=canvas (#738 vision audit): the canvas mounts the
// real page wrappers (both generated registries), its default view stacks no
// global dialogs, Reset returns to the browse overview (not a scrolled focus),
// and the header counts the Weight roster honestly as a separate panel lane.
import { expect, open, test } from "nsh/test";
import { COMPONENTS_MANIFEST } from "./preview-manifest";

type Node = { testID?: string; children?: Node[] };
const ids = (nodes: Node[] | undefined, out: string[] = []): string[] => {
  for (const node of nodes ?? []) { if (node.testID) out.push(node.testID); ids(node.children, out); }
  return out;
};

/** The full preview host bundles both generated registries (~5.8 MB); on a
 * loaded machine its first render can miss nsh's fixed 5 s headless budget
 * under parallel suite load (`the app rendered nothing in 5 s`). Retry only
 * that transient first-render timeout, never a real assertion or app error. */
async function openCanvas() {
  let lastError: unknown = null;
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      return await open("../../preview-canvas.harness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
    } catch (error) {
      lastError = error;
      if (!String(error).includes("rendered nothing")) throw error;
    }
  }
  throw lastError;
}

test("TUI: ?mode=canvas full host — no default-open dialogs, closed triggers exist, Reset returns to browse, counts honest", async () => {
  const app = await openCanvas();
  await app.waitFor("id:canvas-root", { timeout: 30_000 });
  await app.waitFor("id:canvas-card-DeleteDialog", { timeout: 10_000 }).catch(() => {});
  await new Promise((resolve) => setTimeout(resolve, 600));
  const tree = ids(app.layoutTree() as unknown as Node[]);
  // The five modal-dialog page wrappers mount closed on a canvas card (a grid
  // of every entry must not open Delete/Freeze/Share/Palette/Picker dialogs).
  for (const id of ["preview-page-delete-closed", "preview-page-freeze-closed", "preview-page-share-closed", "preview-page-palette-closed", "preview-page-model-picker-closed"]) {
    expect(`${id}:${tree.includes(id)}`).toBe(`${id}:true`);
  }
  expect(app.shows("id:delete-session-dialog")).toBe(false);
  expect(app.shows("id:session-freeze-dialog")).toBe(false);
  // Honest counts: no "0 blocked" lie while the full host resolves every
  // composite, the component count is the manifest length (never hardcoded),
  // and the Weight roster is named separately from the cards.
  const expectedCards = COMPONENTS_MANIFEST.length;
  const summary = app.texts().find((line) => line.includes("个组件")) ?? "";
  expect(summary).toContain("0 blocked");
  expect(summary).toContain(`${expectedCards} 个组件`);
  expect(summary).toContain("个 Weight");
  // Reset clears a focused card and returns to the browse overview (the
  // first-paint camera), not a scrolled focus on the first card.
  await app.press("label:Reset");
  await new Promise((resolve) => setTimeout(resolve, 500));
  const status = app.texts().find((line) => line.startsWith("浏览 ·") || line.startsWith("已聚焦 ·")) ?? "";
  expect(status.startsWith("浏览 ·")).toBe(true);
  expect(app.shows("id:canvas-inspector")).toBe(false);
}, 180_000);
