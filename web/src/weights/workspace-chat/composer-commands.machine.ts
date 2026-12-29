// Pure state machine for the ComposerCommands Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ComposerCommandsEffect = "pick" | "retry";

export type ComposerCommandsState = 'loading' | 'error' | 'empty' | 'nomatch' | 'ready';

export type ComposerCommandsEvent = { readonly type: "facts"; readonly loading: boolean, readonly error: string | null, readonly hasCatalog: boolean, readonly catalogCount: number, readonly matchCount: number } | { readonly type: "pick"; readonly name: string; readonly available: boolean; readonly busy: boolean } | { readonly type: "retry" };

export const machine: WeightMachine<ComposerCommandsState, ComposerCommandsEvent> = {
  id: "workspace-chat.composer-commands",
  initial: "empty",
  states: ['loading', 'error', 'empty', 'nomatch', 'ready'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (event.error) return { state: "error" };
        if (event.loading && !event.hasCatalog) return { state: "loading" };
        if (!event.hasCatalog) return { state: "empty" };
        if (event.catalogCount === 0) return { state: event.loading ? "ready" : "empty" };
        if (event.matchCount === 0) return { state: event.loading ? "ready" : "nomatch" };
        return { state: "ready" };
      case "pick":
        if (!event.available || event.busy) return { state, error: "unavailable" };
        return { state, effects: [{ type: "pick", detail: event.name }] };
      case "retry":
        return { state, effects: [{ type: "retry" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
