// SettingsModelsMachine — the 模型接入 page's UI states (issue #717).
// Pure: `import type` only. Facts carry the store's real signals; actions are
// the editor's intents (`edit/open`, `draft/change`, `save/start`, ...).
//
// States:
//   loading           first document/registry read in flight
//   permission        model.read not held
//   error             load or save transport failure
//   empty             document loaded with zero providers
//   saved             configured document in force (steady state)
//   provider-editing  provider editor open, no unsaved change yet
//   dirty             a draft change is pending
//   saving            a save is in flight
//   validation-error  server rejected the last save (field issues / conflict)
//
// The page's state is derived from `ModelsFacts` (the store/domain facts); the
// fixture seam lives in `./fixtures.ts`, so there is no second rule for a look.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type ModelsState =
  | "loading"
  | "empty"
  | "error"
  | "permission"
  | "provider-editing"
  | "dirty"
  | "saving"
  | "saved"
  | "validation-error";

export interface ModelsFacts {
  readonly denied: boolean;
  readonly loaded: boolean;
  readonly loading: boolean;
  readonly loadError: boolean;
  readonly providerCount: number;
  readonly dialogOpen: boolean;
  readonly dirty: boolean;
  readonly saving: boolean;
  readonly validationError: boolean;
  readonly saveError: boolean;
}

export type ModelsEvent =
  | { readonly type: "facts"; readonly facts: ModelsFacts }
  | { readonly type: "permission/deny" }
  | { readonly type: "permission/allow" }
  | { readonly type: "load/start" }
  | { readonly type: "load/empty" }
  | { readonly type: "load/ready" }
  | { readonly type: "load/error" }
  | { readonly type: "edit/open" }
  | { readonly type: "edit/close" }
  | { readonly type: "draft/change" }
  | { readonly type: "save/start" }
  | { readonly type: "save/succeeded" }
  | { readonly type: "save/rejected" }
  | { readonly type: "save/failed" }
  | { readonly type: "retry" };

export type ModelsEffect =
  | "reload-panel"
  | "open-editor"
  | "close-editor"
  | "save-document"
  | "dismiss-saved";

/** Derive the models page's UI state from its facts. Precedence is explicit:
 * permission > save error > load state > editor states > save state > empty. */
export function resolveModelsState(facts: ModelsFacts): ModelsState {
  if (facts.denied) return "permission";
  if (facts.saveError && !facts.saving) return "error";
  if (!facts.loaded) return facts.loadError ? "error" : "loading";
  if (facts.saving) return "saving";
  if (facts.validationError) return "validation-error";
  if (facts.dirty) return "dirty";
  if (facts.dialogOpen) return "provider-editing";
  return facts.providerCount === 0 ? "empty" : "saved";
}

const accepted = (state: ModelsState, effects?: readonly WeightEffect<ModelsEffect>[]): WeightStep<ModelsState> =>
  effects ? { state, effects } : { state };
const rejected = (state: ModelsState, error: string): WeightStep<ModelsState> => ({ state, error });

export const machine: WeightMachine<ModelsState, ModelsEvent> = {
  id: "settings.models",
  initial: "loading",
  states: [
    "loading",
    "empty",
    "error",
    "permission",
    "provider-editing",
    "dirty",
    "saving",
    "saved",
    "validation-error",
  ],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(resolveModelsState(event.facts));
      case "permission/deny":
        return accepted("permission");
      case "permission/allow":
        if (state !== "permission") return rejected(state, "not-denied");
        return accepted("loading", [{ type: "reload-panel" }]);
      case "load/start":
        return accepted("loading");
      case "load/empty":
        if (state !== "loading") return rejected(state, "not-loading");
        return accepted("empty");
      case "load/ready":
        if (state !== "loading") return rejected(state, "not-loading");
        return accepted("saved");
      case "load/error":
        if (state !== "loading") return rejected(state, "not-loading");
        return accepted("error");
      case "edit/open":
        if (state === "saved" || state === "empty") return accepted("provider-editing", [{ type: "open-editor" }]);
        if (state === "loading") return rejected(state, "not-ready");
        if (state === "permission") return rejected(state, "permission-denied");
        if (state === "provider-editing" || state === "dirty" || state === "validation-error") {
          return rejected(state, "editor-open");
        }
        if (state === "saving") return rejected(state, "busy");
        return rejected(state, "not-ready");
      case "edit/close":
        if (state === "provider-editing" || state === "dirty" || state === "validation-error") {
          return accepted("saved", [{ type: "close-editor" }]);
        }
        if (state === "saving") return rejected(state, "busy");
        return rejected(state, "not-editing");
      case "draft/change":
        if (state === "saving") return rejected(state, "busy");
        if (state === "loading" || state === "error" || state === "permission") return rejected(state, "not-ready");
        return accepted("dirty");
      case "save/start":
        if (state === "saving") return rejected(state, "busy");
        if (state === "dirty" || state === "validation-error" || state === "provider-editing") {
          return accepted("saving", [{ type: "save-document" }]);
        }
        if (state === "saved" || state === "empty") return rejected(state, "no-changes");
        return rejected(state, "not-ready");
      case "save/succeeded":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("saved", [{ type: "dismiss-saved" }]);
      case "save/rejected":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("validation-error");
      case "save/failed":
        if (state !== "saving") return rejected(state, "not-saving");
        return accepted("error");
      case "retry":
        if (state !== "error") return rejected(state, "not-error");
        return accepted("loading", [{ type: "reload-panel" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
