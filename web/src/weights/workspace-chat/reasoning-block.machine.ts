// Pure state machine for the ReasoningBlock Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ReasoningBlockState = 'streaming-collapsed' | 'streaming-expanded' | 'settled-collapsed' | 'settled-expanded';

export type ReasoningBlockEvent = { readonly type: "facts"; readonly running: boolean, readonly open: boolean } | { readonly type: "toggle" } | { readonly type: "open"; readonly open: boolean } | { readonly type: "running"; readonly running: boolean };

export const machine: WeightMachine<ReasoningBlockState, ReasoningBlockEvent> = {
  id: "workspace-chat.reasoning-block",
  initial: "settled-collapsed",
  states: ['streaming-collapsed', 'streaming-expanded', 'settled-collapsed', 'settled-expanded'],
  transition(state, event) {
    if (event.type === "facts") return { state: event.running ? (event.open ? "streaming-expanded" : "streaming-collapsed") : event.open ? "settled-expanded" : "settled-collapsed" };
    if (event.type === "toggle") {
      const [runtime, open] = state.split("-") as ["streaming" | "settled", "collapsed" | "expanded"];
      const nextOpen = open !== "expanded";
      return { state: runtime === "streaming" ? (nextOpen ? "streaming-expanded" : "streaming-collapsed") : nextOpen ? "settled-expanded" : "settled-collapsed" };
    }
    if (event.type === "open") {
      const runtime = state.startsWith("streaming") ? "streaming" : "settled";
      return { state: event.open ? (runtime === "streaming" ? "streaming-expanded" : "settled-expanded") : runtime === "streaming" ? "streaming-collapsed" : "settled-collapsed" };
    }
    if (event.type === "running") {
      const open = state.endsWith("expanded");
      return { state: event.running ? (open ? "streaming-expanded" : "streaming-collapsed") : open ? "settled-expanded" : "settled-collapsed" };
    }
    return { state, error: "unknown-event" };
  },
};
