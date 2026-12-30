// SettingsCapabilitiesMachine — the 能力 read-only deployment probes (issue
// #717). Pure: `import type` only.
import type { WeightMachine } from "../types";

export type CapabilitiesState = "loading" | "ready" | "auth" | "unsupported" | "unreachable";

export interface CapabilitiesFacts {
  readonly loading: boolean;
  readonly notice: "auth" | "unsupported" | "unreachable" | null;
}

export type CapabilitiesEvent =
  | { readonly type: "facts"; readonly facts: CapabilitiesFacts }
  | { readonly type: "retry" }
  | { readonly type: "load" };

export function resolveCapabilitiesState(facts: CapabilitiesFacts): CapabilitiesState {
  if (facts.notice === "auth") return "auth";
  if (facts.notice === "unsupported") return "unsupported";
  if (facts.notice === "unreachable") return "unreachable";
  if (facts.loading) return "loading";
  return "ready";
}

export const machine: WeightMachine<CapabilitiesState, CapabilitiesEvent> = {
  id: "settings.capabilities",
  initial: "loading",
  states: ["loading", "ready", "auth", "unsupported", "unreachable"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveCapabilitiesState(event.facts) };
    if (event.type === "retry" || event.type === "load") return { state: "loading", effects: [{ type: "reload-capabilities" }] };
    return { state, error: "unknown-event" };
  },
};
