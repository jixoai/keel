// SidePaneMachine — the workspace's right-pane intent (#717 misc lane). Pure
// (`import type` only): closed / open; a reader toggle persists the choice,
// while a restore or a policy move updates the intent without rewriting storage.
import type { WeightMachine, WeightStep } from "../types";

export const SIDE_PANE_STATES = ["closed", "open"] as const;
export type SidePaneState = (typeof SIDE_PANE_STATES)[number];

export type SidePaneEvent =
  | { readonly type: "toggle"; readonly open: boolean }
  | { readonly type: "restore"; readonly open: boolean }
  | { readonly type: "facts"; readonly open: boolean };

export type SidePaneEffect = "persist-side-pane";

export interface SidePaneFacts {
  readonly open: boolean;
}

/** Derive the pane intent face from live facts. */
export function sidePaneStateOf(facts: SidePaneFacts): SidePaneState {
  return facts.open ? "open" : "closed";
}

export const machine: WeightMachine<SidePaneState, SidePaneEvent> = {
  id: "workspace-nav.side-pane",
  initial: "closed",
  states: SIDE_PANE_STATES,
  transition(state, event): WeightStep<SidePaneState> {
    switch (event.type) {
      case "toggle": {
        const next: SidePaneState = event.open ? "open" : "closed";
        return {
          state: next,
          effects: [{ type: "persist-side-pane", detail: event.open ? "1" : "0" }],
        };
      }
      case "restore":
      case "facts":
        return { state: sidePaneStateOf({ open: event.open }) };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
