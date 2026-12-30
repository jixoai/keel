// SandboxDetailMachine — one sandbox address's detail panel faces (#717 misc
// lane). Pure (`import type` only): closed (no address selected) / loading /
// permission / error / notfound / ready. A 404 (missing or invisible) and an
// unreadable 200 body share the notfound face by contract.
import type { WeightMachine, WeightStep } from "../types";

export const SANDBOX_DETAIL_STATES = ["closed", "loading", "permission", "error", "notfound", "ready"] as const;
export type SandboxDetailState = (typeof SANDBOX_DETAIL_STATES)[number];

export interface SandboxDetailFacts {
  readonly open: boolean;
  readonly loading: boolean;
  readonly notice: "permission" | "error" | "notfound" | null;
  readonly hasDetail: boolean;
}

export type SandboxDetailEvent = { readonly type: "facts"; readonly facts: SandboxDetailFacts } | { readonly type: "retry" };

export type SandboxDetailEffect = "reload-sandbox-detail";

export function sandboxDetailStateOf(facts: SandboxDetailFacts): SandboxDetailState {
  if (!facts.open) return "closed";
  if (facts.loading) return "loading";
  if (facts.notice === "permission") return "permission";
  if (facts.notice === "error") return "error";
  if (facts.notice === "notfound") return "notfound";
  return facts.hasDetail ? "ready" : "loading";
}

export const machine: WeightMachine<SandboxDetailState, SandboxDetailEvent> = {
  id: "books.sandbox-detail",
  initial: "closed",
  states: SANDBOX_DETAIL_STATES,
  transition(state, event): WeightStep<SandboxDetailState> {
    switch (event.type) {
      case "facts":
        return { state: sandboxDetailStateOf(event.facts) };
      case "retry":
        if (state !== "error") return { state, error: "not-error" };
        return { state: "loading", effects: [{ type: "reload-sandbox-detail" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
