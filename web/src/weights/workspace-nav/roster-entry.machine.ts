// One expanded roster employee's session-group face (#717, Keel-Weight).
// The employee row is always visible; the group below it shows one of the
// permission / loading / error / empty / ready faces, or stays collapsed.
import type { WeightMachine, WeightStep } from "../types";

export const ROSTER_ENTRY_STATES = ["collapsed", "permission", "loading", "error", "empty", "ready"] as const;
export type RosterEntryState = (typeof ROSTER_ENTRY_STATES)[number];

export interface RosterEntryFacts {
  readonly expanded: boolean;
  readonly canRead: boolean;
  readonly loading: boolean;
  readonly error: boolean;
  readonly count: number;
}

export function rosterEntryStateOf(facts: RosterEntryFacts): RosterEntryState {
  if (!facts.expanded) return "collapsed";
  if (!facts.canRead) return "permission";
  if (facts.error) return "error";
  if (facts.loading && facts.count === 0) return "loading";
  if (facts.count === 0) return "empty";
  return "ready";
}

export type RosterEntryEvent =
  | { readonly type: "facts"; readonly facts: RosterEntryFacts }
  | { readonly type: "toggle" };

export const machine: WeightMachine<RosterEntryState, RosterEntryEvent> = {
  id: "workspace-nav.roster-entry",
  initial: "collapsed",
  states: ROSTER_ENTRY_STATES,
  transition(state, event): WeightStep<RosterEntryState> {
    switch (event.type) {
      case "facts":
        return { state: rosterEntryStateOf(event.facts) };
      case "toggle":
        return { state: state === "collapsed" ? "ready" : "collapsed" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
