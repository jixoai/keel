// SettingsSkillsMachine — the 技能 section's states (issue #717). Pure:
// `import type` only.
import type { WeightMachine } from "../types";

export type SkillsState = "loading" | "error" | "empty" | "action-error" | "ready";

export interface SkillsFacts {
  readonly loading: boolean;
  readonly error: boolean;
  readonly loaded: boolean;
  readonly skillCount: number;
  readonly actionError: boolean;
}

export type SkillsEvent = { readonly type: "facts"; readonly facts: SkillsFacts } | { readonly type: "retry" };

export function resolveSkillsState(facts: SkillsFacts): SkillsState {
  if (facts.error) return "error";
  if (facts.loading && !facts.loaded) return "loading";
  if (facts.actionError) return "action-error";
  if (!facts.loaded) return "loading";
  return facts.skillCount === 0 ? "empty" : "ready";
}

export const machine: WeightMachine<SkillsState, SkillsEvent> = {
  id: "settings.skills",
  initial: "loading",
  states: ["loading", "error", "empty", "action-error", "ready"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveSkillsState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-skills" }] };
    return { state, error: "unknown-event" };
  },
};
