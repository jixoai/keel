// Pure state machine for the ComposerCommands (command menu) Keel-Weight
// (issue #717). `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ComposerCommandsState = "loading" | "error" | "empty" | "nomatch" | "ready";

export interface ComposerCommandsFacts {
  readonly loading: boolean;
  readonly error: string | null;
  readonly hasCatalog: boolean;
  readonly catalogCount: number;
  readonly matchCount: number;
}

export type ComposerCommandsEvent =
  | { readonly type: "facts"; readonly facts: ComposerCommandsFacts }
  | { readonly type: "pick"; readonly name: string; readonly available: boolean; readonly busy: boolean }
  | { readonly type: "retry" };

export type ComposerCommandsEffectType = "pick" | "retry";

export function commandMenuStateOf(facts: ComposerCommandsFacts): ComposerCommandsState {
  if (facts.error) return "error";
  if (facts.loading && !facts.hasCatalog) return "loading";
  if (facts.hasCatalog && facts.catalogCount === 0) return facts.loading ? "ready" : "empty";
  if (facts.hasCatalog && facts.matchCount === 0) return facts.loading ? "ready" : "nomatch";
  if (facts.hasCatalog) return "ready";
  return "empty";
}

export const machine: WeightMachine<ComposerCommandsState, ComposerCommandsEvent> = {
  id: "workspace-chat.composer-commands",
  initial: "empty",
  states: ["loading", "error", "empty", "nomatch", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: commandMenuStateOf(event.facts) };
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
