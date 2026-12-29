// DialogMachine — the shared confirmation/modal dialogue lifecycle (#717).
import type { WeightMachine, WeightStep } from "../types";

export const DIALOG_STATES = ["closed", "open", "busy", "failed"] as const;
export type DialogState = (typeof DIALOG_STATES)[number];

export type DialogEvent =
  | { readonly type: "facts"; readonly open: boolean; readonly busy: boolean; readonly failed: boolean }
  | { readonly type: "request" }
  | { readonly type: "dismiss" }
  | { readonly type: "begin" }
  | { readonly type: "succeed" }
  | { readonly type: "fail" };

export type DialogEffect =
  | { readonly type: "focus-dialog" }
  | { readonly type: "clear-dialog" }
  | { readonly type: "run-action" }
  | { readonly type: "show-failure" };

export function dialogStateOf(open: boolean, busy: boolean, failed: boolean): DialogState {
  if (!open) return "closed";
  if (failed) return "failed";
  return busy ? "busy" : "open";
}

export const machine: WeightMachine<DialogState, DialogEvent> = {
  id: "books.dialog",
  initial: "closed",
  states: DIALOG_STATES,
  transition(state, event): WeightStep<DialogState> {
    switch (event.type) {
      case "facts":
        return { state: dialogStateOf(event.open, event.busy, event.failed) };
      case "request":
        if (state !== "closed") return { state, error: "already-open" };
        return { state: "open", effects: [{ type: "focus-dialog" }] };
      case "dismiss":
        if (state === "busy") return { state, error: "busy" };
        if (state === "closed") return { state, error: "not-open" };
        return { state: "closed", effects: [{ type: "clear-dialog" }] };
      case "begin":
        if (state !== "open") return { state, error: state === "busy" ? "already-busy" : "not-open" };
        return { state: "busy", effects: [{ type: "run-action" }] };
      case "succeed":
        if (state !== "busy") return { state, error: "not-busy" };
        return { state: "closed", effects: [{ type: "clear-dialog" }] };
      case "fail":
        if (state !== "busy") return { state, error: "not-busy" };
        return { state: "failed", effects: [{ type: "show-failure" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
