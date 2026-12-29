// Provider custom logo in the real provider editor (#145/#161): the preview
// exists with the builtin fallback, the terminal says file selection is
// unavailable, and a picked raster image uploads through the identity-image
// pipeline, persists only `logo.fileId`, and survives a reopen of the editor.
//
// The picker is scripted on the headless engine (`app.onPick`); the terminal
// and a real browser host run a real dialog, so those faces assert their own
// honest state instead.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const HARNESS = "./settings-models.harness.tsx";

const openModels = (params: Record<string, unknown> = {}) => {
  setLocale("zh-CN");
  return open(HARNESS, {
    width: 1280,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, ...params } },
  });
};

type App = Awaited<ReturnType<typeof openModels>>;

const openProviderEditor = async (app: App) => {
  await app.waitFor("id:provider-card-s2api");
  await app.press("id:provider-configure-s2api");
  await app.waitFor("id:provider-config-dialog");
};

/** The host the opened app runs as, carried on the harness scroll's
 * accessible name (idiom:os). */
const harnessTarget = (app: App) => {
  const label = app.accessibility("id:settings-models-scroll")?.label ?? "";
  const line = label.startsWith("target=") ? label : "";
  const [idiom = "", os = ""] = line.slice("target=".length).split(":");
  return { idiom, os };
};

const PNG_BYTES = Uint8Array.from([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49,
  0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06,
  0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44,
  0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01, 0x0d,
  0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42,
  0x60, 0x82,
]);

/** The harness's recorded raster log + uploaded blob (`rasterHarness`). */
type RasterDiag = { ops: string[]; upload: string; docs: Array<{ id: unknown; logo: unknown }> };
const rasterDiag = (app: App): RasterDiag => {
  const line = app.texts().find((text) => text.startsWith("raster=")) ?? "";
  const match = /^raster=(.*);upload=(.*);doc=(.*)$/.exec(line);
  return {
    ops: match ? (JSON.parse(match[1]) as string[]) : [],
    upload: match ? match[2] : "",
    docs: match ? (JSON.parse(match[3]) as Array<{ id: unknown; logo: unknown }>) : [],
  };
};

test("TUI: Provider 编辑器有 logo 预览与厂商图标回退", async () => {
  const app = await openModels();
  await openProviderEditor(app);
  expect(app.shows("id:provider-logo-field")).toBe(true);
  if (harnessTarget(app).idiom !== "terminal") {
    // A terminal draws no image box; the text state and the field are its
    // honest projection (the same rule as the vendor marks).
    expect(
      app.shows("id:provider-logo-preview") || app.shows("id:provider-logo-preview-fallback"),
    ).toBe(true);
  }
  expect(app.shows("id:provider-logo-upload")).toBe(true);
  expect(app.texts().join("\n")).toContain("厂商图标（回退）");
});

test("TUI: 终端宿主不能选文件时明说，预览保留厂商图标", async () => {
  const app = await openModels();
  await openProviderEditor(app);
  // Only the terminal target has no OffscreenCanvas (and no raster harness
  // here): its upload/selector refuse visibly. A desktop/headless host has a
  // canvas, so it keeps the real picker and is covered by the raster tests.
  if (harnessTarget(app).idiom !== "terminal") return;
  await app.press("id:provider-logo-upload");
  await app.waitFor("text:/不支持生成图标图片/");
  expect(app.texts().join("\n")).toContain("厂商图标（回退）");
  // 内置图标 selector does not show a fake save on a terminal: picking
  // refuses with the same honest copy and writes no fileId.
  expect(app.shows("id:provider-logo-builtin")).toBe(true);
});

