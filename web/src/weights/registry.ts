// The Weight registry — the single entry for every domain manifest.
//
// Domain lanes add `web/src/weights/<domain>/manifest.ts` (exporting
// `domainWeights: WeightMeta[]`) and run `node scripts/gen-weight-registry.mjs`
// to regenerate `registry.generated.ts`; nothing else is edited by hand here.
// ComponentsPreview and the composition lint read the same registry.
import type { WeightDomainEntry } from "./registry.generated";
import { weightDomainModules } from "./registry.generated";
import type { WeightMachine, WeightMeta, WeightStateId } from "./types";
import { weightMetaMissingStates } from "./runtime";

export type { WeightDomainEntry };

/** Every registered Weight, in domain-manifest order. */
export function weightRegistry(): WeightMeta[] {
  return weightDomainModules.flatMap((entry) => [...entry.weights]);
}

/** The domain entries (module path + weights) for preview category grouping. */
export function weightRegistryByDomain(): readonly WeightDomainEntry[] {
  return weightDomainModules;
}

/** The Weights of one domain directory, in manifest order. */
export function weightRegistryForDomain(domain: string): WeightMeta[] {
  return weightRegistry().filter((meta) => meta.domain === domain);
}

/** One Weight by its globally unique id, or undefined. */
export function weightMetaById(id: string): WeightMeta | undefined {
  return weightRegistry().find((meta) => meta.id === id);
}

/** Machine states a WeightMeta fails to map to a preview state (empty = the
 * meta and machine agree). Preview hosts call this so a missing state is a
 * visible failure instead of a silently dropped preview. */
export function weightMetaUnmapped<State extends WeightStateId, Event>(
  meta: WeightMeta,
  machine: WeightMachine<State, Event>,
): State[] {
  return weightMetaMissingStates(meta, machine);
}
