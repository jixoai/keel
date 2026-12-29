// TeamsPageMachine — the 团队 index's loading/empty/nomatch/error/permission/
// success states (#717). The index and the detail share the error model.
import type { WeightMachine, WeightStep } from "../types";

export const TEAMS_STATES = ["permission", "loading", "error", "empty", "nomatch", "success"] as const;
export type TeamsState = (typeof TEAMS_STATES)[number];

export type TeamsError = "none" | "forbidden" | "other";

export interface TeamsFacts {
  readonly allowed: boolean;
  readonly loading: boolean;
  readonly error: TeamsError;
  readonly total: number;
  readonly visible: number;
}

export type TeamsEvent = { readonly type: "facts"; readonly facts: TeamsFacts };

export function teamsStateOf(facts: TeamsFacts): TeamsState {
  if (!facts.allowed || facts.error === "forbidden") return "permission";
  if (facts.error === "other") return "error";
  if (facts.loading && facts.total === 0) return "loading";
  if (facts.total === 0) return "empty";
  if (facts.visible === 0) return "nomatch";
  return "success";
}

export const machine: WeightMachine<TeamsState, TeamsEvent> = {
  id: "books.teams",
  initial: "loading",
  states: TEAMS_STATES,
  transition(state, event): WeightStep<TeamsState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: teamsStateOf(event.facts) };
  },
};
