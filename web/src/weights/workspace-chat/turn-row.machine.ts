// Pure state machine for the TurnRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type TurnRowState = 'synthetic' | 'waiting' | 'streaming' | 'running' | 'interrupted' | 'failed' | 'completed';

export type TurnRowEvent = { readonly type: "facts"; readonly status: "running" | "settling" | "completed" | "interrupted" | "failed", readonly visibleInputCount: number, readonly maintenanceOnly: boolean, readonly isLastRunning: boolean, readonly waiting: boolean, readonly hasPartial: boolean };

export const machine: WeightMachine<TurnRowState, TurnRowEvent> = {
  id: "workspace-chat.turn-row",
  initial: "completed",
  states: ['synthetic', 'waiting', 'streaming', 'running', 'interrupted', 'failed', 'completed'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    if (event.visibleInputCount === 0 && event.maintenanceOnly) return { state: "synthetic" };
    if (event.status === "running" || event.status === "settling") {
      if (event.waiting) return { state: "waiting" };
      if (event.isLastRunning && event.status === "running" && event.hasPartial) return { state: "streaming" };
      return { state: "running" };
    }
    if (event.status === "interrupted") return { state: "interrupted" };
    if (event.status === "failed") return { state: "failed" };
    return { state: "completed" };
  },
};
