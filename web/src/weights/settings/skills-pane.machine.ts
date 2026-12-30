// Settings settings.skills-pane selection machine (issue #717 cleanup).
// Pure module (`import type` only).
import type { WeightMachine, WeightStep } from "../types";

export const SKILLS_PANE_STATES = ["installed", "addable"] as const;
export type SkillsPaneState = (typeof SKILLS_PANE_STATES)[number];

export type SkillsPaneEvent =
  | { readonly type: "select"; readonly value: SkillsPaneState }
  | { readonly type: "reset" };

export const machine: WeightMachine<SkillsPaneState, SkillsPaneEvent> = {
  id: "settings.skills-pane",
  initial: "installed",
  states: SKILLS_PANE_STATES,
  transition(state, event): WeightStep<SkillsPaneState> {
    switch (event.type) {
      case "select":
        return { state: (SKILLS_PANE_STATES as readonly string[]).includes(event.value) ? event.value : state };
      case "reset":
        return { state: "installed" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
