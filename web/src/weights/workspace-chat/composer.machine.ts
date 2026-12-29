// Pure state machine for the Composer Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type ComposerEffect = "set-mode" | "submit" | "stop";

export type ComposerState = 'disabled' | 'stopping' | 'sending' | 'busy-guide' | 'busy-queue' | 'idle-ready' | 'idle-empty';

export type ComposerEvent = { readonly type: "facts"; readonly enabled: boolean, readonly send: boolean, readonly readOnly: boolean, readonly busy: boolean, readonly stopping: boolean, readonly sending: boolean, readonly commandSubmitting: boolean, readonly hasContent: boolean, readonly guide: boolean, readonly mode: "queue" | "guide" } | { readonly type: "mode"; readonly mode: "queue" | "guide" } | { readonly type: "submit" } | { readonly type: "stop" };

export const machine: WeightMachine<ComposerState, ComposerEvent> = {
  id: "workspace-chat.composer",
  initial: "idle-empty",
  states: ['disabled', 'stopping', 'sending', 'busy-guide', 'busy-queue', 'idle-ready', 'idle-empty'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (!event.enabled || !event.send || event.readOnly) return { state: "disabled" };
        if (event.stopping) return { state: "stopping" };
        if (event.sending || event.commandSubmitting) return { state: "sending" };
        if (event.busy) return { state: event.guide && event.mode === "guide" ? "busy-guide" : "busy-queue" };
        return { state: event.hasContent ? "idle-ready" : "idle-empty" };
      case "mode":
        return { state, effects: [{ type: "set-mode", detail: event.mode }] };
      case "submit":
        if (state === "idle-ready" || state === "busy-queue" || state === "busy-guide") return { state, effects: [{ type: "submit" }] };
        return { state, error: "cannot-submit" };
      case "stop":
        if (state === "busy-queue" || state === "busy-guide" || state === "stopping") return { state, effects: [{ type: "stop" }] };
        return { state, error: "cannot-stop" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
