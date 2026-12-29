// PluginsPageMachine — the plugin inventory's permission / 403 / loading /
// error / empty / success states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const PLUGINS_STATES = ["permission", "forbidden", "loading", "error", "empty", "success"] as const;
export type PluginsState = (typeof PLUGINS_STATES)[number];

export interface PluginsFacts {
  readonly canRead: boolean;
  readonly readForbidden: boolean;
  readonly hasError: boolean;
  readonly hasInventory: boolean;
  readonly count: number;
}

export type PluginsEvent = { readonly type: "facts"; readonly facts: PluginsFacts };

export function pluginsStateOf(facts: PluginsFacts): PluginsState {
  if (!facts.canRead) return "permission";
  if (facts.readForbidden) return "forbidden";
  if (facts.hasError) return "error";
  // Before the first answer arrives (no inventory, no error) the read is
  // pending: loading. A loaded inventory with zero rows is the empty face.
  if (!facts.hasInventory) return "loading";
  if (facts.count === 0) return "empty";
  return "success";
}

export const machine: WeightMachine<PluginsState, PluginsEvent> = {
  id: "books.plugins",
  initial: "loading",
  states: PLUGINS_STATES,
  transition(state, event): WeightStep<PluginsState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: pluginsStateOf(event.facts) };
  },
};
