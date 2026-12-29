// Pure state machine for the CommandForm Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type CommandFormState = "closed" | "editing" | "invalid" | "executing" | "error";

export interface CommandFormFacts {
  readonly open: boolean;
  readonly fieldErrors: number;
  readonly error: string;
  readonly executing: boolean;
}

export type CommandFormEvent =
  | { readonly type: "facts"; readonly facts: CommandFormFacts }
  | { readonly type: "execute" }
  | { readonly type: "cancel" };

export type CommandFormEffectType = "execute" | "cancel";

export function commandFormStateOf(facts: CommandFormFacts): CommandFormState {
  if (!facts.open) return "closed";
  if (facts.executing) return "executing";
  if (facts.error) return "error";
  if (facts.fieldErrors > 0) return "invalid";
  return "editing";
}

export const machine: WeightMachine<CommandFormState, CommandFormEvent> = {
  id: "workspace-chat.command-form",
  initial: "closed",
  states: ["closed", "editing", "invalid", "executing", "error"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: commandFormStateOf(event.facts) };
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
