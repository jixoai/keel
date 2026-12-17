import { expect, open, test } from "nsh/test";
import { BUNDLED_CHUNKS } from "./bundled";
import { openIntelligentRenderModel } from "./chunks/open-intelligent-render";
import {
  OPEN_INTELLIGENT_PLUGIN_ID,
  OPEN_INTELLIGENT_RENDERER_ENTRY,
  OPEN_INTELLIGENT_TOOL_NAME,
  registerOpenIntelligentPlugin,
} from "./open-intelligent";
import { SlotRegistry } from "./registry";

const validResult = {
  component: "Stat",
  props: {
    label: "Deploys",
    value: "128",
    delta: "+12%",
    detail: "vs last week",
    trend: "up",
    icon: "activity",
  },
};

const openRenderer = (payload: unknown) =>
  open("./fixtures/open-intelligent-render-fixture.tsx", {
    host: { params: { payload } },
  });

test("the builtin plugin binds the tool name to a bundled renderer chunk", async () => {
  const registry = new SlotRegistry();
  registry.registerBaseSlots();
  const result = registerOpenIntelligentPlugin(registry);
  expect(result.ok).toBe(true);

  const contribution = registry
    .contributions()
    .find((entry) => entry.declaration.id === "keel.open-intelligent.chat-renderer");
  expect(contribution).not.toBe(undefined);
  expect(contribution?.declaration.pluginId).toBe(OPEN_INTELLIGENT_PLUGIN_ID);
  expect(contribution?.declaration.slot).toBe("keel.ui.tool-renderer");
  expect(contribution?.declaration.form).toBe("chunk");
  expect(contribution?.declaration.entry).toBe(OPEN_INTELLIGENT_RENDERER_ENTRY);
  expect(contribution?.declaration.toolName).toBe(OPEN_INTELLIGENT_TOOL_NAME);
  expect(contribution?.declaration.toolName).toBe("open_intelligent_render");
  expect(contribution?.declaration.targets).toEqual(["web", "native"]);
  expect(BUNDLED_CHUNKS[OPEN_INTELLIGENT_RENDERER_ENTRY]).not.toBe(undefined);

  const chunk = await BUNDLED_CHUNKS[OPEN_INTELLIGENT_RENDERER_ENTRY]();
  expect(typeof chunk.render).toBe("function");
});

test("the render model rejects unknown components and invalid props", () => {
  const unknown = openIntelligentRenderModel({
    component: "Nope",
    props: { label: "Deploys", value: "128" },
  });
  expect(unknown.kind).toBe("error");
  if (unknown.kind === "error") {
    expect(unknown.title).toContain("Nope");
    expect(unknown.detail).toContain("Stat");
  }

  const invalid = openIntelligentRenderModel({
    component: "Stat",
    props: { label: "Deploys", value: 128 },
  });
  expect(invalid.kind).toBe("error");
  if (invalid.kind === "error") {
    expect(invalid.detail).toContain("value");
  }

  const toolError = openIntelligentRenderModel({
    component: "Nope",
    props: { label: "Deploys", value: "128" },
    error: { code: "unknown_component", message: "unsupported component Nope" },
  });
  expect(toolError.kind).toBe("error");
  if (toolError.kind === "error") {
    expect(toolError.detail).toContain("unknown_component");
    expect(toolError.detail).toContain("unsupported component Nope");
  }
});

test("the real chunk renders Stat from plain JSON props", async () => {
  const app = await openRenderer(validResult);
  await app.waitFor("text:Deploys");
  expect(app.shows("id:open-intelligent-render-stat")).toBe(true);
  expect(app.shows("id:open-intelligent-render-error")).toBe(false);
  expect(app.texts()).toContain("128");
  expect(app.texts()).toContain("+12%");
  expect(app.texts()).toContain("vs last week");
  expect(app.texts()).toContain("Open Intelligent");
});

test("the real chunk shows a readable placeholder for an unknown component", async () => {
  const app = await openRenderer({ component: "Nope", props: { label: "Deploys", value: "128" } });
  await app.waitFor("text:暂不支持组件「Nope」，当前仅支持 Stat。");
  expect(app.shows("id:open-intelligent-render-error")).toBe(true);
  expect(app.shows("id:open-intelligent-render-stat")).toBe(false);
  expect(app.texts()).toContain("Open Intelligent · Nope");
});

test("the real chunk shows a readable placeholder for invalid props", async () => {
  const app = await openRenderer({ component: "Stat", props: { label: "Deploys", value: 128 } });
  await app.waitFor("text:/组件参数无效/" );
  expect(app.shows("id:open-intelligent-render-error")).toBe(true);
  expect(app.shows("id:open-intelligent-render-stat")).toBe(false);
  expect(app.texts()).toContain("Open Intelligent · Stat");
});

// #259's clause ("the tool row is expanded by default while a ready renderer
// claims the tool") covers the enclosing tool group too: if the group kept the
// ordinary collapsed default, the renderer would sit behind two folds and the
// ready contribution would still need a second click. The terminal host
// intentionally keeps the text row (the contribution targets web/native), so
// this case runs headless and reports skipped on the terminal grid instead of
// passing vacuously (#207's pattern).
//
// The shared probe harness path resolves relative to the calling test file, so
// this file (in src/plugins) opens the screens/ probe explicitly.
const probe = await open("../screens/native-target-probe.harness.tsx");
await probe.waitFor("id:native-target-probe");
const target = JSON.parse(probe.texts().join("\n")) as { os?: string; idiom?: string };
if (typeof target.idiom !== "string") {
  throw new Error("native target probe did not report platform facts");
}
const rendererVisibleTest = target.idiom === "terminal" ? test.skip : test;

rendererVisibleTest("HEADLESS: a plugin-rendered tool is visible inside its group without a second press", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, plugins: true } },
  });
  await app.waitFor("label:打开会话 插件渲染", { timeout: 30_000 });
  await app.press("label:打开会话 插件渲染");

  // Deliberately no press on 工具调用组: the group opens itself because one of
  // its calls has a ready renderer, and the row's own detail opens too.
  await app.waitFor("id:open-intelligent-render-stat", { timeout: 30_000 });
  expect(app.shows("id:open-intelligent-render-stat")).toBe(true);
  expect(app.texts()).toContain("发布次数");
  expect(app.texts()).toContain("128");
  expect(app.texts()).toContain("+12%");
});