// SandboxGrantsMachine — one grant panel's faces (#717 misc lane): project /
// Bot / Session sandbox grant panels share the same visible state set
// (idle before the panel's target is loaded / loading / permission / error /
// empty / ready). Pure (`import type` only).
import type { WeightMachine, WeightStep } from "../types";

export const SANDBOX_GRANTS_STATES = ["idle", "loading", "permission", "error", "empty", "ready"] as const;
export type SandboxGrantsState = (typeof SANDBOX_GRANTS_STATES)[number];

export interface SandboxGrantsFacts {
  readonly loaded: boolean;
  readonly loading: boolean;
  readonly notice: "permission" | "error" | null;
  readonly rowCount: number;
}

export type SandboxGrantsEvent =
  | { readonly type: "facts"; readonly facts: SandboxGrantsFacts }
  | { readonly type: "retry" };

export type SandboxGrantsEffect = "reload-sandbox-grants";

export function sandboxGrantsStateOf(facts: SandboxGrantsFacts): SandboxGrantsState {
  if (!facts.loaded) return "idle";
  if (facts.loading) return "loading";
  if (facts.notice === "permission") return "permission";
  if (facts.notice === "error") return "error";
  return facts.rowCount === 0 ? "empty" : "ready";
}

export const machine: WeightMachine<SandboxGrantsState, SandboxGrantsEvent> = {
  id: "books.sandbox-grants",
  initial: "idle",
  states: SANDBOX_GRANTS_STATES,
  transition(state, event): WeightStep<SandboxGrantsState> {
    switch (event.type) {
      case "facts":
        return { state: sandboxGrantsStateOf(event.facts) };
      case "retry":
        if (state !== "error") return { state, error: "not-error" };
        return { state: "loading", effects: [{ type: "reload-sandbox-grants" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
