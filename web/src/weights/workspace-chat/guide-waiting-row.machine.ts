// Pure state machine for the GuideWaitingRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type GuideWaitingRowState = "waiting" | "stopping";

export interface GuideWaitingRowFacts { readonly stopping: boolean; }

export type GuideWaitingRowEvent = { readonly type: "facts"; readonly facts: GuideWaitingRowFacts };

export function guideWaitingRowStateOf(facts: GuideWaitingRowFacts): GuideWaitingRowState {
  return facts.stopping ? "stopping" : "waiting";
}

export const machine: WeightMachine<GuideWaitingRowState, GuideWaitingRowEvent> = {
  id: "workspace-chat.guide-waiting-row",
  initial: "waiting",
  states: ["waiting", "stopping"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: guideWaitingRowStateOf(event.facts) };
  },
};
