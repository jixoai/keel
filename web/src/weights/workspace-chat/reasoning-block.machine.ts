// Pure state machine for the ReasoningBlock Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ReasoningState = "streaming-collapsed" | "streaming-expanded" | "settled-collapsed" | "settled-expanded";

export interface ReasoningFacts {
  readonly running: boolean;
  readonly open: boolean;
}

export type ReasoningEvent =
  | { readonly type: "facts"; readonly facts: ReasoningFacts }
  | { readonly type: "toggle" }
  | { readonly type: "open"; readonly open: boolean }
  | { readonly type: "running"; readonly running: boolean };

export function reasoningStateOf(facts: ReasoningFacts): ReasoningState {
  return `${facts.running ? "streaming" : "settled"}-${facts.open ? "expanded" : "collapsed"}` as ReasoningState;
}

export const machine: WeightMachine<ReasoningState, ReasoningEvent> = {
  id: "workspace-chat.reasoning-block",
  initial: "settled-collapsed",
  states: ["streaming-collapsed", "streaming-expanded", "settled-collapsed", "settled-expanded"],
  transition(state, event) {
    const [runtime, open] = state.split("-") as ["streaming" | "settled", "collapsed" | "expanded"];
    switch (event.type) {
      case "facts":
        return { state: reasoningStateOf(event.facts) };
      case "toggle":
        return { state: reasoningStateOf({ running: runtime === "streaming", open: open !== "expanded" }) };
      case "open":
        return { state: reasoningStateOf({ running: runtime === "streaming", open: event.open }) };
      case "running":
        return { state: reasoningStateOf({ running: event.running, open: open === "expanded" }) };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
