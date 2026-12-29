// Project × Bot session group (#717, Keel-Weight): collapsed / expanded /
// auto-expanded (a located session is among the other rows).
import type { WeightMachine, WeightStep } from "../types";

export const PROJECT_BOT_GROUP_STATES = ["collapsed", "expanded", "auto-expanded"] as const;
export type ProjectBotGroupState = (typeof PROJECT_BOT_GROUP_STATES)[number];

export interface ProjectBotGroupFacts {
  readonly expanded: boolean;
  readonly manuallyCollapsed: boolean;
  /** A located (selected) session is among the other rows. */
  readonly located: boolean;
}

export function projectBotGroupStateOf(facts: ProjectBotGroupFacts): ProjectBotGroupState {
  const showing = facts.expanded || (!facts.manuallyCollapsed && facts.located);
  if (!showing) return "collapsed";
  return facts.expanded ? "expanded" : "auto-expanded";
}

export type ProjectBotGroupEvent =
  | { readonly type: "facts"; readonly facts: ProjectBotGroupFacts }
  | { readonly type: "toggle" }
  | { readonly type: "located"; readonly located: boolean };

export const machine: WeightMachine<ProjectBotGroupState, ProjectBotGroupEvent> = {
  id: "workspace-nav.project-bot-group",
  initial: "collapsed",
  states: PROJECT_BOT_GROUP_STATES,
  transition(state, event): WeightStep<ProjectBotGroupState> {
    switch (event.type) {
      case "facts":
        return { state: projectBotGroupStateOf(event.facts) };
      case "toggle":
        return { state: state === "collapsed" ? "expanded" : "collapsed" };
      case "located":
        if (!event.located) return { state: state === "auto-expanded" ? "collapsed" : state };
        return { state: state === "collapsed" ? "auto-expanded" : state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
