// SingleScreenMachine — the ≤767 single column's screen face (#717 misc lane).
// Pure (`import type` only): list vs chat; the narrow layout shows one at a time.
import type { WeightMachine, WeightStep } from "../types";

export const SINGLE_SCREEN_STATES = ["list", "chat"] as const;
export type SingleScreenState = (typeof SINGLE_SCREEN_STATES)[number];

export type SingleScreenEvent = { readonly type: "select"; readonly screen: SingleScreenState };

export interface SingleScreenFacts {
  readonly screen: string;
}

/** Derive the single-column screen face from live facts; an unknown value
 * falls back to the list (the default). */
export function singleScreenStateOf(facts: SingleScreenFacts): SingleScreenState {
  return facts.screen === "chat" ? "chat" : "list";
}

export const machine: WeightMachine<SingleScreenState, SingleScreenEvent> = {
  id: "workspace-nav.single-screen",
  initial: "list",
  states: SINGLE_SCREEN_STATES,
  transition(state, event): WeightStep<SingleScreenState> {
    if (event.type !== "select") return { state, error: "unknown-event" };
    if (event.screen !== "list" && event.screen !== "chat") return { state, error: "unknown-screen" };
    return { state: singleScreenStateOf({ screen: event.screen }) };
  },
};
