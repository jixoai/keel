// SystemBarMachine — the app header's connection notice + overlay panels (#717).
import type { WeightMachine, WeightStep } from "../types";

export const SYSTEM_BAR_STATES = ["hidden", "connecting", "reconnecting", "closed"] as const;
export type SystemBarState = (typeof SYSTEM_BAR_STATES)[number];

export interface SystemBarFacts {
  readonly workspace: boolean;
  readonly hasActiveSession: boolean;
  readonly status: "open" | "connecting" | "reconnecting" | "closed";
}

export type SystemBarEvent = { readonly type: "facts"; readonly facts: SystemBarFacts };

export function systemBarStateOf(facts: SystemBarFacts): SystemBarState {
  if (!facts.workspace || !facts.hasActiveSession) return "hidden";
  if (facts.status === "open") return "hidden";
  if (facts.status === "closed") return "closed";
  if (facts.status === "reconnecting") return "reconnecting";
  return "connecting";
}

export const machine: WeightMachine<SystemBarState, SystemBarEvent> = {
  id: "books.system-bar",
  initial: "hidden",
  states: SYSTEM_BAR_STATES,
  transition(state, event): WeightStep<SystemBarState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: systemBarStateOf(event.facts) };
  },
};
