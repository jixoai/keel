// Pure state machine for the MessageResponse Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type MessageResponseState = "streaming" | "settled";

export interface MessageResponseFacts { readonly streaming: boolean; }

export type MessageResponseEvent = { readonly type: "facts"; readonly facts: MessageResponseFacts };

export function messageResponseStateOf(facts: MessageResponseFacts): MessageResponseState {
  return facts.streaming ? "streaming" : "settled";
}

export const machine: WeightMachine<MessageResponseState, MessageResponseEvent> = {
  id: "workspace-chat.message-markdown",
  initial: "settled",
  states: ["streaming", "settled"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: messageResponseStateOf(event.facts) };
  },
};
