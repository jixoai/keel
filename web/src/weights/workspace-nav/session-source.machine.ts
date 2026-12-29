// SessionList source filter (#717, Keel-Weight): all / mine / shared.
import type { WeightMachine, WeightStep } from "../types";

export const SESSION_SOURCE_STATES = ["all", "mine", "shared"] as const;
export type SessionSourceState = (typeof SESSION_SOURCE_STATES)[number];

export type SessionSourceEvent =
  | { readonly type: "select"; readonly source: SessionSourceState }
  | { readonly type: "sync"; readonly source: SessionSourceState };

const isSource = (value: string): value is SessionSourceState => value === "all" || value === "mine" || value === "shared";

export const machine: WeightMachine<SessionSourceState, SessionSourceEvent> = {
  id: "workspace-nav.session-source",
  initial: "all",
  states: SESSION_SOURCE_STATES,
  transition(state, event): WeightStep<SessionSourceState> {
    if (event.type === "select" || event.type === "sync") {
      if (!isSource(event.source)) return { state, error: "unknown-source" };
      return { state: event.source };
    }
    return { state, error: "unknown-event" };
  },
};
