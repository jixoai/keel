// Settings settings.devices-tab selection machine (issue #717 cleanup).
// Pure module (`import type` only).
import type { WeightMachine, WeightStep } from "../types";

export const DEVICES_TAB_STATES = ["devices", "sandboxes"] as const;
export type DevicesTabState = (typeof DEVICES_TAB_STATES)[number];

export type DevicesTabEvent =
  | { readonly type: "select"; readonly value: DevicesTabState }
  | { readonly type: "reset" };

export const machine: WeightMachine<DevicesTabState, DevicesTabEvent> = {
  id: "settings.devices-tab",
  initial: "devices",
  states: DEVICES_TAB_STATES,
  transition(state, event): WeightStep<DevicesTabState> {
    switch (event.type) {
      case "select":
        return { state: (DEVICES_TAB_STATES as readonly string[]).includes(event.value) ? event.value : state };
      case "reset":
        return { state: "devices" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
