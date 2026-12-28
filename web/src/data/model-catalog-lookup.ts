// The models.csv catalog lookup vocabulary for the settings surface (issue
// #669): pure derivations from one `GET /v1/models/catalog` result into the
// dialog's draft fields and capability panel. No IO and no state here; the
// store owns the request and cache, the screen composes the card.
import { t } from "nsh/i18n";
import {
  REASONING_LEVELS,
  normalizeReasoningLevels,
  type ModelMetadata,
} from "./model-catalog";
import type { ModelCatalogLookupResult, ModelPricingView } from "./contract";
import type { ProbeCapabilityDraft } from "./probe-capabilities";

/** The cache/dedupe key of one lookup: provider and kind narrow the result. */
export function catalogLookupKey(
  modelId: string,
  options?: { providerId?: string; kind?: string },
): string {
  return `${options?.providerId ?? ""}\u0000${options?.kind ?? ""}\u0000${modelId.trim()}`;
}

/** Whether a matched result is a 参考值 (reference) rather than a confirmed
 * fact. Confirmed means exact (case included); every other matcher step is
 * approximate and the UI must label it. */
export function catalogMatchIsReference(result: ModelCatalogLookupResult): boolean {
  if (!result.matched) return false;
  return result.approximate === true || result.confidence === "reference";
}

/** The reader-facing match-method label. An unknown future value is shown as
 * unknown instead of a raw token. */
export function catalogMatchedByLabel(matchedBy: string | undefined): string {
  switch (matchedBy) {
    case "exact":
      return t("settings.models.catalog.matchedBy.exact");
    case "case-insensitive":
      return t("settings.models.catalog.matchedBy.caseInsensitive");
    case "normalized":
      return t("settings.models.catalog.matchedBy.normalized");
    case "family-prefix":
      return t("settings.models.catalog.matchedBy.familyPrefix");
    case "token-overlap":
      return t("settings.models.catalog.matchedBy.tokenOverlap");
    default:
      return t("settings.models.catalog.matchedBy.unknown");
  }
}

const asRecord = (value: unknown): Record<string, unknown> =>
  value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};

const formatOf = (
  modalities: readonly string[] | undefined,
  keys: readonly string[],
): Record<string, boolean> =>
  Object.fromEntries(keys.map((key) => [key, modalities?.includes(key) === true]));

/** The upstream effort vocabulary mapped onto the runtime levels ("none" ->
 * "off"), in runtime order. Empty when upstream published no effort levels. */
export function catalogReasoningLevels(result: ModelCatalogLookupResult): string[] {
  const values = result.facts?.reasoningEffort?.values ?? [];
  const mapped = new Set<string>();
  for (const value of values) {
    const level = value === "none" ? "off" : value;
    if ((REASONING_LEVELS as readonly string[]).includes(level)) mapped.add(level);
  }
  return normalizeReasoningLevels([...mapped]);
}

const pricingFromFacts = (result: ModelCatalogLookupResult): ModelPricingView | undefined => {
  const pricing = result.facts?.pricing;
  if (!pricing) return undefined;
  const out: ModelPricingView = {
    currency: pricing.currency?.trim() || undefined,
    input: pricing.input,
    output: pricing.output,
    cacheRead: pricing.cacheRead,
    cacheWrite: pricing.cacheWrite,
    free: pricing.free === true ? true : undefined,
    notes: pricing.notes?.trim() || undefined,
  };
  return Object.values(out).some((value) => value !== undefined) ? out : undefined;
};

/** The dialog draft fields a catalog match proposes. Only fields the catalog
 * actually published are present (absent = leave the current draft alone), so
 * applying a partial catalog row cannot blank a declared capability. */
export function catalogMetadataFromMatch(result: ModelCatalogLookupResult): Partial<ModelMetadata> {
  if (!result.matched || !result.facts) return {};
  const facts = result.facts;
  const config = asRecord(result.config);
  const configProviderType = typeof config.providerType === "string" ? config.providerType : undefined;
  const taxonomyRecord = asRecord(config.taxonomy);
  const taxonomyKind = typeof taxonomyRecord.kind === "string" && taxonomyRecord.kind ? taxonomyRecord.kind : undefined;
  const taxonomySubs = Array.isArray(taxonomyRecord.subcategories)
    ? taxonomyRecord.subcategories.filter((item): item is string => typeof item === "string")
    : undefined;
  const levels = catalogReasoningLevels(result);
  const pricing = pricingFromFacts(result);
  const draft: Partial<ModelMetadata> = {};
  if (configProviderType) draft.providerType = configProviderType;
  if (taxonomyKind || (taxonomySubs && taxonomySubs.length > 0)) {
    draft.taxonomy = {
      ...(taxonomyKind ? { kind: taxonomyKind } : {}),
      ...(taxonomySubs ? { subcategories: taxonomySubs } : {}),
    };
  }
  if (facts.contextWindow !== undefined) draft.contextWindow = facts.contextWindow;
  if (facts.maxOutput !== undefined) draft.maxOutputTokens = facts.maxOutput;
  if (facts.inputModalities) {
    draft.inputFormat = formatOf(facts.inputModalities, ["text", "image", "video", "audio", "pdf"]);
  }
  if (facts.outputModalities) {
    draft.outputFormat = formatOf(facts.outputModalities, ["text", "image", "video", "audio"]);
  }
  if (facts.toolCall !== undefined) draft.supportsToolCall = facts.toolCall;
  if (facts.structuredOutput !== undefined) draft.supportsJsonSchemaOutput = facts.structuredOutput;
  if (facts.webSearch !== undefined) draft.supportsNativeWebSearch = facts.webSearch;
  if (levels.length > 0) {
    draft.reasoningLevels = levels;
    draft.reasoningLevelMap = Object.fromEntries(levels.map((level) => [level, {}]));
  }
  if (pricing) draft.pricing = pricing;
  return draft;
}

/** The provider capability panel's six facts from a catalog match. A catalog
 * row that publishes no limits leaves the draft's field untouched (only
 * present keys are returned). */
export function catalogCapabilityFromMatch(result: ModelCatalogLookupResult): Partial<ProbeCapabilityDraft> {
  if (!result.matched || !result.facts) return {};
  const facts = result.facts;
  const levels = catalogReasoningLevels(result);
  const draft: Partial<ProbeCapabilityDraft> = {};
  if (facts.contextWindow !== undefined) draft.contextWindow = facts.contextWindow;
  if (facts.maxOutput !== undefined) draft.maxOutputTokens = facts.maxOutput;
  if (facts.toolCall !== undefined) draft.supportsTools = facts.toolCall;
  if (facts.inputModalities !== undefined) draft.supportsImage = facts.inputModalities.includes("image");
  if (facts.reasoning !== undefined || levels.length > 0) {
    draft.supportsReasoning = facts.reasoning === true || levels.length > 0;
  }
  if (levels.length > 0) draft.reasoningLevels = levels;
  return draft;
}

/** The provider-editor/add flow's explicit config proposal: the ready-to-save
 * `providerModelRules` config, kept opaque and written only when the reader
 * presses the apply action. */
export function catalogRuleConfig(result: ModelCatalogLookupResult): Record<string, unknown> | undefined {
  if (!result.matched || !result.config) return undefined;
  const config = asRecord(result.config);
  return Object.keys(config).length > 0 ? config : undefined;
}
