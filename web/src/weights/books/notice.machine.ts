// Books notice machine (issue #717, Keel-Weight cleanup).
// Pure module (`import type` only): one-line result notices (copy/export/save)
// are hidden/success/danger machine states; the notice text is a controller
// input and the copy/export effect runs through the injected port.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const NOTICE_STATES = ["hidden", "success", "danger"] as const;
export type NoticeState = (typeof NOTICE_STATES)[number];

export type NoticeEvent =
  | { readonly type: "facts"; readonly tone: "success" | "danger" | null }
  | { readonly type: "show-success" }
  | { readonly type: "show-danger" }
  | { readonly type: "hide" }
  | { readonly type: "export" };

export type NoticeEffect = "copy-export";

const accepted = (state: NoticeState, effects?: readonly WeightEffect<NoticeEffect>[]): WeightStep<NoticeState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

export function noticeStateOf(tone: "success" | "danger" | null): NoticeState {
  return tone === null ? "hidden" : tone;
}

export const machine: WeightMachine<NoticeState, NoticeEvent> = {
  id: "books.notice",
  initial: "hidden",
  states: NOTICE_STATES,
  transition(state, event): WeightStep<NoticeState> {
    switch (event.type) {
      case "facts":
        return accepted(noticeStateOf(event.tone));
      case "show-success":
        return accepted("success");
      case "show-danger":
        return accepted("danger");
      case "hide":
        return accepted("hidden");
      case "export":
        return accepted(state, [{ type: "copy-export" }]);
      default:
        return { state, error: "unknown-event" };
    }
  },
};
