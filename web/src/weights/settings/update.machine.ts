// SettingsUpdateMachine — the 更新 card's states (issue #717).
// Pure: `import type` only. The wire update state (`data/update.ts`) is mapped
// to the card's own UI states; actions are the card's refresh/install/save
// intents and emit effects through the injected port.
//
// States:
//   permission    update.read not held (the card shows only the hint)
//   idle          status read, no check yet
//   checking      a check is in flight
//   available     a newer version is installable
//   up-to-date    the current version is the latest
//   downloading   an install is in flight (download/verify/stage/install)
//   restart-required  installed; waiting for the relaunch
//   error         check/install failed or the wire status is error
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type UpdateStateName =
  | "permission"
  | "idle"
  | "checking"
  | "available"
  | "up-to-date"
  | "downloading"
  | "restart-required"
  | "error";

export type UpdateEvent =
  | { readonly type: "facts"; readonly canRead: boolean; readonly wireState: string; readonly busy: boolean; readonly error: string | null; readonly updateAvailable: boolean }
  | { readonly type: "load" }
  | { readonly type: "check" }
  | { readonly type: "install" }
  | { readonly type: "save-mirror" }
  | { readonly type: "dismiss-error" };

export type UpdateEffect = "load-update" | "check-update" | "apply-update" | "save-settings";

const accepted = (state: UpdateStateName, effects?: readonly WeightEffect<UpdateEffect>[]): WeightStep<UpdateStateName> =>
  effects ? { state, effects } : { state };
const rejected = (state: UpdateStateName, error: string): WeightStep<UpdateStateName> => ({ state, error });

/** Map the wire update state + card facts to the card's UI state. */
export function resolveUpdateState(facts: {
  readonly canRead: boolean;
  readonly wireState: string;
  readonly busy: boolean;
  readonly error: string | null;
  readonly updateAvailable: boolean;
}): UpdateStateName {
  if (!facts.canRead) return "permission";
  if (facts.error) return "error";
  switch (facts.wireState) {
    case "checking":
      return "checking";
    case "available":
      return facts.updateAvailable ? "available" : "up-to-date";
    case "up-to-date":
      return "up-to-date";
    case "downloading":
    case "verifying":
    case "staging":
    case "installing":
    case "staged":
      return "downloading";
    case "restart-required":
      return "restart-required";
    case "error":
      return "error";
    case "idle":
      return facts.busy ? "checking" : "idle";
    default:
      return facts.busy ? "checking" : "idle";
  }
}

export const machine: WeightMachine<UpdateStateName, UpdateEvent> = {
  id: "settings.update",
  initial: "idle",
  states: ["permission", "idle", "checking", "available", "up-to-date", "downloading", "restart-required", "error"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(resolveUpdateState(event));
      case "load":
        if (state === "permission") return rejected(state, "permission-denied");
        return accepted(state, [{ type: "load-update" }]);
      case "check":
        if (state === "permission") return rejected(state, "permission-denied");
        if (state === "checking" || state === "downloading") return rejected(state, "busy");
        return accepted("checking", [{ type: "check-update" }]);
      case "install":
        if (state === "permission") return rejected(state, "permission-denied");
        if (state === "checking" || state === "downloading") return rejected(state, "busy");
        if (state !== "available" && state !== "restart-required" && state !== "error") {
          return rejected(state, "not-available");
        }
        return accepted("downloading", [{ type: "apply-update" }]);
      case "save-mirror":
        if (state === "permission") return rejected(state, "permission-denied");
        if (state === "checking" || state === "downloading") return rejected(state, "busy");
        return accepted(state, [{ type: "save-settings" }]);
      case "dismiss-error":
        if (state !== "error") return rejected(state, "not-error");
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
