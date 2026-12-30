// Settings inline notice face machine (issue #717 cleanup).
// Pure module (`import type` only): a one-line result notice is hidden, a
// success sentence or a failure sentence; the text is payload, the face is state.
import type { WeightMachine, WeightStep } from "../types";

export const SETTINGS_NOTICE_STATES = ["hidden", "success", "danger"] as const;
export type SettingsNoticeState = (typeof SETTINGS_NOTICE_STATES)[number];

export type SettingsNoticeTone = "success" | "danger";

export type SettingsNoticeEvent =
  | { readonly type: "facts"; readonly tone: SettingsNoticeTone | null }
  | { readonly type: "show"; readonly tone: SettingsNoticeTone }
  | { readonly type: "hide" };

export function settingsNoticeStateOf(tone: SettingsNoticeTone | null): SettingsNoticeState {
  return tone === null ? "hidden" : tone;
}

export const machine: WeightMachine<SettingsNoticeState, SettingsNoticeEvent> = {
  id: "settings.notice",
  initial: "hidden",
  states: SETTINGS_NOTICE_STATES,
  transition(state, event): WeightStep<SettingsNoticeState> {
    switch (event.type) {
      case "facts":
        return { state: settingsNoticeStateOf(event.tone) };
      case "show":
        return { state: event.tone };
      case "hide":
        return { state: "hidden" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
