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
      // The chapter's capability gate wins over the run route (base
      // chapters.tsx: an unreadable account gets TeamsDenied, never TeamRunPage).
      if (!facts.teamsAllowed) return "teams-denied";
      return facts.runId !== null ? "team-run" : "teams";
    case "board":
      return "board";
    case "gone":
      return "gone";
    default:
      return "fallback";
  }
}

export const machine: WeightMachine<ChromeState, ChromeEvent> = {
  id: "books.chrome",
  initial: "fallback",
  states: CHROME_STATES,
  transition(state, event) {
    if (event.type !== "route") return { state, error: "unknown-event" };
    return { state: chromeStateOf(event.facts) };
  },
};