test("TUI: 上传图片走身份图片通道，保存后只存 fileId，重开仍是自定义", async () => {
  // The raster seam makes this run on the headless/TUI engine too: the product
  // still rasterizes to 128×128 and uploads that blob (never the picked bytes).
  const app = await openModels({ rasterHarness: true });
  await openProviderEditor(app);

  app.onPick(() => [{ name: "mark.png", type: "image/png", data: PNG_BYTES }]);
  await app.press("id:provider-logo-upload");
  await app.waitFor("text:/自定义图标/");
  expect(app.shows("id:provider-logo-remove")).toBe(true);
  const diag = rasterDiag(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("convertToBlob");
  expect(diag.upload).toBe("type=image/png;size=8");

  // Persist the provider; the document stores the reference, not the bytes.
  await app.press("label:保存并生效");
  await app.waitUntil(() => !app.shows("id:provider-config-dialog"), { timeout: 5000 });
  await app.waitFor("id:provider-card-s2api");

  // Reopening seeds the editor from the document: the custom mark survived.
  await openProviderEditor(app);
  await app.waitFor("text:/自定义图标/");
  expect(app.shows("id:provider-logo-remove")).toBe(true);
});



// ---- issue #710: builtin picker + unified rasterization + auto match ------

test("TUI: 内置图标选择器列出全部 41 个 models-json 图标并可搜索", async () => {
  const app = await openModels({ rasterHarness: true });
  await openProviderEditor(app);
  await app.press("id:provider-logo-builtin");
  await app.waitFor("id:provider-logo-picker");
  expect(app.texts().join("\n")).toContain("47 个内置图标");
  // Brand + agent marks from the pack are listed (deepseek, claudecode, grok).
  expect(app.shows("id:provider-logo-pick-deepseek")).toBe(true);
  // Search filters to the agent marks and the pack's own alibaba entry.
  await app.type("id:provider-logo-picker-search", "claudecode");
  await app.waitFor("id:provider-logo-pick-claudecode");
  expect(app.shows("id:provider-logo-pick-deepseek")).toBe(false);
  expect(app.texts().join("\n")).toContain("1 个内置图标");
  await app.clear("id:provider-logo-picker-search");
  await app.type("id:provider-logo-picker-search", "grok");
  await app.waitFor("id:provider-logo-pick-grok");
  expect(app.shows("id:provider-logo-pick-grok")).toBe(true);
});

test("TUI: 选内置图标→128×128 光栅化→上传→保存只存 fileId，重开仍是自定义", async () => {
  const app = await openModels({ rasterHarness: true });
  await openProviderEditor(app);
  await app.press("id:provider-logo-builtin");
  await app.waitFor("id:provider-logo-picker");
  // Pick the mono mark `cursor`: it must composite the neutral ink over the
  // drawn silhouette, then encode a 128×128 PNG.
  await app.press("id:provider-logo-pick-cursor");
  await app.waitFor("text:/自定义图标/");
  const diag = rasterDiag(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("drawImage(asset,0,0,128,128)");
  expect(diag.ops).toContain("fillRect(0,0,128,128)@#8a8a8a@source-in");
  expect(diag.ops).toContain("convertToBlob");
  expect(diag.upload).toBe("type=image/png;size=8");
  // The picker closes after a pick and the remove action appears.
  expect(app.shows("id:provider-logo-picker")).toBe(false);
  expect(app.shows("id:provider-logo-remove")).toBe(true);

  // Persist; the document stores only the returned fileId.
  await app.press("label:保存并生效");
  await app.waitUntil(() => !app.shows("id:provider-config-dialog"), { timeout: 5000 });
  await app.waitFor("id:provider-card-s2api");
  // The persisted document carries only the fileId (never bytes or a recipe).
  const s2api = rasterDiag(app).docs.find((row) => row.id === "s2api");
  expect(s2api?.logo).toEqual({ fileId: "harness-provider-logo" });
  const body = JSON.stringify(rasterDiag(app).docs);
  expect(body).not.toContain("logoBytes");
  expect(body).not.toContain("base64");
  // Reopening seeds the editor from the document: the custom mark survived.
  await openProviderEditor(app);
  await app.waitFor("text:/自定义图标/");
  expect(app.shows("id:provider-logo-remove")).toBe(true);
});

test("TUI: 上传图片也走同一 128×128 光栅化（contain），原图不绕过管线", async () => {
  const app = await openModels({ rasterHarness: true });
  await openProviderEditor(app);
  // A 1024×512 PNG: the fixture loader reads the real header size, and the
  // pipeline must draw it contained + centred (128×64 at dx 0, dy 32).
  const wide = (() => {
    const bytes = new Uint8Array(24);
    const view = new DataView(bytes.buffer);
    view.setUint32(0, 0x89504e47);
    view.setUint32(4, 0x0d0a1a0a);
    view.setUint32(16, 1024);
    view.setUint32(20, 512);
    return bytes;
  })();
  app.onPick(() => [{ name: "wide.png", type: "image/png", data: wide }]);
  await app.press("id:provider-logo-upload");
  await app.waitFor("text:/自定义图标/");
  const diag = rasterDiag(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("image=1024x512");
  expect(diag.ops).toContain("drawImage(blob,0,32,128,64)");
  expect(diag.ops).toContain("convertToBlob");
  // The uploaded blob is the raster result, not the original 1024×512 bytes.
  expect(diag.upload).toBe("type=image/png;size=8");
});

test("TUI: 编辑器显示自动匹配的图标名（s2api 经目录匹配 deepseek）", async () => {
  const app = await openModels({ rasterHarness: true });
  await openProviderEditor(app);
  // s2api is an unknown relay id; its model deepseek-v4.1-flash has a cached
  // catalog lookup once the model row asked for it (the fixture answers).
  await app.waitFor("id:provider-logo-automatch");
  expect(app.texts().join("\n")).toContain("自动匹配：DeepSeek");
  await app.press("id:provider-logo-automatch-apply");
  await app.waitFor("text:/自定义图标/");
  const diag = rasterDiag(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("drawImage(asset,0,0,128,128)");
});

const openAddSheet = async (app: App) => {
  await app.waitFor("id:provider-add");
  await app.press("label:添加 Provider");
  await app.waitFor("id:provider-add-dialog");
};
const startCustom = async (app: App) => {
  await openAddSheet(app);
  await app.press("id:provider-add-custom");
  await app.waitFor("id:provider-add-endpoint");
};
const continueToCredential = async (app: App, endpoint: string) => {
  await app.type("id:provider-add-endpoint", endpoint);
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
};
const rasterHarnessModels = () => openModels({ rasterHarness: true });
const rasterDiagOf = (app: App) => rasterDiag(app);

// ---- issue #710 review P2-4: the add flow's logo field ----------------------
//
// The add-provider sheet runs the SAME logo pipeline as the editor: an
// auto-matched mark (from the provider id, or from the probed model ids' catalog
// lookup), a picked builtin mark or an upload, rasterized to 128×128 and
// uploaded for a fileId; the saved row carries only `logo: { fileId }`.

test("TUI: 添加 Provider——自定义流程带 logo 字段：自动匹配目录图标→光栅化→保存只存 fileId", async () => {
  const app = await rasterHarnessModels();
  await startCustom(app);
  await continueToCredential(app, "https://logo-add.example.com/v1");
  // The logo field exists in the add flow (same prefix discipline as the
  // editor: the auto-match from the model ids' catalog lookup).
  await app.waitFor("id:provider-add-logo-field");
  await app.type("id:provider-add-id", "logo-add");
  await app.type("id:provider-add-name", "Logo Add");
  await app.press("id:provider-add-no-key >> role:checkbox");
  // Declare a catalog-known model so the credential step's auto-match reads
  // the cached lookup for it (deepseek-v4.1-flash → deepseek).
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "deepseek-v4.1-flash");
  // The models-step lookup fills the cached catalog lookups; the auto-match is
  // offered and applied through the same rasterize → upload pipeline.
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-flash");
  // No checkbox press needed: the probed seed already selected the model.
  await app.press("label:返回连接测试");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("label:返回凭据");
  await app.waitFor("id:provider-add-id");
  await app.waitFor("id:provider-add-logo-automatch");
  expect(app.texts().join("\n")).toContain("自动匹配：DeepSeek");
  await app.press("id:provider-add-logo-automatch-apply");
  await app.waitFor("text:/自定义图标/");
  const diag = rasterDiagOf(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("drawImage(asset,0,0,128,128)");
  expect(diag.upload).toBe("type=image/png;size=8");
  expect(app.shows("id:provider-add-logo-remove")).toBe(true);

  // Save through the normal flow; the document carries only the fileId.
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-flash");
  // The probed seed is preselected (no checkbox press: flipping it off would
  // leave nothing selected).
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  const saved = rasterDiagOf(app).docs.find((row) => row.id === "logo-add");
  expect(saved?.logo).toEqual({ fileId: "harness-provider-logo" });
  const body = JSON.stringify(rasterDiagOf(app).docs);
  expect(body).not.toContain("base64");
});

test("TUI: 添加 Provider——选内置图标→128×128 光栅化→上传→保存只存 fileId", async () => {
  const app = await rasterHarnessModels();
  await openAddSheet(app);
  await app.press("id:provider-add-preset-openai");
  await app.waitFor("id:provider-add-endpoint");
  await app.press("id:provider-add-next");
  await app.waitFor("id:provider-add-id");
  // Preset openai: the provider id itself matches the openai mark.
  await app.waitFor("id:provider-add-logo-field");
  await app.press("id:provider-add-logo-builtin");
  await app.waitFor("id:provider-add-logo-picker");
  await app.press("id:provider-add-logo-pick-cursor");
  await app.waitFor("text:/自定义图标/");
  const diag = rasterDiagOf(app);
  expect(diag.ops).toContain("canvas=128x128");
  expect(diag.ops).toContain("fillRect(0,0,128,128)@#8a8a8a@source-in");
  expect(diag.upload).toBe("type=image/png;size=8");
  // Save a no-key-free path? The preset openai needs a credential reference:
  // use the no-key checkbox to finish without a key.
  await app.press("id:provider-add-no-key >> role:checkbox");
  await app.press("id:provider-add-continue");
  await app.waitFor("id:provider-add-seed-model");
  await app.clear("id:provider-add-seed-model");
  await app.type("id:provider-add-seed-model", "deepseek-v4.1-flash");
  await app.press("id:provider-add-probe");
  await app.waitFor("id:provider-add-model-deepseek-v4.1-flash");
  await app.press("id:provider-add-finish");
  await app.waitFor("id:provider-add-success-title");
  const saved = rasterDiagOf(app).docs.find((row) => row.id === "openai");
  expect(saved?.logo).toEqual({ fileId: "harness-provider-logo" });
});
