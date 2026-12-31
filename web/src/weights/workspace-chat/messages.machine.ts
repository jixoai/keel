// Pure state machine for the Messages Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type MessagesState = "empty" | "loading-older" | "loading-newer" | "streaming" | "ready";

export interface MessagesFacts {
  readonly rowCount: number;
  readonly loadingOlder: boolean;
  readonly loadingNewer: boolean;
  readonly streaming: boolean;
}

export type MessagesEvent =
  | { readonly type: "facts"; readonly facts: MessagesFacts }
  | { readonly type: "sentinel"; readonly headVisible: boolean; readonly tailVisible: boolean; readonly hasOlder: boolean; readonly hasNewer: boolean };

export type MessagesEffectType = "load-head" | "load-tail";

export function messagesStateOf(facts: MessagesFacts): MessagesState {
  if (facts.rowCount === 0) return "empty";
  if (facts.loadingOlder) return "loading-older";
  if (facts.loadingNewer) return "loading-newer";
  if (facts.streaming) return "streaming";
  return "ready";
}

/** The header detail for a turn ordinal: only a positive session ordinal
 * renders as `#N`; non-session turns omit the detail. */
export function ordinalDetail(ordinal: number): string | undefined {
  return ordinal > 0 ? `#${ordinal}` : undefined;
}

/** What a work segment's fold header hints at when the fold is CLOSED.
 *
 * The last segment's answer renders outside the fold (it is never hidden), so
 * its closed header must not preview that same text — the caption repeated the
 * first line of the paragraph rendered right below it (Owner #759 screenshot:
 * the tool card caption and the message body showed the same sentence). Its
 * hint is the evidence instead (thinking, then the tool count). An earlier
 * segment keeps the answer preview because its text lives inside the fold.
 */
export function segmentHintKind(facts: {
  readonly open: boolean;
  readonly isLast: boolean;
  readonly hasText: boolean;
  readonly hasThinking: boolean;
  readonly toolCount: number;
}): "none" | "text" | "thinking" | "tools" {
  if (facts.open) return "none";
  if (!facts.isLast && facts.hasText) return "text";
  if (facts.hasThinking) return "thinking";
  if (facts.toolCount > 0) return "tools";
  if (facts.hasText) return "text";
  return "none";
}

export const machine: WeightMachine<MessagesState, MessagesEvent> = {
  id: "workspace-chat.messages",
  initial: "empty",
  states: ["empty", "loading-older", "loading-newer", "streaming", "ready"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: messagesStateOf(event.facts) };
      case "sentinel":
        if (event.hasOlder && event.headVisible) return { state, effects: [{ type: "load-head" }] };
        if (event.hasNewer && event.tailVisible) return { state, effects: [{ type: "load-tail" }] };
        return { state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};

export type { WeightEffect };
