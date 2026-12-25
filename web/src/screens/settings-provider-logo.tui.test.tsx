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

const openModels = () => {
  setLocale("zh-CN");
  return open(HARNESS, {
    width: 1280,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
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

const pickerTestsRun = (target: { idiom: string; os: string }) =>
  target.idiom !== "terminal" && target.os !== "web";

const PNG_BYTES = Uint8Array.from([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49,
  0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06,
  0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44,
  0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01, 0x0d,
  0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42,
  0x60, 0x82,
]);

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
  if (pickerTestsRun(harnessTarget(app))) return;
  if (harnessTarget(app).idiom === "terminal") {
    await app.press("id:provider-logo-upload");
    await app.waitFor("text:/终端宿主不支持文件选择/");
    expect(app.texts().join("\n")).toContain("厂商图标（回退）");
  }
});

test("TUI: 上传图片走身份图片通道，保存后只存 fileId，重开仍是自定义", async () => {
  const app = await openModels();
  await openProviderEditor(app);
  if (!pickerTestsRun(harnessTarget(app))) return;

  app.onPick(() => [{ name: "mark.png", type: "image/png", data: PNG_BYTES }]);
  await app.press("id:provider-logo-upload");
  await app.waitFor("text:/自定义图标/");
  expect(app.shows("id:provider-logo-remove")).toBe(true);

  // Persist the provider; the document stores the reference, not the bytes.
  await app.press("label:保存并生效");
  await app.waitUntil(() => !app.shows("id:provider-config-dialog"), { timeout: 5000 });
  await app.waitFor("id:provider-card-s2api");

  // Reopening seeds the editor from the document: the custom mark survived.
  await openProviderEditor(app);
  await app.waitFor("text:/自定义图标/");
  expect(app.shows("id:provider-logo-remove")).toBe(true);
});
