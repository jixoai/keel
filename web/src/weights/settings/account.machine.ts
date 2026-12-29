// SettingsAccountMachine — the 当前账号 card's states (issue #717).
// Pure: `import type` only.
//
// States: loading (identity not read), signed-in (identity known),
// local-admin (native/local admin), logout-pending (the logout did not
// complete yet). The native/local description is a derivation of these facts.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type AccountState = "loading" | "signed-in" | "local-admin" | "logout-pending";

export interface AccountFacts {
  readonly identityKnown: boolean;
  readonly localAdmin: boolean;
  readonly logoutPending: boolean;
}

export type AccountEvent = { readonly type: "facts"; readonly facts: AccountFacts } | { readonly type: "retry" };

export type AccountEffect = "reload-account";

const rejected = (state: AccountState, error: string): WeightStep<AccountState> => ({ state, error });

export function resolveAccountState(facts: AccountFacts): AccountState {
  if (facts.logoutPending) return "logout-pending";
  if (facts.localAdmin) return "local-admin";
  return facts.identityKnown ? "signed-in" : "loading";
}

export const machine: WeightMachine<AccountState, AccountEvent> = {
  id: "settings.account",
  initial: "loading",
  states: ["loading", "signed-in", "local-admin", "logout-pending"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: resolveAccountState(event.facts) };
      case "retry":
        if (state !== "loading") return rejected(state, "not-loading");
        return { state: "loading", effects: [{ type: "reload-account" }] as readonly WeightEffect<AccountEffect>[] };
      default:
        return rejected(state, "unknown-event");
    }
  },
};
