// Pure state machine for the QueuePreview Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type QueuePreviewState = 'hidden' | 'queued' | 'frozen';

export type QueuePreviewEvent = { readonly type: "facts"; readonly hasQueued: boolean, readonly hasFrozen: boolean };

export const machine: WeightMachine<QueuePreviewState, QueuePreviewEvent> = {
  id: "workspace-chat.queue-preview",
  initial: "hidden",
  states: ['hidden', 'queued', 'frozen'],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    if (!event.hasQueued) return { state: "hidden" };
    return { state: event.hasFrozen ? "frozen" : "queued" };
  },
};
