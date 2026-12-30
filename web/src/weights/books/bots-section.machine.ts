// Bot detail section machine (issue #717, Keel-Weight cleanup): the five
// detail tabs are machine states, never a local signal.
import type { WeightMachine, WeightStep } from "../types";

export const BOT_SECTION_STATES = ["identity", "work", "capabilities", "keys", "sessions"] as const;
export type BotSectionState = (typeof BOT_SECTION_STATES)[number];

export type BotSectionEvent =
  | { readonly type: "select"; readonly value: BotSectionState }
  | { readonly type: "reset" };

export const machine: WeightMachine<BotSectionState, BotSectionEvent> = {
  id: "books.bots-section",
  initial: "capabilities",
  states: BOT_SECTION_STATES,
  transition(state, event): WeightStep<BotSectionState> {
    switch (event.type) {
      case "select":
        if (!(BOT_SECTION_STATES as readonly string[]).includes(event.value)) return { state, error: "invalid-selection" };
        return { state: event.value };
      case "reset":
        return { state: "capabilities" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
