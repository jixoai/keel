// Account page section machine (issue #717, Keel-Weight cleanup): the five
// tabs of an account paper are machine states, never a local signal.
import type { WeightMachine, WeightStep } from "../types";

export const ACCOUNT_SECTION_STATES = ["overview", "capabilities", "groups", "bots", "security"] as const;
export type AccountSectionState = (typeof ACCOUNT_SECTION_STATES)[number];

export type AccountSectionEvent =
  | { readonly type: "select"; readonly value: AccountSectionState }
  | { readonly type: "reset" };

export const machine: WeightMachine<AccountSectionState, AccountSectionEvent> = {
  id: "books.accounts-section",
  initial: "overview",
  states: ACCOUNT_SECTION_STATES,
  transition(state, event): WeightStep<AccountSectionState> {
    switch (event.type) {
      case "select":
        if (!(ACCOUNT_SECTION_STATES as readonly string[]).includes(event.value)) return { state, error: "invalid-selection" };
        return { state: event.value };
      case "reset":
        return { state: "overview" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
