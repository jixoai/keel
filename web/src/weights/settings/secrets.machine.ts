// SecretsMachine — the 密钥 section's states (issue #717). Pure: `import type`
// only. Covers the read face (`loading/empty/error/unavailable`) and the write
// face (`editing/saving/save-error/delete-confirm`).
//
// States:
//   loading          first read in flight
//   unavailable      the deployment has no secret box (KEEL_SECRET_KEY unset)
//   error            the read failed (retry offered)
//   empty            read landed with zero secrets
//   listing          secrets present
//   editing          the reader typed a name/value (form dirty)
//   saving           a write is in flight
//   save-error       a write/delete failed
//   delete-confirm   a secret's delete question is open
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type SecretsState =
  | "loading"
  | "unavailable"
  | "error"
  | "empty"
  | "listing"
  | "editing"
  | "saving"
  | "save-error"
  | "delete-confirm";

export interface SecretsFacts {
  readonly available: boolean;
  readonly loading: boolean;
  readonly error: boolean;
  readonly count: number;
  readonly busy: boolean;
  readonly actionError: boolean;
  readonly confirming: boolean;
  readonly dirty: boolean;
}

export type SecretsEvent =
  | { readonly type: "facts"; readonly facts: SecretsFacts }
  | { readonly type: "load" }
  | { readonly type: "draft/change" }
  | { readonly type: "draft/clear" }
  | { readonly type: "submit" }
  | { readonly type: "save/succeeded" }
  | { readonly type: "save/failed" }
  | { readonly type: "delete/request"; readonly name?: string }
  | { readonly type: "delete/cancel" }
  | { readonly type: "delete/confirm" }
  | { readonly type: "retry" };

export type SecretsEffect =
  | "load-secrets"
  | "save-secret"
  | "delete-secret"
  | "clear-draft"
  | "remember-delete"
  | "forget-delete";

const accepted = (state: SecretsState, effects?: readonly WeightEffect<SecretsEffect>[]): WeightStep<SecretsState> =>
  effects ? { state, effects } : { state };
const rejected = (state: SecretsState, error: string): WeightStep<SecretsState> => ({ state, error });

/** Derive the secrets state from the store's read/write facts. */
export function resolveSecretsState(facts: SecretsFacts): SecretsState {
  if (!facts.available) return "unavailable";
  if (facts.busy) return "saving";
  if (facts.actionError) return "save-error";
  if (facts.error) return "error";
  if (facts.loading) return "loading";
  if (facts.confirming) return "delete-confirm";
  if (facts.dirty) return "editing";
  return facts.count === 0 ? "empty" : "listing";
}

export const machine: WeightMachine<SecretsState, SecretsEvent> = {
  id: "settings.secrets",
  initial: "loading",
  states: [
    "loading",
    "unavailable",
    "error",
    "empty",
    "listing",
    "editing",
    "saving",
    "save-error",
    "delete-confirm",
  ],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        // An open delete question is this machine's own state; a facts sync
        // (a store change or form-draft tick) must not close it.
        if (state === "delete-confirm" && !event.facts.confirming) return accepted(state);
        return accepted(resolveSecretsState(event.facts));
      case "load":
        return accepted(state, [{ type: "load-secrets" }]);
      case "draft/change":
        if (state === "unavailable") return rejected(state, "unavailable");
        if (state === "saving") return rejected(state, "busy");
        if (state === "loading" || state === "error") return rejected(state, "not-ready");
        return accepted("editing");
      case "draft/clear":
        if (state === "unavailable") return rejected(state, "unavailable");
        return accepted(state, [{ type: "clear-draft" }]);
      case "submit":
        if (state === "unavailable") return rejected(state, "unavailable");
        if (state === "saving") return rejected(state, "busy");
        if (state !== "editing" && state !== "save-error") return rejected(state, "not-editing");
        return accepted("saving", [{ type: "save-secret" }]);
      case "save/succeeded":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("listing", [{ type: "clear-draft" }]);
      case "save/failed":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("save-error");
      case "delete/request":
        if (state === "saving") return rejected(state, "busy");
        if (state === "unavailable") return rejected(state, "unavailable");
        if (state !== "listing" && state !== "editing") return rejected(state, "not-listing");
        return accepted("delete-confirm", [{ type: "remember-delete", ...(event.name !== undefined ? { detail: event.name } : {}) }]);
      case "delete/cancel":
        if (state !== "delete-confirm") return rejected(state, "not-confirming");
        return accepted("listing", [{ type: "forget-delete" }]);
      case "delete/confirm":
        if (state !== "delete-confirm") return rejected(state, "not-confirming");
        return accepted("saving", [{ type: "delete-secret" }, { type: "forget-delete" }]);
      case "retry":
        if (state !== "error") return rejected(state, "not-error");
        return accepted("loading", [{ type: "load-secrets" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
