// Automatic provider-logo matching (issue #710).
//
// The logo a provider editor offers as「自动匹配」is one pure decision:
//
//   1. the provider id (or a documented alias, including agent ids such as
//      `claude-code`, `gemini-cli`, `github-copilot`) resolves to a bundled
//      mark in `provider-logos.ts`; else
//   2. the provider's model ids: when the existing models.csv catalog lookups
//      for those ids resolve to ONE creator `iconName`, that mark is offered.
//
// Unknown or ambiguous -> undefined: the caller keeps the neutral placeholder
// and never borrows another vendor's mark. No IO and no store here; the editor
// passes the store's cached `catalogLookups` record.
import type { ModelCatalogLookupResult } from "./contract";
import { PROVIDER_LOGOS, providerLogoEntryOf, providerLogoKeyOf } from "./provider-logos";

export type ProviderLogoMatchVia = "provider-id" | "model-catalog";

export interface ProviderLogoMatch {
  /** The `PROVIDER_LOGOS` key of the matched mark. */
  readonly key: string;
  /** The mark's readable name. */
  readonly name: string;
  /** Whether the mark is a brand creator mark or an agent mark. */
  readonly kind: "brand" | "agent";
  /** How the match was found. */
  readonly via: ProviderLogoMatchVia;
}

const asRecord = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};

const normalized = (value: unknown): string =>
  typeof value === "string" ? value.trim().toLowerCase() : "";

/** Resolve the automatic logo match for a provider editor. */
export function providerLogoMatchOf(input: {
  providerId?: string | null;
  modelIds?: readonly string[];
  catalogLookups?: Readonly<Record<string, ModelCatalogLookupResult>> | null;
}): ProviderLogoMatch | undefined {
  // 1. The provider id (or alias) wins: `openai`, `x-ai`, `claude-code`, …
  const key = providerLogoKeyOf(input.providerId ?? undefined);
  if (key !== undefined) {
    const entry = providerLogoEntryOf(key);
    if (entry !== undefined) {
      return { key, name: entry.name, kind: entry.mark, via: "provider-id" };
    }
  }
  // 2. Otherwise the existing catalog lookups for the provider's model ids:
  //    one unique creator iconName fills an unknown provider id.
  const modelIds = new Set(
    (input.modelIds ?? []).map((id) => normalized(id)).filter((id) => id !== ""),
  );
  if (modelIds.size === 0) return undefined;
  const lookups = asRecord(input.catalogLookups);
  const iconNames = new Set<string>();
  for (const value of Object.values(lookups)) {
    const result = asRecord(value) as Partial<ModelCatalogLookupResult>;
    if (result.matched !== true) continue;
    const matchesModel = modelIds.has(normalized(result.modelId)) || modelIds.has(normalized(result.query));
    if (!matchesModel) continue;
    const iconName = normalized(result.iconName);
    if (iconName !== "") iconNames.add(iconName);
  }
  if (iconNames.size !== 1) return undefined;
  const [iconName] = [...iconNames];
  const matchedKey = providerLogoKeyOf(iconName);
  if (matchedKey === undefined) return undefined;
  const entry = providerLogoEntryOf(matchedKey);
  if (entry === undefined) return undefined;
  // Creator lookup mappings stay brand-only (spec): an agent mark is never
  // offered as a catalog-matched creator mark, even if the lookup names it.
  if (entry.mark !== "brand") return undefined;
  return { key: matchedKey, name: entry.name, kind: entry.mark, via: "model-catalog" };
}

export interface ProviderLogoPickerEntry {
  readonly key: string;
  readonly name: string;
  readonly mark: "brand" | "agent";
}

/** The builtin logo picker's rows: every bundled mark (brand first, then
 * agent), filtered by the search text over name and key. Pure, so the picker's
 * coverage of the full pack (41 manifest icons + the other bundled brands) is
 * testable without the dialog. */
export function providerLogoPickerEntries(query: string | null | undefined): ProviderLogoPickerEntry[] {
  const needle = normalized(query);
  const rows: ProviderLogoPickerEntry[] = Object.entries(PROVIDER_LOGOS).map(([key, entry]) => ({
    key,
    name: entry.name,
    mark: entry.mark,
  }));
  const filtered = needle === ""
    ? rows
    : rows.filter((row) => row.name.toLowerCase().includes(needle) || row.key.includes(needle));
  return filtered.sort((a, b) => {
    if (a.mark !== b.mark) return a.mark === "brand" ? -1 : 1;
    return a.name.localeCompare(b.name) || a.key.localeCompare(b.key);
  });
}
