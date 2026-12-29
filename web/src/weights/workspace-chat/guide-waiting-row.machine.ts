// Pure state machine for the GuideWaitingRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type GuideWaitingRowState = 'waiting' | 'stopping';

export type GuideWaitingRowEvent = { readonly type: "facts"; readonly stopping: boolean };

export const machine: WeightMachine<GuideWaitingRowState, GuideWaitingRowEvent> = {
  id: "workspace-chat.guide-waiting-row",
  initial: "waiting",
  states: ['waiting', 'stopping'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: event.stopping ? "stopping" : "waiting" };
  },
};
