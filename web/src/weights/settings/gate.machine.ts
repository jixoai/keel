// SettingsSectionGateMachine — the page-level five-state permission gate
// (issue #717, issue #368). Pure: `import type` only.
//
// States: loading (permission answer pending), permission (key not held),
// ready (section body may mount). The gate never mounts a body behind a face.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type GateState = "loading" | "permission" | "ready";

export interface GateFacts {
  readonly hasPermissionKey: boolean;
  readonly permissionsLoaded: boolean;
  readonly allowed: boolean;
}

export type GateEvent = { readonly type: "facts"; readonly facts: GateFacts } | { readonly type: "retry" };

export type GateEffect = "reload-gate";

const rejected = (state: GateState, error: string): WeightStep<GateState> => ({ state, error });

export function resolveGateState(facts: GateFacts): GateState {
  if (!facts.hasPermissionKey) return "ready";
  if (!facts.permissionsLoaded) return "loading";
  return facts.allowed ? "ready" : "permission";
}

export const machine: WeightMachine<GateState, GateEvent> = {
  id: "settings.section-gate",
  initial: "loading",
  states: ["loading", "permission", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: resolveGateState(event.facts) };
      case "retry":
        if (state !== "permission") return rejected(state, "not-denied");
        return { state: "loading", effects: [{ type: "reload-gate" }] as readonly WeightEffect<GateEffect>[] };
      default:
        return rejected(state, "unknown-event");
    }
  },
};
