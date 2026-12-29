// CommandPaletteMachine — the global palette's open/query/catalog states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const COMMAND_PALETTE_STATES = [
  "closed",
  "open-results",
  "open-loading",
  "open-empty",
  "open-error",
] as const;
export type CommandPaletteState = (typeof COMMAND_PALETTE_STATES)[number];

export interface CommandPaletteFacts {
  readonly open: boolean;
  readonly loading: boolean;
  readonly hasError: boolean;
  readonly hasMatches: boolean;
}

export type CommandPaletteEvent =
  | { readonly type: "facts"; readonly facts: CommandPaletteFacts }
  | { readonly type: "open" }
  | { readonly type: "close" }
  | { readonly type: "query-change" };

export type CommandPaletteEffect =
  | { readonly type: "focus-search" }
  | { readonly type: "clear-query" };

export function commandPaletteStateOf(facts: CommandPaletteFacts): CommandPaletteState {
  if (!facts.open) return "closed";
  if (facts.loading) return "open-loading";
  if (facts.hasError) return "open-error";
  if (!facts.hasMatches) return "open-empty";
  return "open-results";
}

export const machine: WeightMachine<CommandPaletteState, CommandPaletteEvent> = {
  id: "books.command-palette",
  initial: "closed",
  states: COMMAND_PALETTE_STATES,
  transition(state, event): WeightStep<CommandPaletteState> {
    switch (event.type) {
      case "facts":
        return { state: commandPaletteStateOf(event.facts) };
      case "open":
        if (state !== "closed") return { state, error: "already-open" };
        return { state: "open-results", effects: [{ type: "focus-search" }] };
      case "close":
        if (state === "closed") return { state, error: "not-open" };
        return { state: "closed", effects: [{ type: "clear-query" }] };
      case "query-change":
        if (state === "closed") return { state, error: "not-open" };
        return { state };
      default:
        return { state, error: "unknown-event" };
    }
  },
};

export type { CommandPaletteEffect as CommandPaletteEffectType };
