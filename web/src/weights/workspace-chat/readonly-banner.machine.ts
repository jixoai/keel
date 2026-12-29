// Pure state machine for the ReadonlyBanner Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ReadonlyBannerState = "hidden" | "readonly";

export interface ReadonlyBannerFacts { readonly readOnly: boolean; }

export type ReadonlyBannerEvent = { readonly type: "facts"; readonly facts: ReadonlyBannerFacts };

export function readonlyBannerStateOf(facts: ReadonlyBannerFacts): ReadonlyBannerState {
  return facts.readOnly ? "readonly" : "hidden";
}

export const machine: WeightMachine<ReadonlyBannerState, ReadonlyBannerEvent> = {
  id: "workspace-chat.readonly-banner",
  initial: "hidden",
  states: ["hidden", "readonly"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: readonlyBannerStateOf(event.facts) };
  },
};
