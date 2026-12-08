// Pure rules of the probe capability surface (change
// keel-provider-probe-capabilities, issue #76): row lookup, source labels, the
// sparse patch a save writes, and the explicit "no parameters discovered"
// state.

import { expect, test } from "nsh/test";
import type { ProbeModelView, ProviderProbeView } from "./contract";
import {
  applyCapabilityEdits,
  capabilityDraftSummary,
  capabilityPatch,
  draftHasFacts,
  draftOfProbeRow,
  probeCapabilitySummary,
  probeRowOf,
  probeSourceHint,
  probeSourceLabel,
} from "./probe-capabilities";

const row = (overrides: Partial<ProbeModelView> = {}): ProbeModelView => ({
  modelId: "deepseek-v4.1-flash",
  contextWindow: 128000,
  maxOutputTokens: 8192,
  supportsReasoning: true,
  reasoningLevels: ["off", "low", "medium", "high"],
  supportsImage: false,
  supportsTools: true,
  source: "catalog",
  ...overrides,
});

const probe = (rows: ProbeModelView[]): ProviderProbeView => ({
  providerId: "gw",
  ok: true,
  status: "ready",
  models: rows.map((item) => item.modelId),
  modelDetails: rows,
});

test("探测行查找：按 id 精确命中，没有行时为 null（不伪造）", () => {
  const answer = probe([row(), row({ modelId: "other-model", source: "heuristic" })]);
  expect(probeRowOf(answer, "deepseek-v4.1-flash")?.contextWindow).toBe(128000);
  expect(probeRowOf(answer, "missing-model")).toBe(null);
  expect(probeRowOf(undefined, "deepseek-v4.1-flash")).toBe(null);
  expect(probeRowOf(answer, "  ")).toBe(null);
  // An older server that sent only ids answers no rows at all.
  expect(probeRowOf({ providerId: "gw", ok: true, status: "ready", models: ["m"] }, "m")).toBe(null);
});

test("来源标签：四档各有可读说法，未知 token 落到未识别", () => {
  expect(probeSourceLabel("user")).toBe("已配置");
  expect(probeSourceLabel("upstream")).toBe("上游探测");
  expect(probeSourceLabel("catalog")).toBe("内置目录");
  expect(probeSourceLabel("heuristic")).toBe("未识别");
  expect(probeSourceLabel("something-new")).toBe("未识别");
  expect(probeSourceLabel(undefined)).toBe("未识别");
  expect(probeSourceHint("heuristic")).toContain("保守默认值");
  expect(probeSourceHint("upstream")).toContain("上游");
  expect(probeSourceHint("user")).toContain("已经");
});

test("参数摘要：读到人话；没有行时明确未探测到参数", () => {
  expect(probeCapabilitySummary(row())).toBe("128K 上下文 · 8,192 输出 · 工具 · 思考 off/low/medium/high");
  expect(probeCapabilitySummary(row({ supportsReasoning: false, reasoningLevels: [] }))).toBe(
    "128K 上下文 · 8,192 输出 · 工具",
  );
  expect(probeCapabilitySummary(row({ supportsTools: false, supportsImage: true }))).toBe(
    "128K 上下文 · 8,192 输出 · 图片 · 思考 off/low/medium/high",
  );
  expect(probeCapabilitySummary(null)).toBe("未探测到参数");
});

test("草稿种子：heuristic 行的保守默认值不会被当成探测事实", () => {
  const heuristic = row({
    contextWindow: 128000,
    maxOutputTokens: 4096,
    supportsReasoning: false,
    reasoningLevels: [],
    supportsImage: false,
    supportsTools: false,
    source: "heuristic",
  });
  const draft = draftOfProbeRow(heuristic);
  expect(draft.contextWindow).toBe(128000);
  expect(draft.maxOutputTokens).toBe(4096);
  expect(draft.supportsTools).toBe(false);
  expect(draft.supportsReasoning).toBe(false);
  expect(draft.reasoningLevels).toEqual([]);
  // An undiscovered model's draft is empty and declares nothing.
  const empty = draftOfProbeRow(null);
  expect(empty.contextWindow).toBe(undefined);
  expect(empty.maxOutputTokens).toBe(undefined);
  expect(draftHasFacts(empty)).toBe(false);
  expect(draftHasFacts(draft)).toBe(true);
});

