// BooksChromeMachine — the books chapter router's UI state (#717).
// Pure: type-only imports; the screen computes the event facts from the
// store's route and permissions and renders the derived state.
import type { WeightMachine, WeightStep } from "../types";

export const CHROME_STATES = [
  "identity",
  "records",
  "teams",
  "team-run",
  "teams-denied",
  "board",
  "gone",
  "fallback",
] as const;
export type ChromeState = (typeof CHROME_STATES)[number];

export interface ChromeFacts {
  readonly route: string;
  readonly section: "accounts" | "groups";
  readonly runId: string | null;
  readonly teamsAllowed: boolean;
}

export type ChromeEvent = { readonly type: "route"; readonly facts: ChromeFacts };

export function chromeStateOf(facts: ChromeFacts): ChromeState {
  switch (facts.route) {
    case "identity":
      return "identity";
    case "records":
      return "records";
    case "teams":
      if (facts.runId !== null) return "team-run";
      return facts.teamsAllowed ? "teams" : "teams-denied";
    case "board":
      return "board";
    case "gone":
      return "gone";
    default:
      return "fallback";
  }
}

const accepted = (state: ChromeState): WeightStep<ChromeState> => ({ state });

export const machine: WeightMachine<ChromeState, ChromeEvent> = {
  id: "books.chrome",
  initial: "fallback",
  states: CHROME_STATES,
  transition(_state, event) {
    if (event.type !== "route") return { state: _state, error: "unknown-event" };
    return accepted(chromeStateOf(event.facts));
  },
};
