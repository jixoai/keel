// Live ComponentsPreview -> sg PreviewPanel contract for Keel-Weights (#717).
// Opens the real standalone review App on the registered example Weight and
// drives the real sg State/Variant pickers. The example domain ships a real
// preview adapter (`web/src/weights/example/preview.tsx`) that renders the
// production StatusCard Weight through its own machine events; the catalog
// and its generic fallback read `weightRegistry()` at runtime.
import { expect, open, test } from "nsh/test";
import { weightRegistry } from "../src/weights/registry";

/** The registry at this head (books + workspace-chat + example). The status
 * dock asserts the live count, so a sibling domain merging changes it without
 * editing this test; a stale hardcoded count fails. */
const WEIGHT_COUNT = weightRegistry().length;

const harness = (width = 1440, height = 900) => open("./WeightPreviewHarness.tsx", { width, height, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });

test("TUI: ComponentsPreview mounts the sg PreviewPanel on a registered Weight and renders its real adapter face", async () => {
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
  // The example adapter replaced the generic metadata face with the REAL
  // production StatusCard component (its own testID and badge).
  expect(app.shows("id:weight-example-status-card")).toBe(true);
  expect(app.shows("id:weight-generic-example.status-card")).toBe(false);
  expect(app.shows("id:weight-example-status-card-badge")).toBe(true);
  // The production StatusCard's ready face: its own submit and disable actions.
  expect(app.shows("id:weight-example-status-card-submit")).toBe(true);
  expect(app.shows("id:weight-example-status-card-disable")).toBe(true);
  expect(page).toContain("example.status-card: ready");
  expect(page).toContain("web/src/weights/example/preview.tsx · example.status-card");
  // Review codemap keeps the coverage count computed from the real registry
  // (not the old static page table).
  expect(app.shows("id:preview-status-coverage")).toBe(true);
  expect(app.accessibility("id:preview-status-coverage")?.name ?? page).toContain(`Keel-Weights ${WEIGHT_COUNT} 条`);
});

test("TUI: switching the State picker renders the mapped machine state through the real Weight", async () => {
  const app = await harness();
  await app.waitFor("id:weight-example-status-card");
  // ready maps to default; switching the panel tab to loading resolves the
  // declared machine state that maps to loading (submitting) and the real
  // StatusCard switches its own state through its machine.
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:loading");
  await app.waitUntil(() => app.shows("id:weight-example-status-card-badge"), { timeout: 5000 });
  await app.waitUntil(() => app.texts().join("\n").includes("example.status-card: submitting"), { timeout: 5000 });
  expect(app.shows("id:weight-example-status-card")).toBe(true);
  // The submitting face has no submit/reset buttons; the real card shows its
  // spinner (aria label from the same state copy) and the submitting key.
  expect(app.shows("id:weight-example-status-card-submit")).toBe(false);
  expect(app.shows("id:weight-example-status-card-reset")).toBe(false);
  // The metadata keeps the full machine-state → panel-tab mapping.
  expect(app.texts().join("\n")).toContain("submitting→loading");
  // Selecting an explicit machine-state variant renders that chosen state (not
  // a default one). Since sg-v2.14.1 syncStateToVariant moves the State tab to
  // the variant's mapped state on the same update (#215): confirmed maps to
  // default, so the real card reads 已确认 without an extra State pick.
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:confirmed → default");
  await app.waitUntil(() => app.shows("id:weight-example-status-card-reset"), { timeout: 5000 });
  await app.waitUntil(() => app.texts().join("\n").includes("example.status-card: confirmed"), { timeout: 5000 });
  expect(app.texts().join("\n")).toContain("confirmed → default · default");
  // A failed machine state maps to error: the variant pick syncs the State tab
  // to `error` as well; the real StatusCard shows its own failed face
  // (destructive alert + 失败 badge).
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:failed → error");
  await app.waitUntil(() => app.shows("id:weight-example-status-card-error"), { timeout: 5000 });
  expect(app.texts().join("\n")).toContain("example.status-card: failed");
  // The tab mapping still wins for a tab whose mapped state differs from the
  // selected variant: back to loading with the failed variant selected renders
  // the submitting machine state.
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:loading");
  await app.waitUntil(() => !app.shows("id:weight-example-status-card-error") && app.texts().join("\n").includes("example.status-card: submitting"), { timeout: 5000 });
  expect(app.shows("id:weight-example-status-card-error")).toBe(false);
});

