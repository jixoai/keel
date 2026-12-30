// Books form-dialog machine (issue #717 cleanup): closed → open → busy →
// done / error lifecycle for form dialogs (create account, reset password,
// create bot, add group, create/copy group, add member). Pure: `import type`
// only. Drafts, result payloads and error messages are controller inputs;
// the visible open/busy/error/done faces are these states.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const FORM_DIALOG_STATES = ["closed", "open", "busy", "error", "done"] as const;
export type FormDialogState = (typeof FORM_DIALOG_STATES)[number];

export interface FormDialogFacts {
  readonly open: boolean;
  readonly busy: boolean;
  readonly error: boolean;
  readonly done: boolean;
}

export function formDialogStateOf(facts: FormDialogFacts): FormDialogState {
  if (!facts.open) return "closed";
  if (facts.busy) return "busy";
  if (facts.error) return "error";
  if (facts.done) return "done";
  return "open";
}

export type FormDialogEvent =
  | { readonly type: "facts"; readonly facts: FormDialogFacts }
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "begin" }
  | { readonly type: "invalid"; readonly detail?: string }
  | { readonly type: "fail"; readonly detail?: string }
  | { readonly type: "succeed"; readonly detail?: string }
  | { readonly type: "reset" };

export type FormDialogEffect = "open-dialog" | "close-dialog" | "run-action" | "clear-inputs";

const accepted = (state: FormDialogState, effects?: readonly WeightEffect<FormDialogEffect>[]): WeightStep<FormDialogState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: FormDialogState, error: string): WeightStep<FormDialogState> => ({ state, error });

export const machine: WeightMachine<FormDialogState, FormDialogEvent> = {
  id: "books.form-dialog",
  initial: "closed",
  states: FORM_DIALOG_STATES,
  transition(state, event): WeightStep<FormDialogState> {
    switch (event.type) {
      case "facts":
        return accepted(formDialogStateOf(event.facts));
      case "open":
        if (state !== "closed") return rejected(state, "already-open");
        return accepted("open", [{ type: "clear-inputs" }, { type: "open-dialog" }]);
      case "close":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "busy") return rejected(state, "busy");
        return accepted("closed", [{ type: "close-dialog" }, { type: "clear-inputs" }]);
      case "begin":
        if (state === "busy") return rejected(state, "busy");
        if (state !== "open" && state !== "error") return rejected(state, state === "closed" ? "closed" : "not-editable");
        return accepted("busy", [{ type: "run-action" }]);
      case "invalid":
        if (state === "closed") return rejected(state, "closed");
        if (state === "busy") return rejected(state, "busy");
        return accepted("error");
      case "fail":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("error");
      case "succeed":
        if (state !== "busy") return rejected(state, "not-busy");
        return accepted("done");
      case "reset":
        return accepted("closed", state === "closed" ? undefined : [{ type: "clear-inputs" }, { type: "close-dialog" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
