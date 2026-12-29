// Pure state machine for the ConnectionBanner Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ConnectionBannerState = "hidden" | "reconnecting";

export interface ConnectionBannerFacts { readonly reconnecting: boolean; }

export type ConnectionBannerEvent = { readonly type: "facts"; readonly facts: ConnectionBannerFacts };

export function connectionBannerStateOf(facts: ConnectionBannerFacts): ConnectionBannerState {
  return facts.reconnecting ? "reconnecting" : "hidden";
}

export const machine: WeightMachine<ConnectionBannerState, ConnectionBannerEvent> = {
  id: "workspace-chat.connection-banner",
  initial: "hidden",
  states: ["hidden", "reconnecting"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: connectionBannerStateOf(event.facts) };
  },
};
