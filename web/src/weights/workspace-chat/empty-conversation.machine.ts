// Pure state machine for the EmptyConversation Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type EmptyConversationState = 'greeting' | 'prefilled' | 'no-suggestions';

export type EmptyConversationEvent = { readonly type: "facts"; readonly suggestions: boolean, readonly prefilled: boolean } | { readonly type: "pick"; readonly text: string } | { readonly type: "reset" };

export const machine: WeightMachine<EmptyConversationState, EmptyConversationEvent> = {
  id: "workspace-chat.empty-conversation",
  initial: "greeting",
  states: ['greeting', 'prefilled', 'no-suggestions'],
  transition(state, event) {
    if (event.type === "pick") return { state: "prefilled", effects: [{ type: "prefill-composer", detail: "suggestion" }] };
    if (event.type === "reset") return { state: "greeting" };
    if (event.type === "facts") {
      if (event.prefilled) return { state: "prefilled" };
      return { state: event.suggestions ? "greeting" : "no-suggestions" };
    }
    return { state, error: "unknown-event" };
  },
};
