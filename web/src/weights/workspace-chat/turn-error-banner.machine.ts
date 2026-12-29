// Pure state machine for the TurnErrorBanner Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { WeightMachine } from "../types";

export type TurnErrorBannerState = "hidden" | "shown" | "detail-open";

export interface TurnErrorBannerFacts {
  readonly visible: boolean;
  readonly detailOpen: boolean;
}

export type TurnErrorBannerEvent =
  | { readonly type: "facts"; readonly facts: TurnErrorBannerFacts }
  | { readonly type: "toggle-detail" }
  | { readonly type: "dismiss" };

export function turnErrorBannerStateOf(facts: TurnErrorBannerFacts): TurnErrorBannerState {
  if (!facts.visible) return "hidden";
  return facts.detailOpen ? "detail-open" : "shown";
}

export const machine: WeightMachine<TurnErrorBannerState, TurnErrorBannerEvent> = {
  id: "workspace-chat.turn-error-banner",
  initial: "hidden",
  states: ["hidden", "shown", "detail-open"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: turnErrorBannerStateOf(event.facts) };
      case "dismiss":
        return { state: "hidden" };
      case "toggle-detail":
        if (state === "hidden") return { state, error: "hidden" };
        return { state: turnErrorBannerStateOf({ visible: true, detailOpen: state !== "detail-open" }) };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