test("TUI: a panel tab the Weight machine never maps explains itself instead of rendering a default look", async () => {
  const app = await harness();
  await app.waitFor("id:weight-example-status-card");
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:hover · 不支持");
  await app.waitUntil(() => app.texts().join("\n").includes("此状态不支持预览"), { timeout: 5000 });
  expect(app.shows("id:weight-example-status-card")).toBe(false);
  expect(app.texts().join("\n")).toContain("没有状态映射到 hover");
});

test("TUI: search narrows the unfiltered review rail including Weight entries (narrow layout uses the component picker)", async () => {
  const app = await harness(1280, 900);
  await app.waitFor("id:preview-panel");
  // Wide layout: the rail is visible and the example Weight row is present.
  expect(app.shows("id:preview-panel-rail")).toBe(true);
  await app.type("label:搜索页面、复合组件、组件或 Weight", "StatusCard");
  await app.waitUntil(() => app.texts().join("\n").includes("StatusCard"), { timeout: 5000 });
  expect(app.shows("id:weight-example-status-card")).toBe(true);
});

test("TUI: a Weight deep link with ?section keeps the Weight entry selected (never falls back to the first page entry)", async () => {
  const app = await open("./WeightDeepLinkHarness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:preview-panel");
  await app.waitFor("id:weight-example-status-card", { timeout: 10_000 });
  expect(app.shows("id:weight-example-status-card")).toBe(true);
  expect(app.shows("id:weight-generic-example.status-card")).toBe(false);
  // The Weight selection survived the `?section=pages` query: the bay is the
  // Weight's real StatusCard, not the first page entry of the pages section.
  const bay = app.accessibility("id:preview-panel-bay")?.name ?? "";
  expect(bay).toContain("StatusCard");
  expect(app.shows("id:preview-panel-rail")).toBe(true);
  // The review rail still exposes the Weight groups alongside the sections.
  expect(app.texts().join("\n")).toContain("Weights · example");
});

test("TUI: Weight default mount aligns the selected variant with the default tab (no loading picker over a provider-editing face)", async () => {
  const app = await open("./WeightStateSyncHarness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:preview-panel", { timeout: 10_000 });
  await app.waitFor("id:weight-generic-settings.models", { timeout: 10_000 });
  const page = app.texts().join("\n");
  // settings.models declares loading first but maps provider-editing to
  // default; the catalog orders the default-mapped state first, so both the
  // picker value and the rendered face say provider-editing → default.
  expect(page).toContain("provider-editing → default");
  expect(page).not.toContain("loading → loading");
});

test("TUI: an unknown ?entry= deep link shows a visible notice and falls back to the first entry", async () => {
  const app = await open("./UnknownEntryHarness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:preview-entry-unknown", { timeout: 10_000 });
  const page = app.texts().join("\n");
  expect(page).toContain("no.such.entry");
  expect(page).toContain("未找到对应条目");
  // The fallback still renders a real entry (Button is the first manifest entry).
  expect(app.shows("id:preview-panel-bay")).toBe(true);
});

