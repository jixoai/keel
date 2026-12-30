// AppShellMachine — the app root's shell facts (#717 misc lane). Pure
// (`import type` only): the single-column screen (list vs chat), the reader's
// right-pane intent, and the measured card-content fit decide which workspace
// screen the root mounts. The stored-choice bookkeeping (`touched`/`restored`)
// stays a controller input in the domain runtime seam.
import type { WeightMachine, WeightStep } from "../types";

export const APP_SHELL_STATES = [
  "wide",
  "single-list",
  "single-chat",
  "wide-side-pane",
] as const;
export type AppShellState = (typeof APP_SHELL_STATES)[number];

export type AppShellScreen = "list" | "chat";

export interface AppShellFacts {
  readonly singleColumn: boolean;
  readonly screen: AppShellScreen;
  readonly sidePaneOpen: boolean;
  readonly sidePaneFits: boolean;
}

export type AppShellEvent =
  | { readonly type: "facts"; readonly facts: AppShellFacts }
  | { readonly type: "screen"; readonly screen: AppShellScreen }
  | { readonly type: "side-pane"; readonly open: boolean }
  | { readonly type: "fits"; readonly fits: boolean };

export type AppShellEffectType = "persist-side-pane";

export function appShellStateOf(facts: AppShellFacts): AppShellState {
  if (facts.singleColumn) return facts.screen === "chat" ? "single-chat" : "single-list";
  return facts.sidePaneOpen && facts.sidePaneFits ? "wide-side-pane" : "wide";
}

export const machine: WeightMachine<AppShellState, AppShellEvent> = {
  id: "workspace-nav.app-shell",
  initial: "wide",
  states: APP_SHELL_STATES,
  transition(state, event): WeightStep<AppShellState> {
    switch (event.type) {
      case "facts":
        return { state: appShellStateOf(event.facts) };
      case "screen":
        if (event.screen !== "list" && event.screen !== "chat") return { state, error: "unknown-screen" };
        if (state === "single-chat" && event.screen === "list") return { state: "single-list" };
        if (state === "single-list" && event.screen === "chat") return { state: "single-chat" };
        return { state };
      case "side-pane":
        return {
          state,
          effects: [{ type: "persist-side-pane", detail: event.open ? "1" : "0" }],
        };
      case "fits":
        return { state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
