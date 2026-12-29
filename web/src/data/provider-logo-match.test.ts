// Automatic provider-logo matching (issue #710): provider id/alias first, then
// the unique creator iconName among the existing catalog lookups for the
// provider's model ids. Unknown or ambiguous stays undefined (placeholder).
import { expect, test } from "nsh/test";
import type { ModelCatalogLookupResult } from "./contract";
import { providerLogoMatchOf, providerLogoPickerEntries } from "./provider-logo-match";
import { MODELS_JSON_AGENT_ICONS, MODELS_JSON_ICONS } from "./models-json-icons";

const lookup = (modelId: string, iconName: string | undefined): ModelCatalogLookupResult => ({
  query: modelId,
  modelId,
  matched: true,
  matchedBy: "exact",
  iconName,
});

const lookups = (...rows: ModelCatalogLookupResult[]): Record<string, ModelCatalogLookupResult> => {
  const out: Record<string, ModelCatalogLookupResult> = {};
  for (const row of rows) out[`\u0000\u0000${row.modelId}`] = row;
  return out;
};

test("logo match: provider id and aliases match first (brand and agent)", () => {
  const cases: Array<[string, string, "brand" | "agent"]> = [
    ["openai", "openai", "brand"],
    ["x-ai", "xai", "brand"],
    ["claude-code", "claudecode", "agent"],
    ["claude", "claudecode", "agent"],
    ["codex", "codex", "agent"],
    ["gemini-cli", "geminicli", "agent"],
    ["github-copilot", "githubcopilot", "agent"],
    ["command-code", "commandcode", "agent"],
    ["hermes", "hermesagent", "agent"],
    ["zcode", "zai", "agent"],
    ["grok", "grok", "agent"],
    ["kimi", "kimi", "agent"],
    ["qwen", "qwen", "agent"],
    ["alibaba", "alibaba", "brand"],
    ["gemini", "google", "brand"],
    ["xai", "xai", "brand"],
  ];
  for (const [providerId, key, kind] of cases) {
    const match = providerLogoMatchOf({ providerId, modelIds: [] });
    expect(match?.key).toBe(key);
    expect(match?.kind).toBe(kind);
    expect(match?.via).toBe("provider-id");
    expect(match?.name.length).toBeGreaterThan(0);
  }
  // Case and whitespace are not identity.
  expect(providerLogoMatchOf({ providerId: " Claude-Code " })?.key).toBe("claudecode");
});

test("logo match: a unique catalog iconName fills an unknown provider id", () => {
  const match = providerLogoMatchOf({
    providerId: "s2api",
    modelIds: ["deepseek-v4.1-flash"],
    catalogLookups: lookups(lookup("deepseek-v4.1-flash", "deepseek")),
  });
  expect(match).toEqual({ key: "deepseek", name: "DeepSeek", kind: "brand", via: "model-catalog" });
  // A provider id that matches a mark never consults the model lookups.
  const direct = providerLogoMatchOf({
    providerId: "openai",
    modelIds: ["deepseek-v4.1-flash"],
    catalogLookups: lookups(lookup("deepseek-v4.1-flash", "deepseek")),
  });
  expect(direct?.via).toBe("provider-id");
  expect(direct?.key).toBe("openai");
  // The lookup's query field names the model id too (a cache keyed by a
  // provider/kind-prefixed key still matches its query).
  const byQuery = providerLogoMatchOf({
    providerId: "custom-relay",
    modelIds: ["gpt-5.2"],
    catalogLookups: { "k": { ...lookup("x", "openai"), query: "gpt-5.2" } },
  });
  expect(byQuery?.key).toBe("openai");
  expect(byQuery?.via).toBe("model-catalog");
});

test("logo match: ambiguous, missing or unmatched lookups stay undefined", () => {
  // Two different creator iconNames resolve for the provider's models: ambiguous.
  const ambiguous = providerLogoMatchOf({
    providerId: "s2api",
    modelIds: ["deepseek-v4.1-flash", "claude-sonnet-5"],
    catalogLookups: lookups(
      lookup("deepseek-v4.1-flash", "deepseek"),
      lookup("claude-sonnet-5", "anthropic"),
    ),
  });
  expect(ambiguous).toBe(undefined);
  // Two models resolving to the same mark are NOT ambiguous.
  const sameMark = providerLogoMatchOf({
    providerId: "s2api",
    modelIds: ["deepseek-v4.1-flash", "deepseek-chat"],
    catalogLookups: lookups(
      lookup("deepseek-v4.1-flash", "deepseek"),
      lookup("deepseek-chat", "deepseek"),
    ),
  });
  expect(sameMark?.key).toBe("deepseek");
  // Unknown provider, no lookups for its models.
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("other", "openai")) })).toBe(undefined);
  // Unknown provider, model lookup matched but carries no iconName.
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", undefined)) })).toBe(undefined);
  // Unmatched lookup (matched: false) never yields a mark.
  expect(providerLogoMatchOf({
    providerId: "s2api",
    modelIds: ["x"],
    catalogLookups: { k: { query: "x", modelId: "x", matched: false, iconName: "openai" } },
  })).toBe(undefined);
  // Unknown provider, no models, no lookups, empty/absent inputs.
  expect(providerLogoMatchOf({})).toBe(undefined);
  expect(providerLogoMatchOf({ providerId: "", modelIds: [], catalogLookups: null })).toBe(undefined);
  // An iconName with no bundled mark is unknown (never a placeholder borrow).
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", "not-a-real-icon")) })).toBe(undefined);
  // Creator lookup mappings stay brand-only: an agent mark named by a lookup
  // (even through an alias) never becomes the catalog-matched creator mark.
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", "claudecode")) })).toBe(undefined);
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", "claude-code")) })).toBe(undefined);
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", "grok")) })).toBe(undefined);
  expect(providerLogoMatchOf({ providerId: "s2api", modelIds: ["x"], catalogLookups: lookups(lookup("x", "kimi")) })).toBe(undefined);
  // The same names still resolve through the provider-id branch (agent ids).
  expect(providerLogoMatchOf({ providerId: "claude-code", modelIds: [] })?.key).toBe("claudecode");
  // A protocol name is not a vendor.
  expect(providerLogoMatchOf({ providerId: "openai-compatible", modelIds: [] })).toBe(undefined);
});

test("logo picker: lists all 41 manifest icons (brand first) and filters by name/key", () => {
  const all = providerLogoPickerEntries("");
  const manifestNames = [
    ...MODELS_JSON_ICONS.map((icon) => icon.iconName),
    ...MODELS_JSON_AGENT_ICONS.map((icon) => icon.iconName),
  ];
  expect(manifestNames.length).toBe(41);
  for (const name of manifestNames) {
    expect(all.some((row) => row.key === name)).toBe(true);
  }
  // Brand marks come before agent marks.
  const firstAgent = all.findIndex((row) => row.mark === "agent");
  expect(firstAgent).toBeGreaterThan(0);
  expect(all.slice(0, firstAgent).every((row) => row.mark === "brand")).toBe(true);
  expect(all.slice(firstAgent).every((row) => row.mark === "agent")).toBe(true);
  // Search matches name and key, case-insensitively.
  expect(providerLogoPickerEntries("claude").map((row) => row.key)).toContain("claudecode");
  expect(providerLogoPickerEntries("gemini").map((row) => row.key)).toContain("google");
  expect(providerLogoPickerEntries("gemini").map((row) => row.key)).toContain("geminicli");
  expect(providerLogoPickerEntries("  cursor ").map((row) => row.key)).toEqual(["cursor"]);
  expect(providerLogoPickerEntries("no-such-mark")).toEqual([]);
});
