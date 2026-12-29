// Pure state machine for the Fold Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type FoldState = "collapsed" | "expanded";

export type FoldEvent = { readonly type: "toggle" } | { readonly type: "set"; readonly open: boolean };

export function foldStateOf(map: Record<string, boolean>, key: string, fallback: boolean): FoldState {
  return (map[key] ?? fallback) ? "expanded" : "collapsed";
}

export function foldOpen(state: FoldState): boolean {
  return state === "expanded";
}

export function foldToggle(map: Record<string, boolean>, key: string, fallback = false): Record<string, boolean> {
  const current = foldStateOf(map, key, fallback);
  return { ...map, [key]: !foldOpen(current) };
}

export function foldSet(map: Record<string, boolean>, key: string, open: boolean): Record<string, boolean> {
  return { ...map, [key]: foldOpen(foldStateOf({ [key]: open }, key, false)) };
}

export const machine: WeightMachine<FoldState, FoldEvent> = {
  id: "workspace-chat.fold",
  initial: "collapsed",
  states: ["collapsed", "expanded"],
  transition(state, event) {
    if (event.type === "toggle") return { state: state === "expanded" ? "collapsed" : "expanded" };
    if (event.type === "set") return { state: event.open ? "expanded" : "collapsed" };
    return { state, error: "unknown-event" };
  },
};
