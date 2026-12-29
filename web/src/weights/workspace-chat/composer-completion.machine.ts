// Pure state machine for the ComposerCompletion Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ComposerCompletionEffect = "pick";

export type ComposerCompletionState = 'closed' | 'loading' | 'empty' | 'error' | 'ready';

export type ComposerCompletionEvent = { readonly type: "facts"; readonly active: boolean, readonly current: boolean, readonly loading: boolean, readonly error: string | null, readonly total: number } | { readonly type: "pick"; readonly insert: string };

export const machine: WeightMachine<ComposerCompletionState, ComposerCompletionEvent> = {
  id: "workspace-chat.composer-completion",
  initial: "closed",
  states: ['closed', 'loading', 'empty', 'error', 'ready'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (!event.active) return { state: "closed" };
        if (event.error) return { state: "error" };
        if (event.loading && event.total === 0) return { state: "loading" };
        if (!event.current) return { state: "closed" };
        if (event.total > 0) return { state: "ready" };
        return { state: "empty" };
      case "pick":
        return { state, effects: [{ type: "pick", detail: event.insert }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
