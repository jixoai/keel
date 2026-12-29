// Pure state machine for the ToolRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ToolRowState = "waiting" | "running" | "done" | "failed";

export interface ToolRowFacts {
  readonly tone: "running" | "done" | "failed";
  /** The call has begun executing (its start timestamp landed). A call
   * announced but not yet started is `waiting`; a running one is `running`. */
  readonly started: boolean;
}

export type ToolRowEvent = { readonly type: "facts"; readonly facts: ToolRowFacts };

export function toolRowStateOf(facts: ToolRowFacts): ToolRowState {
  if (facts.tone === "failed") return "failed";
  if (facts.tone === "done") return "done";
  return facts.started ? "running" : "waiting";
}

export const machine: WeightMachine<ToolRowState, ToolRowEvent> = {
  id: "workspace-chat.tool-row",
  initial: "waiting",
  states: ["waiting", "running", "done", "failed"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: toolRowStateOf(event.facts) };
  },
};
