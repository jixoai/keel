// SettingsDevicesMachine — the 设备 section's states (issue #717, issue #252).
// Pure: `import type` only. Production dispatches the explicit load/permission/
// loaded/failed events; `facts` + `resolveDevicesState` stay for the preview
// fixtures and the section Weight's derived facts.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type DevicesState = "loading" | "permission" | "error" | "empty" | "ready";

export interface DevicesFacts {
  readonly loading: boolean;
  readonly notice: "permission" | "error" | null;
  readonly deviceCount: number;
}

export type DevicesEvent =
  | { readonly type: "facts"; readonly facts: DevicesFacts }
  | { readonly type: "retry" }
  | { readonly type: "load" }
  | { readonly type: "loaded"; readonly deviceCount: number }
  | { readonly type: "permission" }
  | { readonly type: "failed" }
  | { readonly type: "reset" };

export type DevicesEffect = "reload-devices";

export function resolveDevicesState(facts: DevicesFacts): DevicesState {
  if (facts.loading) return "loading";
  if (facts.notice === "permission") return "permission";
  if (facts.notice === "error") return "error";
  return facts.deviceCount === 0 ? "empty" : "ready";
}

const accepted = (state: DevicesState, effects?: readonly WeightEffect<DevicesEffect>[]): WeightStep<DevicesState> =>
  effects ? { state, effects } : { state };

export const machine: WeightMachine<DevicesState, DevicesEvent> = {
  id: "settings.devices",
  initial: "loading",
  states: ["loading", "permission", "error", "empty", "ready"],
  transition(state, event): WeightStep<DevicesState> {
    switch (event.type) {
      case "facts":
        return { state: resolveDevicesState(event.facts) };
      case "retry":
      case "load":
        return accepted("loading", [{ type: "reload-devices" }]);
      case "loaded":
        return accepted(event.deviceCount === 0 ? "empty" : "ready");
      case "permission":
        return accepted("permission");
      case "failed":
        return accepted("error");
      case "reset":
        return accepted("loading");
      default:
        return { state, error: "unknown-event" };
    }
  },
};
