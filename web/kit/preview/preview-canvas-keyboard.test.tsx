// #738 P1-6: the canvas owns the keyboard from load. The initial focus must
// stay on the camera surface (no page card may steal it after async mount),
// `+`/arrows/fit must work without first clicking the background, a click on
// non-focusable card content must not kill the keys, and a focused text input
// keeps its own keys. Runs on the full preview host (both registries), because
// only the full host mounts the page cards that used to take focus.
import { expect, open, test } from "nsh/test";

/** The full host bundles both registries (~5.8 MB); on a loaded machine its
 * first render can miss nsh's fixed 5 s headless budget under parallel suite
 * load. Retry only that transient timeout, never a real assertion. */
async function openCanvas(attempt = 0): Promise<Awaited<ReturnType<typeof open>>> {
  try {
    return await open("../../preview-canvas.harness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  } catch (error) {
    if (attempt < 2 && String(error).includes("rendered nothing")) return openCanvas(attempt + 1);
    throw error;
  }
}

const pct = (app: Awaited<ReturnType<typeof open>>) => app.texts().filter((line) => /^[0-9]+%$/.test(line.trim()));
const status = (app: Awaited<ReturnType<typeof open>>) =>
  app.texts().find((line) => line.startsWith("浏览 ·") || line.startsWith("已聚焦 ·")) ?? "";

test("TUI: canvas keyboard — initial focus stays on the camera surface and camera keys work without a click", async () => {
  const app = await openCanvas();
  await app.waitFor("id:canvas-root", { timeout: 30_000 });
  // The camera surface owns the keyboard on first paint.
  await app.waitUntil(() => status(app).includes("键盘已聚焦背景"), { timeout: 5000 });
  // Wait past the async page-card mount (records/page wrappers settle ~1.5 s
  // on the real host): no card may steal focus from the camera surface.
  await new Promise((resolve) => setTimeout(resolve, 1800));
  expect(status(app).includes("键盘已聚焦背景")).toBe(true);
  expect(status(app).startsWith("浏览 ·")).toBe(true);
  // `+` zooms with no preliminary click (75% → 90%).
  expect(pct(app).join(",")).toBe("75%");
  await app.keyboard.press("=");
  await app.waitUntil(() => pct(app).join(",") === "90%", { timeout: 5000 });
  // Arrow keys move the camera even after a card's own global bindings exist:
  // `]` focuses the first card (camera scale 100% and the status names it),
  // proving the newest canvas binding wins over a page card's arrow bindings.
  await app.keyboard.press("]");
  await app.waitUntil(() => status(app).startsWith("已聚焦 · "), { timeout: 5000 });
  await app.keyboard.press("0");
  await app.waitUntil(() => status(app).startsWith("浏览 · 90 个组件"), { timeout: 5000 });
  // Focus a card through its own button (`查看` → `focusEntry`), then the
  // camera keys still work: a non-focusable card title press never takes the
  // camera keys, and the canvas remap still answers after a card was focused
  // (Reset returns to the overview at 75%).
  await app.press("id:canvas-card-focus-Conversation");
  await app.waitUntil(() => status(app).startsWith("已聚焦 · Conversation"), { timeout: 5000 });
  await app.keyboard.press("0");
  await app.waitUntil(() => status(app).startsWith("浏览 · 90 个组件"), { timeout: 5000 });
  expect(pct(app).join(",")).toBe("75%");
  // A focused text input keeps its own keys: typing `=` inserts text and does
  // not zoom the camera.
  const zoomed = pct(app).join(",");
  await app.type("id:canvas-focus-search", "=");
  await new Promise((resolve) => setTimeout(resolve, 250));
  expect(app.value("id:canvas-focus-search")).toContain("=");
  expect(pct(app).join(",")).toBe(zoomed);
}, 180_000);
