// Pure state machine for the TurnErrorBanner Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type TurnErrorBannerState = 'hidden' | 'shown' | 'detail-open';

export type TurnErrorBannerEvent = { readonly type: "facts"; readonly visible: boolean, readonly detailOpen: boolean } | { readonly type: "toggle-detail" } | { readonly type: "dismiss" };

export const machine: WeightMachine<TurnErrorBannerState, TurnErrorBannerEvent> = {
  id: "workspace-chat.turn-error-banner",
  initial: "hidden",
  states: ['hidden', 'shown', 'detail-open'],
  transition(state, event) {
    if (event.type === "dismiss") return { state: "hidden" };
    if (event.type === "toggle-detail") {
      if (state === "hidden") return { state, error: "hidden" };
      return { state: state === "detail-open" ? "shown" : "detail-open" };
    }
    if (event.type === "facts") {
      if (!event.visible) return { state: "hidden" };
      return { state: event.detailOpen ? "detail-open" : "shown" };
    }
    return { state, error: "unknown-event" };
  },
};
