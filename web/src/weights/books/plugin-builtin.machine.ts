// PluginBuiltinMachine — the built-in Open Intelligent card's registry state
// (#717 misc lane). Pure (`import type` only): the registration/chunk outcome
// the card shows as its badge plus retry control. The registry itself is read
// as facts by the screen state module.
import type { WeightMachine, WeightStep } from "../types";

export const PLUGIN_BUILTIN_STATES = [
  "ready",
  "registration-failed",
  "route-failed",
  "unavailable",
  "missing",
] as const;
export type PluginBuiltinState = (typeof PLUGIN_BUILTIN_STATES)[number];

export interface PluginBuiltinFacts {
  readonly state: PluginBuiltinState;
}

export type PluginBuiltinEvent =
  | { readonly type: "facts"; readonly facts: PluginBuiltinFacts }
  | { readonly type: "retry" }
  | { readonly type: "register" };

export type PluginBuiltinEffect = "reload-chunk" | "register-builtin";

export function pluginBuiltinStateOf(facts: PluginBuiltinFacts): PluginBuiltinState {
  return facts.state;
}

export const machine: WeightMachine<PluginBuiltinState, PluginBuiltinEvent> = {
  id: "books.plugin-builtin",
  initial: "missing",
  states: PLUGIN_BUILTIN_STATES,
  transition(state, event): WeightStep<PluginBuiltinState> {
    switch (event.type) {
      case "facts":
        return { state: pluginBuiltinStateOf(event.facts) };
      case "retry":
        if (state === "ready") return { state, error: "already-ready" };
        if (state === "route-failed") return { state, effects: [{ type: "reload-chunk" }] };
        return { state, effects: [{ type: "register-builtin" }] };
      case "register":
        return { state, effects: [{ type: "register-builtin" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
