// Pure state machine for the ConversationDock Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ConversationDockState = 'frozen' | 'composer' | 'banners' | 'hidden';

export type ConversationDockEvent = { readonly type: "facts"; readonly frozen: boolean, readonly composerShown: boolean, readonly bannersVisible: boolean };

export const machine: WeightMachine<ConversationDockState, ConversationDockEvent> = {
  id: "workspace-chat.conversation-dock",
  initial: "hidden",
  states: ['frozen', 'composer', 'banners', 'hidden'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    if (event.frozen) return { state: "frozen" };
    if (event.composerShown) return { state: "composer" };
    if (event.bannersVisible) return { state: "banners" };
    return { state: "hidden" };
  },
};
