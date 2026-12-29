// Pure state machine for the Conversation Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ConversationState = "loading" | "empty" | "ready";

export interface ConversationFacts {
  readonly activeSession: boolean;
  readonly snapshotLoaded: boolean;
  readonly rowCount: number;
}

export type ConversationEvent =
  | { readonly type: "facts"; readonly facts: ConversationFacts }
  | { readonly type: "jump-end" }
  | { readonly type: "scroll-start" }
  | { readonly type: "page"; readonly direction: -1 | 1 }
  | { readonly type: "sentinel"; readonly headVisible: boolean; readonly tailVisible: boolean; readonly hasOlder: boolean; readonly hasNewer: boolean }
  | { readonly type: "focus"; readonly focused: boolean };

export type ConversationEffectType = "scroll-end" | "scroll-top" | "page-back" | "page-forward" | "load-head" | "load-tail" | "focus-transcript";

export function conversationStateOf(facts: ConversationFacts): ConversationState {
  if (!facts.activeSession) return "empty";
  if (!facts.snapshotLoaded) return "loading";
  return facts.rowCount === 0 ? "empty" : "ready";
}

/** Pure sentinel decision (jixoai/keel#681, #687 P3): which direction should
 * load now and what the new visibility latch is. */
export function sentinelLoadDecision(
  visible: { head: boolean; tail: boolean },
  window: { hasOlder: boolean; hasNewer: boolean },
): { direction: "head" | "tail" | null; latch: { head: boolean; tail: boolean } } {
  const latch = {
    head: visible.head && window.hasOlder,
    tail: visible.tail && window.hasNewer,
  };
  return {
    direction: latch.head ? "head" : latch.tail ? "tail" : null,
    latch,
  };
}

/** Applies one sentinel visibility report: computes the latch and invokes the
 * loader for the decided direction (none when no page exists that way). */
export function applySentinelDecision(
  visible: { head: boolean; tail: boolean },
  window: { hasOlder: boolean; hasNewer: boolean },
  load: (direction: "head" | "tail") => void,
): { head: boolean; tail: boolean } {
  const decision = sentinelLoadDecision(visible, window);
  if (decision.direction !== null) load(decision.direction);
  return decision.latch;
}

export const machine: WeightMachine<ConversationState, ConversationEvent> = {
  id: "workspace-chat.conversation",
  initial: "empty",
  states: ["loading", "empty", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: conversationStateOf(event.facts) };
      case "jump-end":
        return { state, effects: [{ type: "scroll-end" }] };
      case "scroll-start":
        return { state, effects: [{ type: "scroll-top" }] };
      case "page":
        return { state, effects: [{ type: event.direction < 0 ? "page-back" : "page-forward" }] };
      case "sentinel": {
        const decision = sentinelLoadDecision(
          { head: event.headVisible, tail: event.tailVisible },
          { hasOlder: event.hasOlder, hasNewer: event.hasNewer },
        );
        if (decision.direction === "head") return { state, effects: [{ type: "load-head" }] };
        if (decision.direction === "tail") return { state, effects: [{ type: "load-tail" }] };
        return { state };
      }
      case "focus":
        return { state, effects: [{ type: "focus-transcript", detail: event.focused ? "true" : "false" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
