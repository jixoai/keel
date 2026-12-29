// SettingsDevicesMachine — the 设备 section's states (issue #717, issue #252).
// Pure: `import type` only.
import type { WeightMachine } from "../types";

export type DevicesState = "loading" | "permission" | "error" | "empty" | "ready";

export interface DevicesFacts {
  readonly loading: boolean;
  readonly notice: "permission" | "error" | null;
  readonly deviceCount: number;
}

export type DevicesEvent = { readonly type: "facts"; readonly facts: DevicesFacts } | { readonly type: "retry" };

export function resolveDevicesState(facts: DevicesFacts): DevicesState {
  if (facts.loading) return "loading";
  if (facts.notice === "permission") return "permission";
  if (facts.notice === "error") return "error";
  return facts.deviceCount === 0 ? "empty" : "ready";
}

export const machine: WeightMachine<DevicesState, DevicesEvent> = {
  id: "settings.devices",
  initial: "loading",
  states: ["loading", "permission", "error", "empty", "ready"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveDevicesState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-devices" }] };
    return { state, error: "unknown-event" };
  },
};
