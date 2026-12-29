// Pure state machine for the EmptyConversation Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type EmptyConversationState = "greeting" | "prefilled" | "no-suggestions";

export interface EmptyConversationFacts {
  readonly suggestions: boolean;
  readonly prefilled: boolean;
}

export type EmptyConversationEvent =
  | { readonly type: "facts"; readonly facts: EmptyConversationFacts }
  | { readonly type: "pick"; readonly text: string }
  | { readonly type: "reset" };

export function emptyConversationStateOf(facts: EmptyConversationFacts): EmptyConversationState {
  if (facts.prefilled) return "prefilled";
  return facts.suggestions ? "greeting" : "no-suggestions";
}

export const machine: WeightMachine<EmptyConversationState, EmptyConversationEvent> = {
  id: "workspace-chat.empty-conversation",
  initial: "greeting",
  states: ["greeting", "prefilled", "no-suggestions"],
  transition(state, event) {
    switch (event.type) {
      case "pick":
        return { state: "prefilled", effects: [{ type: "prefill-composer", detail: event.text }] };
      case "reset":
        return { state: "greeting" };
      case "facts":
        return { state: emptyConversationStateOf(event.facts) };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
