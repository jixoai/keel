// Settings provider-import file intake machine (issue #717 cleanup).
// Pure module (`import type` only): picking/reading/dropping a JSON file has
// idle/reading/loaded/error faces; the picked file's name and failure sentence
// are payload gated by the state.
import type { WeightMachine, WeightStep } from "../types";

export const PROVIDER_IMPORT_FILE_STATES = ["idle", "reading", "loaded", "error"] as const;
export type ProviderImportFileState = (typeof PROVIDER_IMPORT_FILE_STATES)[number];

export type ProviderImportFileEvent =
  | { readonly type: "start" }
  | { readonly type: "loaded" }
  | { readonly type: "fail" }
  | { readonly type: "reject" }
  | { readonly type: "cancel"; readonly hasFile: boolean }
  | { readonly type: "clear-error"; readonly hasFile: boolean }
  | { readonly type: "reset" };

const accepted = (state: ProviderImportFileState): WeightStep<ProviderImportFileState> => ({ state });
const rejected = (state: ProviderImportFileState, error: string): WeightStep<ProviderImportFileState> => ({ state, error });

export const machine: WeightMachine<ProviderImportFileState, ProviderImportFileEvent> = {
  id: "settings.provider-import-file",
  initial: "idle",
  states: PROVIDER_IMPORT_FILE_STATES,
  transition(state, event): WeightStep<ProviderImportFileState> {
    switch (event.type) {
      case "start":
        if (state === "reading") return rejected(state, "busy");
        return accepted("reading");
      case "loaded":
        if (state !== "reading" && state !== "error") return rejected(state, "not-reading");
        return accepted("loaded");
      case "fail":
        if (state !== "reading") return rejected(state, "not-reading");
        return accepted("error");
      case "reject":
        if (state === "reading") return rejected(state, "busy");
        return accepted("error");
      case "cancel":
        if (state !== "reading") return rejected(state, "not-reading");
        return accepted(event.hasFile ? "loaded" : "idle");
      case "clear-error":
        if (state !== "error") return rejected(state, "not-error");
        return accepted(event.hasFile ? "loaded" : "idle");
      case "reset":
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
