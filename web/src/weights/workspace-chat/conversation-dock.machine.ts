// Pure state machine for the ConversationDock Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ConversationDockState = "frozen" | "composer" | "banners" | "hidden";

export interface ConversationDockFacts {
  readonly frozen: boolean;
  readonly composerShown: boolean;
  readonly bannersVisible: boolean;
}

export type ConversationDockEvent = { readonly type: "facts"; readonly facts: ConversationDockFacts };

export function conversationDockStateOf(facts: ConversationDockFacts): ConversationDockState {
  if (facts.frozen) return "frozen";
  if (facts.composerShown) return "composer";
  if (facts.bannersVisible) return "banners";
  return "hidden";
}

export const machine: WeightMachine<ConversationDockState, ConversationDockEvent> = {
  id: "workspace-chat.conversation-dock",
  initial: "hidden",
  states: ["frozen", "composer", "banners", "hidden"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: conversationDockStateOf(event.facts) };
  },
};
