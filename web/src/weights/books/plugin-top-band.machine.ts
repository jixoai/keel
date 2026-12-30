// PluginTopBandMachine — the top band plugin slot's visible face (#717
// cleanup). Pure module (`import type` only): empty band, host panels, or
// keel.ui.top-band contributions / unavailable entries.
import type { WeightMachine, WeightStep } from "../types";

export const PLUGIN_TOP_BAND_STATES = ["empty", "panels", "slot"] as const;
export type PluginTopBandState = (typeof PLUGIN_TOP_BAND_STATES)[number];

export interface PluginTopBandFacts {
  readonly panelCount: number;
  readonly contributionCount: number;
  readonly unavailableCount: number;
}

export type PluginTopBandEvent = { readonly type: "facts"; readonly facts: PluginTopBandFacts };

export function pluginTopBandStateOf(facts: PluginTopBandFacts): PluginTopBandState {
  if (facts.panelCount > 0) return "panels";
  if (facts.contributionCount > 0 || facts.unavailableCount > 0) return "slot";
  return "empty";
}

export const machine: WeightMachine<PluginTopBandState, PluginTopBandEvent> = {
  id: "books.plugin-top-band",
  initial: "empty",
  states: PLUGIN_TOP_BAND_STATES,
  transition(state, event): WeightStep<PluginTopBandState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: pluginTopBandStateOf(event.facts) };
  },
};
