// BotsPageMachine — one 员工 (Bot) detail page's five states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const BOTS_STATES = ["permission", "loading", "error", "empty", "notfound", "success"] as const;
export type BotsState = (typeof BOTS_STATES)[number];

export type BotsError = "none" | "forbidden" | "notfound" | "other";

export interface BotsFacts {
  readonly canRead: boolean;
  readonly loading: boolean;
  readonly error: BotsError;
  readonly hasBot: boolean;
}

export type BotsEvent = { readonly type: "facts"; readonly facts: BotsFacts };

export function botsStateOf(facts: BotsFacts): BotsState {
  if (!facts.canRead) return "permission";
  if (facts.error === "forbidden") return "permission";
  if (facts.error === "notfound") return "notfound";
  if (facts.error === "other") return "error";
  if (facts.loading && !facts.hasBot) return "loading";
  if (facts.hasBot) return "success";
  return "empty";
}

export const machine: WeightMachine<BotsState, BotsEvent> = {
  id: "books.bots",
  initial: "loading",
  states: BOTS_STATES,
  transition(state, event): WeightStep<BotsState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: botsStateOf(event.facts) };
  },
};
