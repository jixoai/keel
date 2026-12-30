// Settings provider-import preview machine (issue #717 cleanup).
// Pure module (`import type` only): the import step's preview face — no rows,
// valid rows, invalid rows or a partial parse — is the machine's state; the
// row objects and error strings are payload gated by that state.
import type { WeightMachine, WeightStep } from "../types";

export const PROVIDER_IMPORT_STATES = ["idle", "parsed", "invalid", "partial"] as const;
export type ProviderImportState = (typeof PROVIDER_IMPORT_STATES)[number];

export interface ProviderImportFacts {
  readonly rows: number;
  readonly errors: number;
}

export type ProviderImportEvent = { readonly type: "facts"; readonly facts: ProviderImportFacts } | { readonly type: "reset" };

export function resolveProviderImportState(facts: ProviderImportFacts): ProviderImportState {
  if (facts.errors > 0) return facts.rows > 0 ? "partial" : "invalid";
  return facts.rows > 0 ? "parsed" : "idle";
}

export const machine: WeightMachine<ProviderImportState, ProviderImportEvent> = {
  id: "settings.provider-import",
  initial: "idle",
  states: PROVIDER_IMPORT_STATES,
  transition(state, event): WeightStep<ProviderImportState> {
    switch (event.type) {
      case "facts":
        return { state: resolveProviderImportState(event.facts) };
      case "reset":
        return { state: "idle" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
