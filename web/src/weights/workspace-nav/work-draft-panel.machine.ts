// The draft conversation page (#530 / #371; #717 Keel-Weight): one Bot, no
// Session yet. The page's visible phase is this pure machine; the store keeps
// the per-Bot draft data and the create/send lifecycle.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const WORK_DRAFT_PANEL_STATES = [
  "closed",
  "open",
  "submitting",
  "error",
  "created-retry",
  "denied",
  "abandon-confirm",
] as const;
export type WorkDraftPanelState = (typeof WORK_DRAFT_PANEL_STATES)[number];

export type WorkDraftDenyReason = "archived" | "decision" | "permission";

export interface WorkDraftPanelFacts {
  readonly botId: string | null;
  readonly submitting: boolean;
  readonly error: boolean;
  readonly createdSessionId: string | null;
  readonly denyReason: WorkDraftDenyReason | null;
  readonly abandonOpen: boolean;
}

export function workDraftPanelStateOf(facts: WorkDraftPanelFacts): WorkDraftPanelState {
  if (facts.botId === null) return "closed";
  if (facts.abandonOpen) return "abandon-confirm";
  if (facts.submitting) return "submitting";
  if (facts.error) return facts.createdSessionId !== null ? "created-retry" : "error";
  if (facts.denyReason !== null) return "denied";
  return "open";
}

export type WorkDraftPanelEvent =
  | { readonly type: "facts"; readonly facts: WorkDraftPanelFacts }
  | { readonly type: "abandon-open" }
  | { readonly type: "abandon-cancel"; readonly resume?: WorkDraftPanelState }
  | { readonly type: "abandon-confirm" };

export type WorkDraftPanelEffectType = "open-abandon" | "close-abandon" | "abandon";

const accepted = (state: WorkDraftPanelState, effects?: readonly WeightEffect<WorkDraftPanelEffectType>[]): WeightStep<WorkDraftPanelState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: WorkDraftPanelState, error: string): WeightStep<WorkDraftPanelState> => ({ state, error });

export const machine: WeightMachine<WorkDraftPanelState, WorkDraftPanelEvent> = {
  id: "workspace-nav.work-draft-panel",
  initial: "closed",
  states: WORK_DRAFT_PANEL_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(workDraftPanelStateOf(event.facts));
      case "abandon-open":
        if (state === "closed") return rejected(state, "closed");
        if (state === "abandon-confirm") return rejected(state, "already-confirming");
        return accepted("abandon-confirm", [{ type: "open-abandon" }]);
      case "abandon-cancel": {
        if (state !== "abandon-confirm") return rejected(state, "not-confirming");
        // Returning to the pre-dialog state: the caller passes the state it
        // saw before opening the dialog (the derived facts know it); an
        // omitted resume falls back to the standard open draft state.
        const resume = event.resume && event.resume !== "closed" && event.resume !== "abandon-confirm" ? event.resume : "open";
        return accepted(resume, [{ type: "close-abandon" }]);
      }
      case "abandon-confirm":
        if (state !== "abandon-confirm") return rejected(state, "not-confirming");
        return accepted("submitting", [{ type: "abandon" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
