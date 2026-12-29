// Pure state machine for the OfflineBanner Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type OfflineBannerState = "online" | "offline";

export interface OfflineBannerFacts { readonly offline: boolean; }

export type OfflineBannerEvent = { readonly type: "facts"; readonly facts: OfflineBannerFacts };

export function offlineBannerStateOf(facts: OfflineBannerFacts): OfflineBannerState {
  return facts.offline ? "offline" : "online";
}

export const machine: WeightMachine<OfflineBannerState, OfflineBannerEvent> = {
  id: "workspace-chat.offline-banner",
  initial: "online",
  states: ["online", "offline"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: offlineBannerStateOf(event.facts) };
  },
};
