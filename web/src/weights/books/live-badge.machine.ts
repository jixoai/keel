// LiveBadgeMachine — the books pages' live connection word (#717 cleanup).
// Pure module (`import type` only): the visible badge face is one of
// live / degraded / offline derived from the store's transport facts.
import type { WeightMachine, WeightStep } from "../types";

export const LIVE_BADGE_STATES = ["live", "degraded", "offline"] as const;
export type LiveBadgeState = (typeof LIVE_BADGE_STATES)[number];

export interface LiveBadgeFacts {
  readonly offline: boolean;
  readonly status: string;
}

export type LiveBadgeEvent = { readonly type: "facts"; readonly facts: LiveBadgeFacts };

export function liveBadgeStateOf(facts: LiveBadgeFacts): LiveBadgeState {
  if (facts.offline) return "offline";
  if (facts.status === "connecting" || facts.status === "reconnecting") return "degraded";
  return "live";
}

export const machine: WeightMachine<LiveBadgeState, LiveBadgeEvent> = {
  id: "books.live-badge",
  initial: "live",
  states: LIVE_BADGE_STATES,
  transition(state, event): WeightStep<LiveBadgeState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: liveBadgeStateOf(event.facts) };
  },
};