test("TUI: a Variant-only pick renders that variant's machine state (settings.about loading → loading with the State tab synced to loading)", async () => {
  // #738 P1-5 + sg-v2.14.1 #215: the Weight catalog's variants carry their
  // machine state's mapped tab as `props.previewState`, and ComponentsPreview
  // passes `syncStateToVariant`; picking a Variant sets `variantId` and
  // `stateId` to the mapped tab in one update. The renderer's pair diff stays
  // as the fallback for unmapped variants and pins without the sync.
  const app = await open("./WeightAboutSyncHarness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:weight-generic-settings.about", { timeout: 10_000 });
  const page = () => app.texts().join("\n");
  // First paint: default-mapped `online → default`.
  expect(page()).toContain("online → default");
  expect(page()).toContain("状态机状态 online");
  expect(page()).not.toContain("状态机状态 loading");
  // The Variant pick: loading → loading. sg's syncStateToVariant moves the State
  // tab to the mapped `loading` as well (the label chip reads `loading →
  // loading · loading`, not `· default`), and the bay renders the loading
  // machine state.
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:loading → loading");
  await app.waitUntil(() => page().includes("状态机状态 loading"), { timeout: 5000 });
  const afterVariant = page();
  expect(afterVariant).toContain("loading → loading");
  expect(afterVariant).toContain("loading → loading · loading");
  expect(afterVariant).toContain("状态机状态 loading · PreviewPanel 态 loading · 映射 loading");
  expect(afterVariant).not.toContain("状态机状态 online");
  // A second Variant pick (offline → disabled) renders offline and moves the
  // State tab to the mapped `disabled`.
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:offline → disabled");
  await app.waitUntil(() => page().includes("状态机状态 offline"), { timeout: 5000 });
  expect(page()).toContain("offline → disabled · disabled");
  expect(page()).toContain("状态机状态 offline · PreviewPanel 态 disabled · 映射 disabled");
  // A State pick keeps tab priority: the stale `offline` variant does not map
  // to `error`, so the machine state that maps to `error` renders.
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:error");
  await app.waitUntil(() => page().includes("状态机状态 error"), { timeout: 5000 });
  expect(page()).toContain("状态机状态 error · PreviewPanel 态 error · 映射 error");
  expect(page()).not.toContain("状态机状态 offline");
  // An entry switch resets the remembered pair: switching to settings.models
  // renders its own default-mapped face (no stale `error`/`offline` variant
  // carried across entries), and switching back to settings.about renders its
  // first paint `online → default` again.
  await app.press("label:SettingsModels");
  await app.waitUntil(() => app.shows("id:weight-generic-settings.models"), { timeout: 5000 });
  expect(page()).toContain("状态机状态 provider-editing");
  expect(page()).not.toContain("状态机状态 error");
  await app.press("label:SettingsAbout");
  await app.waitUntil(() => app.shows("id:weight-generic-settings.about"), { timeout: 5000 });
  expect(page()).toContain("状态机状态 online");
  expect(page()).not.toContain("状态机状态 error");
});

test("TUI: a Variant-only pick renders the real adapter's machine state (example.status-card submitting → loading with the State tab synced to loading)", async () => {
  // #738 P1-5 on the real production adapter, with sg-v2.14.1
  // syncStateToVariant moving the State tab: both pickers follow the chosen
  // StatusCard machine state, and a State pick still wins afterwards.
  const app = await harness();
  await app.waitFor("id:weight-example-status-card");
  const page = () => app.texts().join("\n");
  expect(page()).toContain("example.status-card: ready");
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:submitting → loading");
  await app.waitUntil(() => page().includes("example.status-card: submitting"), { timeout: 5000 });
  expect(page()).toContain("submitting → loading · loading");
  expect(app.shows("id:weight-example-status-card-submit")).toBe(false);
  // The variant pick also renders failed immediately and syncs the State tab
  // to `error`.
  await app.press("id:preview-panel-variant-picker-select");
  await app.press("text:failed → error");
  await app.waitUntil(() => app.shows("id:weight-example-status-card-error"), { timeout: 5000 });
  expect(page()).toContain("example.status-card: failed");
  expect(page()).toContain("failed → error · error");
  // State pick still wins over a stale variant: switching the State tab to
  // loading with failed selected resolves the submitting machine state.
  await app.press("id:preview-panel-state-picker-select");
  await app.press("text:loading");
  await app.waitUntil(() => !app.shows("id:weight-example-status-card-error") && page().includes("example.status-card: submitting"), { timeout: 5000 });
});

test("TUI: ?variant=submitting&state=loading deep link still renders submitting after the Variant fix", async () => {
  const app = await open("./WeightUrlSyncHarness.tsx", { width: 1440, height: 900, locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } });
  await app.waitFor("id:weight-example-status-card", { timeout: 10_000 });
  const page = app.texts().join("\n");
  expect(page).toContain("example.status-card: submitting");
  expect(page).toContain("submitting → loading");
  expect(app.shows("id:weight-example-status-card-submit")).toBe(false);
});
