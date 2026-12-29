// SettingsShortcutsMachine — the read-only 快捷键 table (issue #717).
// Pure: `import type` only. One state: the table is always read-only.
import type { WeightMachine } from "../types";

export type ShortcutsState = "readonly";

export type ShortcutsEvent = { readonly type: "noop" };

export const machine: WeightMachine<ShortcutsState, ShortcutsEvent> = {
  id: "settings.shortcuts",
  initial: "readonly",
  states: ["readonly"],
  transition(state, event) {
    if (event.type === "noop") return { state };
    return { state, error: "unknown-event" };
  },
};
