// The models.csv catalog match → dialog draft / capability facts helpers
// (issue #669): pure derivations, no rendering. The UI tests compose these with
// the fixture transport and the match card.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { metadataEditPatch, editorSeed, metadataOf } from "./model-catalog";
import {
  catalogCapabilityFromMatch,
  catalogLookupKey,
  catalogMatchIsReference,
  catalogMatchedByLabel,
  catalogMetadataFromMatch,
  catalogReasoningLevels,
  catalogRuleConfig,
} from "./model-catalog-lookup";
import type { ModelCatalogLookupResult } from "./contract";

setLocale("zh-CN");

const result = (overrides: Partial<ModelCatalogLookupResult> = {}): ModelCatalogLookupResult => ({
  query: "gpt-5.2",
  modelId: "gpt-5.2",
  providerId: "openai",
  displayName: "GPT-5.2",
  family: "gpt-5.2",
  kind: "llm",
  matched: true,
  matchedBy: "exact",
  confidence: "confirmed",
  approximate: false,
  iconName: "openai",
  facts: {
    contextWindow: 400000,
    maxOutput: 128000,
    inputModalities: ["text", "image"],
    outputModalities: ["text"],
    reasoning: true,
    toolCall: true,
    structuredOutput: true,
    webSearch: true,
    reasoningEffort: { values: ["none", "low", "medium", "high", "xhigh"], default: "medium", mandatory: false },
    pricing: { currency: "USD", input: 1.75, output: 14 },
  },
  config: {
    providerType: "llm",
    properties: { contextWindow: 400000 },
    taxonomy: { kind: "llm", subcategories: ["chat", "reasoning", "vision"] },
  },
  ...overrides,
});

test("catalog lookup: cache key distinguishes provider and kind", () => {
  expect(catalogLookupKey("gpt-5.2")).toBe("\u0000\u0000gpt-5.2");
  expect(catalogLookupKey(" gpt-5.2 ")).toBe("\u0000\u0000gpt-5.2");
  expect(catalogLookupKey("gpt-5.2", { providerId: "openai" })).toBe("openai\u0000\u0000gpt-5.2");
  expect(catalogLookupKey("gpt-5.2", { providerId: "openai", kind: "llm" })).toBe("openai\u0000llm\u0000gpt-5.2");
});

test("catalog lookup: approximate matches are reference values, exact matches are not", () => {
  expect(catalogMatchIsReference(result())).toBe(false);
  expect(catalogMatchIsReference(result({ approximate: true, confidence: "reference" }))).toBe(true);
  expect(catalogMatchIsReference(result({ approximate: false, confidence: "reference" }))).toBe(true);
  expect(catalogMatchIsReference(result({ matched: false }))).toBe(false);
  // A miss never carries a reference label.
  expect(catalogMatchIsReference(result({ matched: false, approximate: true, confidence: "reference" }))).toBe(false);
});

test("catalog lookup: matchedBy labels cover every matcher step and unknown values", () => {
  expect(catalogMatchedByLabel("exact")).toBe("精确 ID");
  expect(catalogMatchedByLabel("case-insensitive")).toBe("忽略大小写");
  expect(catalogMatchedByLabel("normalized")).toBe("规范化 ID");
  expect(catalogMatchedByLabel("family-prefix")).toBe("家族前缀");
  expect(catalogMatchedByLabel("token-overlap")).toBe("词重叠");
  expect(catalogMatchedByLabel("future-step")).toBe("未知匹配方式");
  expect(catalogMatchedByLabel(undefined)).toBe("未知匹配方式");
});

test("catalog lookup: effort levels map none→off and drop unknown tokens", () => {
  expect(catalogReasoningLevels(result())).toEqual(["off", "low", "medium", "high", "xhigh"]);
  expect(
    catalogReasoningLevels(result({ facts: { reasoningEffort: { values: ["max", "xhigh", "none", "turbo"] } } })),
  ).toEqual(["off", "xhigh", "max"]);
  expect(catalogReasoningLevels(result({ facts: {} }))).toEqual([]);
});

