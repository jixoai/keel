// The New Project sheet (#717, Keel-Weight): closed / open / submitting /
// error / icon-unavailable. Pure state machine; the store keeps the form
// values, the machine owns the sheet's visible phase and effects.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const PROJECT_CREATE_STATES = ["closed", "open", "submitting", "error", "icon-unavailable"] as const;
export type ProjectCreateState = (typeof PROJECT_CREATE_STATES)[number];

export interface ProjectCreateFacts {
  readonly open: boolean;
  readonly submitting: boolean;
  readonly error: boolean;
  readonly iconAvailable: boolean;
}

export function projectCreateStateOf(facts: ProjectCreateFacts): ProjectCreateState {
  if (!facts.open) return "closed";
  if (facts.submitting) return "submitting";
  if (facts.error) return "error";
  if (!facts.iconAvailable) return "icon-unavailable";
  return "open";
}

export type ProjectCreateEvent =
  | { readonly type: "facts"; readonly facts: ProjectCreateFacts }
  | { readonly type: "open"; readonly sourceSessionId: string | null; readonly sourceBotId: string | null }
  | { readonly type: "close" }
  | { readonly type: "submit" }
  | { readonly type: "submit-invalid"; readonly error: string }
  | { readonly type: "submit-failed"; readonly error: string }
  | { readonly type: "submit-success" };

export type ProjectCreateEffectType =
  | "open-sheet"
  | "close-sheet"
  | "reset-draft"
  | "set-error"
  | "begin-submit"
  | "end-submit";

const accepted = (state: ProjectCreateState, effects?: readonly WeightEffect<ProjectCreateEffectType>[]): WeightStep<ProjectCreateState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: ProjectCreateState, error: string): WeightStep<ProjectCreateState> => ({ state, error });

export const machine: WeightMachine<ProjectCreateState, ProjectCreateEvent> = {
  id: "workspace-nav.project-create",
  initial: "closed",
  states: PROJECT_CREATE_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(projectCreateStateOf(event.facts));
      case "open":
        if (state === "submitting") return rejected(state, "busy");
        return accepted("open", [
          { type: "reset-draft", detail: event.sourceBotId ?? "" },
          { type: "open-sheet", detail: event.sourceSessionId ?? "" },
        ]);
      case "close":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "submitting") return rejected(state, "busy");
        return accepted("closed", [{ type: "close-sheet" }, { type: "reset-draft", detail: "" }]);
      case "submit":
        if (state !== "open" && state !== "error") return rejected(state, state === "submitting" ? "busy" : "not-open");
        return accepted("submitting", [{ type: "begin-submit" }]);
      case "submit-invalid":
        if (state !== "submitting" && state !== "open") return rejected(state, "not-open");
        return accepted(event.error ? "error" : state, [
          { type: "end-submit" },
          ...(event.error ? [{ type: "set-error" as const, detail: event.error }] : []),
        ]);
      case "submit-failed":
        if (state !== "submitting") return rejected(state, "not-submitting");
        return accepted("error", [{ type: "end-submit" }, { type: "set-error", detail: event.error }]);
      case "submit-success":
        if (state !== "submitting") return rejected(state, "not-submitting");
        return accepted("closed", [{ type: "close-sheet" }, { type: "reset-draft", detail: "" }, { type: "end-submit" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
