// IdentityPageMachine — the 身份 chapter's gate and index/paper states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const IDENTITY_STATES = ["permission", "loading", "error", "empty", "ready"] as const;
export type IdentityState = (typeof IDENTITY_STATES)[number];

export interface IdentityFacts {
  readonly allowed: boolean;
  readonly loading: boolean;
  readonly hasError: boolean;
  readonly count: number;
}

export type IdentityEvent = { readonly type: "facts"; readonly facts: IdentityFacts };

export function identityStateOf(facts: IdentityFacts): IdentityState {
  if (!facts.allowed) return "permission";
  if (facts.hasError) return "error";
  if (facts.loading && facts.count === 0) return "loading";
  if (facts.count === 0) return "empty";
  return "ready";
}

export const machine: WeightMachine<IdentityState, IdentityEvent> = {
  id: "books.identity",
  initial: "loading",
  states: IDENTITY_STATES,
  transition(state, event): WeightStep<IdentityState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: identityStateOf(event.facts) };
  },
};
