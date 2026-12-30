// Settings device-removal dialog machine (issue #717 cleanup).
// Pure module (`import type` only): the dependency-plan read, removal in
// flight, 409 reconcile and the failed faces are machine states; the plan and
// the failure sentence are payload gated by the state.
import type { WeightMachine, WeightStep } from "../types";

export const DEVICE_REMOVAL_STATES = [
  "idle",
  "loading",
  "load-error",
  "reconciling",
  "ready",
  "removing",
  "remove-error",
  "reconcile-error",
] as const;
export type DeviceRemovalState = (typeof DEVICE_REMOVAL_STATES)[number];

export type DeviceRemovalEvent =
  | { readonly type: "request" }
  | { readonly type: "plan/loaded" }
  | { readonly type: "plan/failed" }
  | { readonly type: "remove/start" }
  | { readonly type: "remove/failed" }
  | { readonly type: "remove/conflict" }
  | { readonly type: "remove/succeeded" }
  | { readonly type: "reconcile/loaded" }
  | { readonly type: "reconcile/failed" }
  | { readonly type: "reset" };

const accepted = (state: DeviceRemovalState): WeightStep<DeviceRemovalState> => ({ state });
const rejected = (state: DeviceRemovalState, error: string): WeightStep<DeviceRemovalState> => ({ state, error });

export const machine: WeightMachine<DeviceRemovalState, DeviceRemovalEvent> = {
  id: "settings.device-removal",
  initial: "idle",
  states: DEVICE_REMOVAL_STATES,
  transition(state, event): WeightStep<DeviceRemovalState> {
    switch (event.type) {
      case "request":
        if (state === "removing") return rejected(state, "busy");
        return accepted("loading");
      case "plan/loaded":
        if (state !== "loading" && state !== "reconciling") return rejected(state, "not-loading");
        return accepted(state === "reconciling" ? "remove-error" : "ready");
      case "plan/failed":
        if (state !== "loading" && state !== "reconciling") return rejected(state, "not-loading");
        return accepted(state === "reconciling" ? "reconcile-error" : "load-error");
      case "remove/start":
        if (state !== "ready" && state !== "remove-error") return rejected(state, "not-ready");
        return accepted("removing");
      case "remove/failed":
        if (state !== "removing") return rejected(state, "not-removing");
        return accepted("remove-error");
      case "remove/conflict":
        if (state !== "removing") return rejected(state, "not-removing");
        return accepted("reconciling");
      case "remove/succeeded":
        if (state !== "removing") return rejected(state, "not-removing");
        return accepted("idle");
      case "reconcile/loaded":
        if (state !== "reconciling") return rejected(state, "not-reconciling");
        return accepted("remove-error");
      case "reconcile/failed":
        if (state !== "reconciling") return rejected(state, "not-reconciling");
        return accepted("reconcile-error");
      case "reset":
        if (state === "removing") return rejected(state, "busy");
        return accepted("idle");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