test("catalog lookup: draft metadata carries only published facts and preserves taxonomy", () => {
  const draft = catalogMetadataFromMatch(result());
  expect(draft.providerType).toBe("llm");
  expect(draft.contextWindow).toBe(400000);
  expect(draft.maxOutputTokens).toBe(128000);
  expect(draft.inputFormat).toEqual({ text: true, image: true, video: false, audio: false, pdf: false });
  expect(draft.outputFormat).toEqual({ text: true, image: false, video: false, audio: false });
  expect(draft.supportsToolCall).toBe(true);
  expect(draft.supportsJsonSchemaOutput).toBe(true);
  expect(draft.supportsNativeWebSearch).toBe(true);
  expect(draft.reasoningLevels).toEqual(["off", "low", "medium", "high", "xhigh"]);
  expect(Object.keys(draft.reasoningLevelMap ?? {})).toEqual(["off", "low", "medium", "high", "xhigh"]);
  expect(draft.pricing).toEqual({ currency: "USD", input: 1.75, output: 14 });
  expect(draft.taxonomy).toEqual({ kind: "llm", subcategories: ["chat", "reasoning", "vision"] });

  // A partial row (no limits, no price) leaves those draft fields absent so an
  // apply never blanks declared facts.
  const partial = catalogMetadataFromMatch(
    result({
      facts: { inputModalities: ["text"], toolCall: false, reasoningEffort: { values: ["none"] } },
      config: { providerType: "llm" },
    }),
  );
  expect(partial.contextWindow).toBe(undefined);
  expect(partial.maxOutputTokens).toBe(undefined);
  expect(partial.pricing).toBe(undefined);
  expect(partial.taxonomy).toBe(undefined);
  expect(partial.inputFormat).toEqual({ text: true, image: false, video: false, audio: false, pdf: false });
  expect(partial.reasoningLevels).toEqual(["off"]);
  expect(partial.supportsToolCall).toBe(false);

  // A miss produces nothing (never fabricated facts).
  expect(catalogMetadataFromMatch(result({ matched: false }))).toEqual({});
});

test("catalog lookup: applying to a draft changes only the applied fields on save", () => {
  // The form's baseline is the resolved model's facts; applying the catalog
  // values changes the draft relative to that baseline, so the save patch
  // carries exactly those groups and no untouched ones.
  const baseline = editorSeed(
    metadataOf({
      providerId: "s2api",
      modelId: "deepseek-v4.1-flash",
      providerType: "llm",
      properties: {
        contextWindow: 128000,
        inputFormat: { text: true, image: false, video: false, audio: false, pdf: false },
        outputFormat: { text: true },
        supportsToolCall: true,
      },
      options: { maxOutputTokens: { max: 8192 }, reasoningLevel: { values: ["off", "low", "high"], map: { off: {}, low: {}, high: {} } } },
      pricing: { currency: "USD", input: 0.27, output: 1.1 },
    }),
  );
  const applied = { ...baseline, ...catalogMetadataFromMatch(result()) };
  const patch = metadataEditPatch(baseline, applied);
  const properties = patch.properties as Record<string, unknown>;
  expect(properties.contextWindow).toBe(400000);
  expect(properties.inputFormat).toEqual({ image: true });
  // Unchanged booleans stay absent; only changed groups are written.
  expect(properties.supportsToolCall).toBe(undefined);
  expect(properties.supportsJsonSchemaOutput).toBe(true);
  expect((patch.options as Record<string, unknown>).maxOutputTokens).toEqual({ max: 128000 });
  expect((patch.pricing as Record<string, unknown>).input).toBe(1.75);
  expect((patch.pricing as Record<string, unknown>).output).toBe(14);
  expect((patch.taxonomy as Record<string, unknown>).kind).toBe("llm");
  // An untouched save stays a no-op.
  expect(metadataEditPatch(baseline, baseline)).toEqual({});
});

