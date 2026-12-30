// SandboxTreeMachine — the device-bound sandbox tree's faces (#717 misc lane).
// Pure (`import type` only): loading / permission / error / empty / ready.
import type { WeightMachine, WeightStep } from "../types";

export const SANDBOX_TREE_STATES = ["loading", "permission", "error", "empty", "ready"] as const;
export type SandboxTreeState = (typeof SANDBOX_TREE_STATES)[number];

export interface SandboxTreeFacts {
  readonly loading: boolean;
  readonly notice: "permission" | "error" | null;
  readonly sandboxCount: number;
}

export type SandboxTreeEvent = { readonly type: "facts"; readonly facts: SandboxTreeFacts } | { readonly type: "retry" };

export type SandboxTreeEffect = "reload-sandbox-tree";

export function sandboxTreeStateOf(facts: SandboxTreeFacts): SandboxTreeState {
  if (facts.loading) return "loading";
  if (facts.notice === "permission") return "permission";
  if (facts.notice === "error") return "error";
  return facts.sandboxCount === 0 ? "empty" : "ready";
}

export const machine: WeightMachine<SandboxTreeState, SandboxTreeEvent> = {
  id: "books.sandbox-tree",
  initial: "loading",
  states: SANDBOX_TREE_STATES,
  transition(state, event): WeightStep<SandboxTreeState> {
    switch (event.type) {
      case "facts":
        return { state: sandboxTreeStateOf(event.facts) };
      case "retry":
        if (state !== "error") return { state, error: "not-error" };
        return { state: "loading", effects: [{ type: "reload-sandbox-tree" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
