// SettingsPluginsMachine — the 插件 section's states (issue #717). Pure:
// `import type` only.
import type { WeightMachine } from "../types";

export type PluginsState = "loading" | "error" | "empty" | "ready";

export interface PluginsFacts {
  readonly loading: boolean;
  readonly error: boolean;
  readonly pluginCount: number;
}

export type PluginsEvent = { readonly type: "facts"; readonly facts: PluginsFacts } | { readonly type: "retry" };

export function resolvePluginsState(facts: PluginsFacts): PluginsState {
  if (facts.error) return "error";
  if (facts.loading) return "loading";
  return facts.pluginCount === 0 ? "empty" : "ready";
}

export const machine: WeightMachine<PluginsState, PluginsEvent> = {
  id: "settings.plugins",
  initial: "loading",
  states: ["loading", "error", "empty", "ready"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolvePluginsState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-plugins" }] };
    return { state, error: "unknown-event" };
  },
};
