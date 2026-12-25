// The preset catalog's pure behavior (change keel-provider-add-ux): the data
// shape, search, region resolution, endpoint comparison and pasted import.
import { expect, test } from "nsh/test";
import {
  PROVIDER_PRESETS,
  PRESET_GROUPS,
  defaultRegionOf,
  endpointConflict,
  endpointHost,
  normalizeEndpoint,
  parseProviderImport,
  presetById,
  presetKeysUrl,
  presetModelsOf,
  regionOf,
  searchPresets,
  uniqueProviderId,
} from "./provider-presets";

test("预设目录：三类都有条目，首 region 为默认，且不含凭据", () => {
  for (const group of PRESET_GROUPS) {
    expect(PROVIDER_PRESETS.filter((preset) => preset.kind === group.kind).length).toBeGreaterThan(0);
  }
  for (const preset of PROVIDER_PRESETS) {
    expect(preset.regions.length).toBeGreaterThan(0);
    expect(preset.icon.length).toBeGreaterThan(0);
    expect(preset.note.length).toBeGreaterThan(0);
    for (const region of preset.regions) {
      expect(region.baseUrl.startsWith("http")).toBe(true);
      expect(region.apiType.length).toBeGreaterThan(0);
      expect(JSON.stringify(region).toLowerCase().includes("\"key\"")).toBe(false);
    }
  }
  expect(defaultRegionOf(presetById("moonshot")!).id).toBe("cn");
  expect(presetById("ollama")?.noKey).toBe(true);
  expect(presetById("missing")).toBe(undefined);
});

test("预设搜索：名称、host、模型都能命中；多词全匹配；无结果为空", () => {
  expect(searchPresets("openrouter").map((preset) => preset.id)).toContain("openrouter");
  expect(searchPresets("openrouter.ai").map((preset) => preset.id)).toContain("openrouter");
  expect(searchPresets("deepseek-v4.1-flash").map((preset) => preset.id)).toContain("deepseek");
  expect(searchPresets("kimi global").map((preset) => preset.id)).toContain("moonshot");
  expect(searchPresets("本机").map((preset) => preset.id)).toContain("ollama");
  expect(searchPresets("no-such-vendor")).toEqual([]);
  expect(searchPresets("   ").length).toBe(PROVIDER_PRESETS.length);
});

test("区域切换：endpoint 与 keysUrl 跟随 region，recommended models 保留", () => {
  const moonshot = presetById("moonshot")!;
  const global = regionOf(moonshot, "global");
  expect(global.baseUrl).toBe("https://api.moonshot.ai/v1");
  expect(presetKeysUrl(moonshot, global)).toBe("https://platform.moonshot.ai/console/api-keys");
  expect(presetModelsOf(moonshot, global)).toEqual(["kimi-k3"]);
  expect(regionOf(moonshot, "missing")).toBe(moonshot.regions[0]);
  expect(endpointHost(moonshot.regions[0].baseUrl)).toBe("api.moonshot.cn");
});

test("地址归一：尾斜杠、默认端口、查询串与大小写视为同一地址", () => {
  expect(normalizeEndpoint("https://API.Example.com:443/v1/?x=1#y")).toBe("https://api.example.com/v1");
  expect(normalizeEndpoint("https://api.example.com/v1")).toBe("https://api.example.com/v1");
  expect(normalizeEndpoint("http://localhost:80/v1/")).toBe("http://localhost/v1");
  expect(normalizeEndpoint("api.example.com/v1")).toBe("https://api.example.com/v1");
  expect(normalizeEndpoint("https://api.example.com/v2")).not.toBe(
    normalizeEndpoint("https://api.example.com/v1"),
  );
  expect(normalizeEndpoint("   ")).toBe("");
});

test("重复地址：命中另一个 provider，排除自身后不命中", () => {
  const providers = [
    { id: "openai", name: "OpenAI", baseUrl: "https://api.openai.com/v1/" },
    { id: "deepseek", name: "DeepSeek", baseUrl: "https://api.deepseek.com/v1" },
  ];
  expect(endpointConflict(providers, "https://api.openai.com/v1")?.id).toBe("openai");
  expect(endpointConflict(providers, "https://api.openai.com/v1", "openai")).toBe(null);
  expect(endpointConflict(providers, "https://api.deepseek.com/v1")?.name).toBe("DeepSeek");
  expect(endpointConflict(providers, "https://api.example.com/v1")).toBe(null);
});

