// Bots roster phase — loading / ready / empty / error / denied + team-index
// degradation modes (#717, Keel-Weight). Pure state machine.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const ROSTER_STATES = [
  "denied",
  "error",
  "loading",
  "teams-unreadable",
  "teams-failed",
  "teams-slow",
  "empty",
  "ready",
] as const;
export type RosterState = (typeof ROSTER_STATES)[number];

export interface RosterFacts {
  readonly canRead: boolean;
  readonly error: boolean;
  readonly loading: boolean;
  readonly count: number;
  readonly teamsReadable: boolean;
  readonly teamsFailed: boolean;
  readonly teamsSlow: boolean;
}

/** Priority: permission → error → loading → team-index degradation → empty → ready. */
export function rosterStateOf(facts: RosterFacts): RosterState {
  if (!facts.canRead) return "denied";
  if (facts.error) return "error";
  if (facts.loading) return "loading";
  if (!facts.teamsReadable) return "teams-unreadable";
  if (facts.teamsFailed) return "teams-failed";
  if (facts.teamsSlow) return "teams-slow";
  if (facts.count === 0) return "empty";
  return "ready";
}

export type RosterEvent =
  | { readonly type: "facts"; readonly facts: RosterFacts }
  | { readonly type: "teams-slow" }
  | { readonly type: "teams-reset-slow" }
  | { readonly type: "toggle"; readonly botId: string }
  | { readonly type: "expand"; readonly botId: string }
  | { readonly type: "collapse" }
  | { readonly type: "load-more"; readonly botId: string }
  | { readonly type: "reset" };

export type RosterEffectType = "toggle-expanded" | "expand-roster" | "load-more-roster" | "reset-roster";

const accepted = (state: RosterState, effects?: readonly WeightEffect<RosterEffectType>[]): WeightStep<RosterState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: RosterState, error: string): WeightStep<RosterState> => ({ state, error });

export const machine: WeightMachine<RosterState, RosterEvent> = {
  id: "workspace-nav.roster",
  initial: "loading",
  states: ROSTER_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(rosterStateOf(event.facts));
      case "teams-slow":
        return state === "teams-slow" ? rejected(state, "already-slow") : accepted("teams-slow");
      case "teams-reset-slow":
        return state === "teams-slow" ? accepted(state, [{ type: "reset-roster" }]) : rejected(state, "not-slow");
      case "toggle":
        return event.botId ? accepted(state, [{ type: "toggle-expanded", detail: event.botId }]) : rejected(state, "missing-bot");
      case "expand":
        return event.botId ? accepted(state, [{ type: "expand-roster", detail: event.botId }]) : rejected(state, "missing-bot");
      case "collapse":
        return accepted(state, [{ type: "reset-roster" }]);
      case "load-more":
        return event.botId ? accepted(state, [{ type: "load-more-roster", detail: event.botId }]) : rejected(state, "missing-bot");
      case "reset":
        return accepted("loading");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
