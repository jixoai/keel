// Team page section machine (issue #717, Keel-Weight cleanup): the four team
// sections are machine states; the run page's spine returns here via select.
import type { WeightMachine, WeightStep } from "../types";

export const TEAM_SECTION_STATES = ["mission", "roster", "runs", "records"] as const;
export type TeamSectionState = (typeof TEAM_SECTION_STATES)[number];

export type TeamSectionEvent =
  | { readonly type: "select"; readonly value: TeamSectionState }
  | { readonly type: "reset" };

export const machine: WeightMachine<TeamSectionState, TeamSectionEvent> = {
  id: "books.teams-section",
  initial: "roster",
  states: TEAM_SECTION_STATES,
  transition(state, event): WeightStep<TeamSectionState> {
    switch (event.type) {
      case "select":
        if (!(TEAM_SECTION_STATES as readonly string[]).includes(event.value)) return { state, error: "invalid-selection" };
        return { state: event.value };
      case "reset":
        return { state: "roster" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
