// Pure state machine for the ComposerCompletion ($ menu) Keel-Weight
// (issue #717). `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type ComposerCompletionState = "closed" | "loading" | "empty" | "error" | "ready";

export interface ComposerCompletionFacts {
  readonly active: boolean;
  readonly current: boolean;
  readonly loading: boolean;
  readonly error: string | null;
  readonly total: number;
}

export type ComposerCompletionEvent =
  | { readonly type: "facts"; readonly facts: ComposerCompletionFacts }
  | { readonly type: "pick"; readonly insert: string };

export type ComposerCompletionEffectType = "pick";

export function completionStateOf(facts: ComposerCompletionFacts): ComposerCompletionState {
  if (!facts.active) return "closed";
  if (facts.error) return "error";
  if (facts.loading && facts.total === 0) return "loading";
  if (!facts.current) return "closed";
  if (facts.total > 0) return "ready";
  return "empty";
}

export const machine: WeightMachine<ComposerCompletionState, ComposerCompletionEvent> = {
  id: "workspace-chat.composer-completion",
  initial: "closed",
  states: ["closed", "loading", "empty", "error", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: completionStateOf(event.facts) };
      case "pick":
        return { state, effects: [{ type: "pick", detail: event.insert }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
