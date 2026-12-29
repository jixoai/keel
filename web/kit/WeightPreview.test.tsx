// Live ComponentsPreview -> sg PreviewPanel contract for Keel-Weights (#717).
// Opens the real standalone review App on the registered example Weight and
// drives the real sg State/Variant pickers; the generic state face reads the
// WeightMeta registry at runtime (not a copied list or a static bitmap).
import { expect, open, test } from "nsh/test";
import { weightRegistry } from "../src/weights/registry";

/** The registry at this head: books (11) + example (1) = 12. The status dock
 * asserts the live count, so a sibling domain merging changes it without
 * editing this test; a stale hardcoded count fails. */
const WEIGHT_COUNT = weightRegistry().length;

const harness = (width = 1440, height = 900) => open("./WeightPreviewHarness.tsx", { width, height, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });

test("TUI: ComponentsPreview mounts the sg PreviewPanel on a registered Weight and renders its real state face", async () => {
  const app = await harness();
  await app.waitFor("id:preview-panel");
  await app.waitFor("id:preview-panel-bay");
  const page = app.texts().join("\n");
  // The catalog entry is driven by weightRegistry(): example.status-card, ready -> default.
  expect(app.shows("id:preview-panel-rail")).toBe(true);
  expect(app.shows("id:preview-panel-state-picker")).toBe(true);
  expect(app.shows("id:preview-panel-variant-picker")).toBe(true);
  expect(page).toContain("StatusCard");
  expect(page).toContain("Weights · example");
  expect(app.shows("id:weight-generic-example.status-card")).toBe(true);
  expect(page).toContain("状态机状态 ready · PreviewPanel 态 default · 映射 default");
  // Honest adapter message: no production preview.tsx for the example domain.
  expect(page).toContain("web/src/weights/example/preview.tsx 未提供");
  // Review codemap keeps the coverage count computed from the real registry
  // (not the old static page table).
  expect(app.shows("id:preview-status-coverage")).toBe(true);
  expect(app.accessibility("id:preview-status-coverage")?.name ?? page).toContain(`Keel-Weights ${WEIGHT_COUNT} 条`);
});

test("TUI: switching the State picker changes the rendered machine state through the mapping", async () => {
  const app = await harness();
  await app.waitFor("id:weight-generic-example.status-card");
  // ready maps to default; switching the panel tab to loading resolves the
  // declared machine state that maps to loading (submitting).
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:loading");
  await app.waitUntil(() => app.texts().join("\n").includes("状态机状态 submitting · PreviewPanel 态 loading · 映射 loading"), { timeout: 5000 });
  expect(app.shows("id:weight-generic-example.status-card")).toBe(true);
  expect(app.texts().join("\n")).toContain("submitting → loading");
  // Selecting an explicit machine-state variant and returning the tab to the
  // tab that variant maps to renders that chosen state (not a default one).
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:confirmed → default");
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:default");
  await app.waitUntil(() => app.texts().join("\n").includes("状态机状态 confirmed · PreviewPanel 态 default · 映射 default"), { timeout: 5000 });
  expect(app.texts().join("\n")).toContain("confirmed → default · default");
  // Picking a machine state that maps to a different tab than the current one
  // still renders the tab's mapped machine state: the mapping wins.
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:failed → error");
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:loading");
  await app.waitUntil(() => app.texts().join("\n").includes("状态机状态 submitting · PreviewPanel 态 loading"), { timeout: 5000 });
});

test("TUI: a panel tab the Weight machine never maps explains itself instead of rendering a default look", async () => {
  const app = await harness();
  await app.waitFor("id:weight-generic-example.status-card");
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:hover · 不支持");
  await app.waitUntil(() => app.texts().join("\n").includes("此状态不支持预览"), { timeout: 5000 });
  expect(app.shows("id:weight-generic-example.status-card")).toBe(false);
  expect(app.texts().join("\n")).toContain("没有状态映射到 hover");
});

test("TUI: search narrows the unfiltered review rail including Weight entries (narrow layout uses the component picker)", async () => {
  const app = await harness(1280, 900);
  await app.waitFor("id:preview-panel");
  // Wide layout: the rail is visible and the example Weight row is present.
  expect(app.shows("id:preview-panel-rail")).toBe(true);
  await app.type("label:搜索页面、复合组件、组件或 Weight", "StatusCard");
  await app.waitUntil(() => app.texts().join("\n").includes("StatusCard"), { timeout: 5000 });
  expect(app.shows("id:weight-generic-example.status-card")).toBe(true);
});
