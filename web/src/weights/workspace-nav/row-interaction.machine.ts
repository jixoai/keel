// Row interaction (#717, Keel-Weight): rest / hover / focus / menu-open.
// One machine per pressable row; precedence menu-open > focus > hover.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const ROW_INTERACTION_STATES = ["rest", "hover", "focus", "menu-open"] as const;
export type RowInteractionState = (typeof ROW_INTERACTION_STATES)[number];

export type RowInteractionEvent =
  | { readonly type: "hover-enter" }
  | { readonly type: "hover-leave" }
  | { readonly type: "focus-in" }
  | { readonly type: "focus-out" }
  | { readonly type: "menu-open" }
  | { readonly type: "menu-close" };

export type RowInteractionEffectType = "set-row-fact";

export interface RowInteractionFacts {
  readonly hovered: boolean;
  readonly focused: boolean;
  readonly menuOpen: boolean;
}

export function rowInteractionStateOf(facts: RowInteractionFacts): RowInteractionState {
  if (facts.menuOpen) return "menu-open";
  if (facts.focused) return "focus";
  if (facts.hovered) return "hover";
  return "rest";
}

/** Fold one event onto the current facts (pure helper used by the transition
 * and by tests; the state snapshot is the facts). */
export function rowInteractionFactsAfter(facts: RowInteractionFacts, event: RowInteractionEvent): RowInteractionFacts {
  switch (event.type) {
    case "hover-enter":
      return { ...facts, hovered: true };
    case "hover-leave":
      return { ...facts, hovered: false };
    case "focus-in":
      return { ...facts, focused: true };
    case "focus-out":
      return { ...facts, focused: false };
    case "menu-open":
      return { ...facts, menuOpen: true };
    case "menu-close":
      return { ...facts, menuOpen: false };
    default:
      return facts;
  }
}

/** The machine state is the derived phase; the caller keeps the facts in its
 * view seam (the runtime only stores one state id). The transition maps the
 * phase + event to the next phase: from a phase alone, hover/focus precedence
 * is preserved by the component passing the folded facts through `facts`. */
export type RowInteractionMachineEvent =
  | { readonly type: "facts"; readonly facts: RowInteractionFacts }
  | RowInteractionEvent;

export const machine: WeightMachine<RowInteractionState, RowInteractionMachineEvent> = {
  id: "workspace-nav.row-interaction",
  initial: "rest",
  states: ROW_INTERACTION_STATES,
  transition(state, event): WeightStep<RowInteractionState> {
    if (event.type === "facts") return { state: rowInteractionStateOf(event.facts) };
    // The event drives the phase and its pure effect updates the view seam
    // facts through the port (menu dominates every other; focus dominates hover).
    const effect = (detail: string): WeightEffect<RowInteractionEffectType>[] => [{ type: "set-row-fact", detail }];
    switch (event.type) {
      case "hover-enter":
        return { state: state === "rest" ? "hover" : state, effects: effect("hovered:1") };
      case "hover-leave":
        return { state: state === "hover" ? "rest" : state, effects: effect("hovered:0") };
      case "focus-in":
        return { state: state === "menu-open" ? state : "focus", effects: effect("focused:1") };
      case "focus-out":
        return { state: state === "focus" ? "rest" : state, effects: effect("focused:0") };
      case "menu-open":
        return { state: "menu-open", effects: effect("menuOpen:1") };
      case "menu-close":
        return { state: state === "menu-open" ? "rest" : state, effects: effect("menuOpen:0") };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