test("唯一 id：基础 id 可用则原样，冲突时递增，copy 后缀优先", () => {
  expect(uniqueProviderId("local", [])).toBe("local");
  expect(uniqueProviderId("Local Gateway", ["local-gateway"])).toBe("local-gateway-2");
  expect(uniqueProviderId("deepseek", ["deepseek"], "copy")).toBe("deepseek-copy");
  expect(uniqueProviderId("deepseek", ["deepseek", "deepseek-copy"], "copy")).toBe("deepseek-copy-2");
});

test("粘贴导入：单个对象、数组与带 providers 的文档都接受", () => {
  const one = parseProviderImport(
    JSON.stringify({
      id: "local-gw",
      name: "Local GW",
      api: { type: "openai-chat-completions", baseUrl: "https://gw.example/v1" },
      access: { type: "api-key", env: "LOCAL_KEY" },
      modelIds: ["m1", "m2"],
    }),
  );
  expect(one.errors).toEqual([]);
  expect(one.rows[0].credential).toBe("env:LOCAL_KEY");
  expect(one.rows[0].modelIds).toEqual(["m1", "m2"]);

  const array = parseProviderImport(
    JSON.stringify([
      {
        id: "a",
        api: { type: "openai-responses", baseUrl: "https://a.example/v1" },
        access: { type: "api-key", ref: "secret:a" },
      },
      {
        id: "b",
        api: { type: "anthropic-messages", baseUrl: "https://b.example" },
        access: { type: "none" },
      },
    ]),
  );
  expect(array.errors).toEqual([]);
  expect(array.rows.length).toBe(2);
  expect(array.rows[0].credential).toBe("secret:a");
  expect(array.rows[1].credential).toBe("");

  const document = parseProviderImport(
    JSON.stringify({
      schemaVersion: 1,
      providers: [
        {
          id: "doc",
          api: { type: "openai-chat-completions", baseUrl: "https://doc.example/v1" },
          access: { type: "api-key", env: "DOC_KEY" },
        },
      ],
    }),
  );
  expect(document.rows.map((row) => row.id)).toEqual(["doc"]);
});

test("粘贴导入：坏 JSON、缺字段、重复 id、无凭据都给出字段错误", () => {
  expect(parseProviderImport("{").errors.length).toBe(1);
  expect(parseProviderImport("{}").errors.length).toBe(1);
  const bad = parseProviderImport(
    JSON.stringify({
      providers: [
        { id: "ok", api: { type: "openai-chat-completions", baseUrl: "https://ok/v1" }, access: { type: "none" } },
        { id: "ok", api: { type: "openai-chat-completions", baseUrl: "https://ok2/v1" }, access: { type: "none" } },
        { id: "no-access", api: { type: "openai-chat-completions", baseUrl: "https://x/v1" }, access: { type: "api-key" } },
        { id: "bad-api", api: { type: "gemini", baseUrl: "https://x/v1" }, access: { type: "none" } },
        { id: "no-url", api: { type: "openai-chat-completions" }, access: { type: "none" } },
      ],
    }),
  );
  expect(bad.rows.map((row) => row.id)).toEqual(["ok"]);
  expect(bad.errors.length).toBe(4);
  expect(bad.errors.join("\n")).toContain("重复");
  expect(bad.errors.join("\n")).toContain("env 或 ref");
});

test("粘贴导入：baseUrl 必须 http(s)，id/模型 id 以去空白后的值进入文档", () => {
  const invalid = parseProviderImport(
    JSON.stringify([
      {
        id: "bad-scheme",
        api: { type: "openai-chat-completions", baseUrl: "ftp://bad.example/v1" },
        access: { type: "none" },
      },
      {
        id: "with-space",
        api: { type: "openai-chat-completions", baseUrl: "https://bad.example /v1" },
        access: { type: "none" },
      },
    ]),
  );
  expect(invalid.rows).toEqual([]);
  expect(invalid.errors.length).toBe(2);
  expect(invalid.errors.join("\n")).toContain("api.baseUrl");

  const normalized = parseProviderImport(
    JSON.stringify({
      id: "  trimmed-id  ",
      api: { type: "openai-chat-completions", baseUrl: "  https://trim.example/v1  " },
      access: { type: "none" },
      modelIds: ["  m1  ", "m2"],
    }),
  );
  expect(normalized.errors).toEqual([]);
  expect(normalized.rows[0].id).toBe("trimmed-id");
  expect(normalized.rows[0].modelIds).toEqual(["m1", "m2"]);
  // The preview's trimmed facts are exactly what the save writes: the server
  // rejects identifiers with surrounding whitespace.
  expect(normalized.rows[0].provider.id).toBe("trimmed-id");
  expect(normalized.rows[0].provider.modelIds).toEqual(["m1", "m2"]);
  expect((normalized.rows[0].provider.api as Record<string, unknown>).baseUrl).toBe(
    "https://trim.example/v1",
  );
});