test("catalog lookup: capability facts and ready rule config come from the match", () => {
  expect(catalogCapabilityFromMatch(result())).toEqual({
    supportsTools: true,
    supportsImage: true,
    supportsReasoning: true,
    contextWindow: 400000,
    maxOutputTokens: 128000,
    reasoningLevels: ["off", "low", "medium", "high", "xhigh"],
  });
  // Only published facts are present: an absent toolCall/metric leaves the
  // draft field untouched instead of writing a conservative false.
  expect(catalogCapabilityFromMatch(result({ facts: { contextWindow: 8000 } }))).toEqual({ contextWindow: 8000 });
  expect(catalogCapabilityFromMatch(result({ facts: { toolCall: false, inputModalities: ["text"] } }))).toEqual({
    supportsTools: false,
    supportsImage: false,
  });
  expect(catalogCapabilityFromMatch(result({ matched: false }))).toEqual({});
  expect(catalogRuleConfig(result())).toEqual(result().config);
  expect(catalogRuleConfig(result({ matched: false }))).toBe(undefined);
  expect(catalogRuleConfig(result({ config: {} }))).toBe(undefined);
});

// Issue #710 review P3: the editor/add flow read every declared model in ONE
// batched catalog request (the server answers 64 ids per call) and share the
// per-id cache; a result already cached or in flight is never re-requested.
test("catalog lookup: store batches declared model ids into one request and skips cached ids", async () => {
  const { KeelHttp } = await import("./http");
  type FetchLikeLocal = NonNullable<ConstructorParameters<typeof KeelHttp>[1]>;
  const { store } = await import("./store");
  const calls: string[] = [];
  const fetchImpl: FetchLikeLocal = async (input: unknown) => {
    const url = new URL(String(input), "http://stub");
    calls.push(url.search);
    const ids = url.searchParams.getAll("modelId");
    const results = ids.map((id) => ({
      query: id,
      modelId: id,
      providerId: "deepseek",
      matched: true,
      matchedBy: "exact",
      confidence: "confirmed",
      approximate: false,
      iconName: id.startsWith("deepseek") ? "deepseek" : "openai",
      kind: "llm",
      facts: { contextWindow: 128000 },
    }));
    return new Response(
      JSON.stringify({ query: ids[0] ?? "", results }),
      { status: 200, headers: { "content-type": "application/json" } },
    );
  };
  store.useHTTPForTest(new KeelHttp("http://stub", fetchImpl));
  // Clear this store's cache so the test counts its own requests.
  store.catalogLookups.set({});
  store.catalogLookupErrors.set({});
  store.catalogLookupPending.set({});
  try {
    const first = await store.lookupModelCatalogBatch([
      "deepseek-v4.1-flash",
      "deepseek-chat",
      "gpt-5.2",
      "gpt-5.2",
      "  ",
    ]);
    // One request for all three unique ids (the duplicate and blank skipped).
    expect(calls.length).toBe(1);
    const sent = new URLSearchParams(calls[0]);
    expect(sent.getAll("modelId")).toEqual(["deepseek-v4.1-flash", "deepseek-chat", "gpt-5.2"]);
    expect(first["deepseek-v4.1-flash"]?.iconName).toBe("deepseek");
    expect(first["gpt-5.2"]?.iconName).toBe("openai");
    // The cache answers later calls with no new request.
    expect(store.catalogLookupFor("deepseek-v4.1-flash")?.matched).toBe(true);
    await store.lookupModelCatalogBatch(["deepseek-v4.1-flash"]);
    expect(calls.length).toBe(1);
    // A batch larger than 64 splits into chunks.
    const many = Array.from({ length: 70 }, (_, i) => `model-${i}`);
    const second = await store.lookupModelCatalogBatch(many);
    expect(calls.length).toBe(3);
    expect(Object.keys(second).length).toBe(70);
    expect(second["model-69"]?.matched).toBe(true);
  } finally {
    store.useHTTPForTest(null);
    store.catalogLookups.set({});
    store.catalogLookupErrors.set({});
    store.catalogLookupPending.set({});
  }
});
