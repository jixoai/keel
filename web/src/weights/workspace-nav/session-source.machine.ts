// SessionList source filter (#717, Keel-Weight): all / mine / shared.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const SESSION_SOURCE_STATES = ["all", "mine", "shared"] as const;
export type SessionSourceState = (typeof SESSION_SOURCE_STATES)[number];

export interface SessionSourceFacts {
  readonly source: string;
}

const isSource = (value: string): value is SessionSourceState => value === "all" || value === "mine" || value === "shared";

/** Derive the visible source filter from facts; an unknown value falls back to
 * all sessions (the store's default). */
export function sessionSourceStateOf(facts: SessionSourceFacts): SessionSourceState {
  return isSource(facts.source) ? facts.source : "all";
}

export type SessionSourceEvent =
  | { readonly type: "select"; readonly source: SessionSourceState };

export type SessionSourceEffectType = "set-source";

export const machine: WeightMachine<SessionSourceState, SessionSourceEvent> = {
  id: "workspace-nav.session-source",
  initial: "all",
  states: SESSION_SOURCE_STATES,
  transition(state, event): WeightStep<SessionSourceState> {
    if (event.type === "select") {
      if (!isSource(event.source)) return { state, error: "unknown-source" };
      const effects: WeightEffect<SessionSourceEffectType>[] = [{ type: "set-source", detail: event.source }];
      return { state: event.source, effects };
    }
    return { state, error: "unknown-event" };
  },
};
