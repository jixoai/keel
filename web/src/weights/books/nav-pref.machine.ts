// Primary navigation collapse preference machine (issue #717 cleanup): the
// stored choice × restored gate are enumerable machine states (native shell
// snapshots the default once at mount, so restore must settle first).
import type { WeightMachine, WeightStep } from "../types";

export const NAV_PREF_STATES = ["pending-expanded", "pending-collapsed", "restored-expanded", "restored-collapsed"] as const;
export type NavPrefState = (typeof NAV_PREF_STATES)[number];

export type NavPrefEvent =
  | { readonly type: "set"; readonly stored: boolean | null }
  | { readonly type: "restored"; readonly value: boolean };

export const machine: WeightMachine<NavPrefState, NavPrefEvent> = {
  id: "books.nav-pref",
  initial: "pending-expanded",
  states: NAV_PREF_STATES,
  transition(state, event): WeightStep<NavPrefState> {
    const restored = state.startsWith("restored");
    switch (event.type) {
      case "set": {
        const next = `${restored ? "restored" : "pending"}-${event.stored === true ? "collapsed" : "expanded"}` as NavPrefState;
        return { state: next };
      }
      case "restored": {
        const next = `${event.value ? "restored" : "pending"}-${state.endsWith("collapsed") ? "collapsed" : "expanded"}` as NavPrefState;
        return { state: next };
      }
      default:
        return { state, error: "unknown-event" };
    }
  },
};
