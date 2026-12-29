// Pure state machine for the CommandForm Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightEffect, WeightMachine } from "../types";

export type CommandFormEffect = "execute" | "cancel";

export type CommandFormState = 'closed' | 'editing' | 'invalid' | 'executing' | 'error';

export type CommandFormEvent = { readonly type: "facts"; readonly open: boolean, readonly fieldErrors: number, readonly error: string, readonly executing: boolean } | { readonly type: "execute" } | { readonly type: "cancel" };

export const machine: WeightMachine<CommandFormState, CommandFormEvent> = {
  id: "workspace-chat.command-form",
  initial: "closed",
  states: ['closed', 'editing', 'invalid', 'executing', 'error'],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        if (!event.open) return { state: "closed" };
        if (event.executing) return { state: "executing" };
        if (event.error) return { state: "error" };
        if (event.fieldErrors > 0) return { state: "invalid" };
        return { state: "editing" };
      case "execute":
        if (state === "closed" || state === "executing") return { state, error: "not-editing" };
        return { state, effects: [{ type: "execute" }] };
      case "cancel":
        if (state === "closed" || state === "executing") return { state, error: "not-editing" };
        return { state, effects: [{ type: "cancel" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