test("补丁：只写读者改动的组，清空写 null，未动为 no-op", () => {
  const before = row();
  const seed = draftOfProbeRow(before);
  expect(capabilityPatch(before, seed)).toEqual({});

  // A raised context window only restates that group.
  expect(capabilityPatch(before, { ...seed, contextWindow: 200000 })).toEqual({
    properties: { contextWindow: 200000 },
  });

  // A blanked limit is an explicit null (the lower layer's value must not
  // reappear), not a deletion of the whole group.
  expect(capabilityPatch(before, { ...seed, maxOutputTokens: undefined })).toEqual({
    options: { maxOutputTokens: { max: null } },
  });

  // Turning reasoning off keeps the model executable: one `off` level, not an
  // empty values array.
  expect(capabilityPatch(before, { ...seed, supportsReasoning: false })).toEqual({
    options: { reasoningLevel: { values: ["off"], map: { off: {} } } },
  });

  // Turning it back on with the runtime vocabulary keeps the ascending order.
  expect(
    capabilityPatch(
      row({ supportsReasoning: false, reasoningLevels: [] }),
      {
        ...draftOfProbeRow(row({ supportsReasoning: false, reasoningLevels: [] })),
        supportsReasoning: true,
        reasoningLevels: ["high", "low"],
      },
    ),
  ).toEqual({ options: { reasoningLevel: { values: ["low", "high"], map: { low: {}, high: {} } } } });

  // Image/tools are real booleans.
  expect(capabilityPatch(before, { ...seed, supportsImage: true })).toEqual({
    properties: { inputFormat: { image: true } },
  });
  expect(capabilityPatch(before, { ...seed, supportsTools: false })).toEqual({
    properties: { supportsToolCall: false },
  });

  // An empty panel (a manual model nobody described) writes nothing when the
  // reader typed nothing.
  expect(capabilityPatch(null, draftOfProbeRow(null))).toEqual({});
  // And a filled one writes only what was typed.
  expect(capabilityPatch(null, { ...draftOfProbeRow(null), contextWindow: 64000 })).toEqual({
    properties: { contextWindow: 64000 },
  });
});

test("写入文档：每个改动成为一条精确 providerModelRules，未动不新增", () => {
  const document: Record<string, unknown> = {
    providers: [{ id: "gw", api: { type: "openai-chat-completions", baseUrl: "https://gw.example/v1" }, modelIds: ["m"] }],
    providerModelRules: [
      { providerId: "gw", modelId: "m", config: { pricing: { currency: "USD", input: 0.1 } } },
    ],
  };
  const touched = applyCapabilityEdits(document, "gw", [
    { modelId: "m", before: row({ modelId: "m" }), after: { ...draftOfProbeRow(row({ modelId: "m" })), contextWindow: 65536 } },
  ]);
  const rules = touched.providerModelRules as Array<Record<string, unknown>>;
  const existing = rules.find((entry) => entry.providerId === "gw" && entry.modelId === "m") as Record<string, unknown>;
  // The existing rule's pricing survives (a capability edit never drops a
  // sibling field).
  expect((existing.config as Record<string, unknown>).pricing).toEqual({ currency: "USD", input: 0.1 });
  expect(((existing.config as Record<string, unknown>).properties as Record<string, unknown>).contextWindow).toBe(65536);

  // An untouched row appends nothing.
  const untouchedDocument: Record<string, unknown> = { providers: [] };
  const untouched = applyCapabilityEdits(untouchedDocument, "gw", [
    { modelId: "untouched", before: row({ modelId: "untouched" }), after: draftOfProbeRow(row({ modelId: "untouched" })) },
  ]);
  expect(untouched.providerModelRules).toBe(undefined);
});

test("草稿摘要：空草稿明确未声明参数", () => {
  expect(capabilityDraftSummary(draftOfProbeRow(null))).toBe("未声明参数");
  expect(capabilityDraftSummary(draftOfProbeRow(row()))).toBe(
    "128K 上下文 · 8,192 输出 · 工具 · 思考 off/low/medium/high",
  );
});
