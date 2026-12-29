// Pure state machine for the QueuePreview Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { QueueItemView } from "../../data/contract";
import type { WeightMachine } from "../types";

export type QueuePreviewState = "hidden" | "queued" | "frozen";

export interface QueuePreviewFacts { readonly items: readonly QueueItemView[]; }

export type QueuePreviewEvent = { readonly type: "facts"; readonly facts: QueuePreviewFacts };

export function queueStateOf(facts: QueuePreviewFacts): QueuePreviewState {
  const items = facts.items.filter((item) => item.delivery !== "guide");
  if (items.length === 0) return "hidden";
  return items.some((item) => item.frozen === true) ? "frozen" : "queued";
}

export const machine: WeightMachine<QueuePreviewState, QueuePreviewEvent> = {
  id: "workspace-chat.queue-preview",
  initial: "hidden",
  states: ["hidden", "queued", "frozen"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: queueStateOf(event.facts) };
  },
};
