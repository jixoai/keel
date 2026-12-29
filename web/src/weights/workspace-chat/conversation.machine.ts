// Pure state machine for the Conversation Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ConversationState = "loading" | "empty" | "ready";

export type ConversationEvent =
  | { readonly type: "facts"; readonly activeSession: boolean; readonly snapshotLoaded: boolean; readonly rowCount: number }
  | { readonly type: "jump-end" }
  | { readonly type: "scroll-start" }
  | { readonly type: "page"; readonly direction: -1 | 1 }
  | { readonly type: "sentinel"; readonly headVisible: boolean; readonly tailVisible: boolean; readonly hasOlder: boolean; readonly hasNewer: boolean }
  | { readonly type: "focus"; readonly focused: boolean };

export type ConversationEffect = "scroll-end" | "scroll-top" | "page-back" | "page-forward" | "load-head" | "load-tail" | "focus-transcript";

export const machine: WeightMachine<ConversationState, ConversationEvent> = {
  id: "workspace-chat.conversation",
  initial: "empty",
  states: ["loading", "empty", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (!event.activeSession) return { state: "empty" };
        if (!event.snapshotLoaded) return { state: "loading" };
        return { state: event.rowCount === 0 ? "empty" : "ready" };
      case "jump-end":
        return { state, effects: [{ type: "scroll-end" }] };
      case "scroll-start":
        return { state, effects: [{ type: "scroll-top" }] };
      case "page":
        return { state, effects: [{ type: event.direction < 0 ? "page-back" : "page-forward" }] };
      case "sentinel":
        if (event.hasOlder && event.headVisible) return { state, effects: [{ type: "load-head" }] };
        if (event.hasNewer && event.tailVisible) return { state, effects: [{ type: "load-tail" }] };
        return { state };
      case "focus":
        return event.focused ? { state, effects: [{ type: "focus-transcript" }] } : { state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
