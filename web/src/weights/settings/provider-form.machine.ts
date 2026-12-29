// SettingsProviderFormMachine — the provider editor dialog's own states
// (issue #717). Pure: `import type` only.
//
// States: closed → editing → validation-error / saving → closed on success
// or error; delete-confirm is the destructive confirmation over an open editor.
// A successful save closes the dialog (the production editor's closeProviderAdd
// path), so there is no separate saved state.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type ProviderFormState =
  | "closed"
  | "editing"
  | "validation-error"
  | "saving"
  | "error"
  | "delete-confirm";

export type ProviderFormEvent =
  | { readonly type: "open"; readonly providerId?: string }
  | { readonly type: "close" }
  | { readonly type: "field/change" }
  | { readonly type: "validate/ok" }
  | { readonly type: "validate/failed" }
  | { readonly type: "save/start" }
  | { readonly type: "save/succeeded" }
  | { readonly type: "save/rejected" }
  | { readonly type: "save/failed" }
  | { readonly type: "delete/request" }
  | { readonly type: "delete/cancel" }
  | { readonly type: "delete/confirm" }
  | { readonly type: "reset" };

export type ProviderFormEffect =
  | "open-form"
  | "close-form"
  | "save-provider"
  | "delete-provider"
  | "clear-draft";

const accepted = (state: ProviderFormState, effects?: readonly WeightEffect<ProviderFormEffect>[]): WeightStep<ProviderFormState> =>
  effects ? { state, effects } : { state };
const rejected = (state: ProviderFormState, error: string): WeightStep<ProviderFormState> => ({ state, error });


export interface ProviderFormFacts {
  readonly open: boolean;
  readonly saving: boolean;
  readonly editingError: boolean;
  readonly saveError: boolean;
  readonly confirmingDelete: boolean;
}

/** Derive the editor's UI state from its facts; used by the Weight component
 * and preview fixtures (the state machine owns the transition rules). */
export function resolveProviderFormState(facts: ProviderFormFacts): ProviderFormState {
  if (facts.confirmingDelete) return "delete-confirm";
  if (facts.saving) return "saving";
  if (facts.saveError) return "error";
  if (facts.open) return facts.editingError ? "validation-error" : "editing";
  return "closed";
}

export const machine: WeightMachine<ProviderFormState, ProviderFormEvent> = {
  id: "settings.provider-form",
  initial: "closed",
  states: ["closed", "editing", "validation-error", "saving", "error", "delete-confirm"],
  transition(state, event) {
    switch (event.type) {
      case "open":
        if (state === "saving") return rejected(state, "busy");
        if (state === "editing" || state === "validation-error" || state === "error") {
          return rejected(state, "already-open");
        }
        return accepted("editing", [{ type: "open-form", ...(event.providerId ? { detail: event.providerId } : {}) }]);
      case "close":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "saving") return rejected(state, "busy");
        return accepted("closed", [{ type: "close-form" }]);
      case "field/change":
        if (state === "closed") return rejected(state, "closed");
        if (state === "saving") return rejected(state, "busy");
        return accepted("editing");
      case "validate/ok":
        if (state !== "validation-error") return rejected(state, "not-invalid");
        return accepted("editing");
      case "validate/failed":
        if (state !== "editing") return rejected(state, "not-editing");
        return accepted("validation-error");
      case "save/start":
        if (state === "closed") return rejected(state, "closed");
        if (state === "saving") return rejected(state, "busy");
        if (state === "editing" || state === "error") return accepted("saving", [{ type: "save-provider" }]);
        if (state === "validation-error") return rejected(state, "invalid");
        return rejected(state, "not-editing");
      case "save/succeeded":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("closed", [{ type: "close-form" }, { type: "clear-draft" }]);
      case "save/rejected":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("validation-error");
      case "save/failed":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("error");
      case "delete/request":
        if (state === "editing") return accepted("delete-confirm");
        if (state === "delete-confirm") return rejected(state, "already-confirming");
        if (state === "saving") return rejected(state, "busy");
        return rejected(state, "not-editing");
      case "delete/cancel":
        if (state !== "delete-confirm") return rejected(state, "not-confirming");
        return accepted("editing");
      case "delete/confirm":
        if (state !== "delete-confirm") return rejected(state, "not-confirming");
        return accepted("closed", [{ type: "delete-provider" }]);
      case "reset":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "saving") return rejected(state, "busy");
        return accepted("closed", [{ type: "clear-draft" }, { type: "close-form" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
