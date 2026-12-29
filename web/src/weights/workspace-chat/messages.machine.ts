// Pure state machine for the Messages Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type MessagesState = 'empty' | 'loading-older' | 'loading-newer' | 'streaming' | 'ready';

export type MessagesEffect = "load-head" | "load-tail";

export type MessagesEvent = { readonly type: "facts"; readonly rowCount: number, readonly loadingOlder: boolean, readonly loadingNewer: boolean, readonly streaming: boolean } | { readonly type: "sentinel"; readonly headVisible: boolean; readonly tailVisible: boolean; readonly hasOlder: boolean; readonly hasNewer: boolean };

export const machine: WeightMachine<MessagesState, MessagesEvent> = {
  id: "workspace-chat.messages",
  initial: "empty",
  states: ['empty', 'loading-older', 'loading-newer', 'streaming', 'ready'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (event.rowCount === 0) return { state: "empty" };
        if (event.loadingOlder) return { state: "loading-older" };
        if (event.loadingNewer) return { state: "loading-newer" };
        if (event.streaming) return { state: "streaming" };
        return { state: "ready" };
      case "sentinel":
        if (event.hasOlder && event.headVisible) return { state, effects: [{ type: "load-head" }] };
        if (event.hasNewer && event.tailVisible) return { state, effects: [{ type: "load-tail" }] };
        return { state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
