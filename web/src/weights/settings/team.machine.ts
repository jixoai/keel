// SettingsTeamMachine — the 团队与权限 section's five states (issue #717,
// issue #368). Pure: `import type` only.
import type { WeightMachine } from "../types";

export type TeamState = "loading" | "permission" | "error" | "success";

export interface TeamFacts {
  readonly permissionsLoaded: boolean;
  readonly anyDoor: boolean;
  readonly pending: boolean;
  readonly failure: boolean;
}

export type TeamEvent = { readonly type: "facts"; readonly facts: TeamFacts } | { readonly type: "retry" };

/** The page's own order: pending answer or an in-flight read is loading;
 * no door is the permission face; a failure is the error face; else success. */
export function resolveTeamState(facts: TeamFacts): TeamState {
  if (facts.pending) return "loading";
  if (!facts.permissionsLoaded) return "loading";
  if (!facts.anyDoor) return "permission";
  if (facts.failure) return "error";
  return "success";
}

export const machine: WeightMachine<TeamState, TeamEvent> = {
  id: "settings.team",
  initial: "loading",
  states: ["loading", "permission", "error", "success"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveTeamState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-team" }] };
    return { state, error: "unknown-event" };
  },
};
