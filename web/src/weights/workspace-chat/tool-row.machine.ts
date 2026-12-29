// Pure state machine for the ToolRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ToolRowState = 'waiting' | 'running' | 'done' | 'failed';

export type ToolRowEvent = { readonly type: "facts"; readonly tone: "running" | "done" | "failed", readonly settled: boolean };

export const machine: WeightMachine<ToolRowState, ToolRowEvent> = {
  id: "workspace-chat.tool-row",
  initial: "waiting",
  states: ['waiting', 'running', 'done', 'failed'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    if (event.tone === "failed") return { state: "failed" };
    if (event.tone === "done") return { state: "done" };
    return { state: event.settled ? "running" : "waiting" };
  },
};
