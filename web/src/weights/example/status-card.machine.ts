// The example Weight's pure state machine: five states, six events, explicit
// accepted transitions and rejected-path codes. It imports only types — no
// `nsh`, no kit, no store — so `nsh test` and the composition lint can prove
// it stays pure. `status-card.tsx` consumes it through `../runtime`.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type StatusCardState = "ready" | "disabled" | "submitting" | "confirmed" | "failed";

export type StatusCardEvent =
  | { readonly type: "submit" }
  | { readonly type: "succeed" }
  | { readonly type: "fail" }
  | { readonly type: "reset" }
  | { readonly type: "disable" }
  | { readonly type: "enable" };

export type StatusCardEffect =
  | "submit-request"
  | "announce-confirmed"
  | "report-failure"
  | "clear-result"
  | "disable-card"
  | "enable-card";

const accepted = (
  state: StatusCardState,
  effects?: readonly WeightEffect<StatusCardEffect>[],
): WeightStep<StatusCardState> => (effects ? { state, effects } : { state });

const rejected = (state: StatusCardState, error: string): WeightStep<StatusCardState> => ({ state, error });

export const machine: WeightMachine<StatusCardState, StatusCardEvent> = {
  id: "example.status-card",
  initial: "ready",
  states: ["ready", "disabled", "submitting", "confirmed", "failed"],
  transition(state, event) {
    switch (event.type) {
      case "submit":
        if (state === "ready" || state === "failed") return accepted("submitting", [{ type: "submit-request" }]);
        if (state === "disabled") return rejected(state, "disabled");
        if (state === "submitting") return rejected(state, "already-submitting");
        return rejected(state, "already-confirmed");
      case "succeed":
        if (state === "submitting") return accepted("confirmed", [{ type: "announce-confirmed" }]);
        return rejected(state, "not-submitting");
      case "fail":
        if (state === "submitting") return accepted("failed", [{ type: "report-failure" }]);
        return rejected(state, "not-submitting");
      case "reset":
        if (state === "submitting") return rejected(state, "busy");
        if (state === "disabled") return rejected(state, "disabled");
        if (state === "ready") return accepted("ready");
        return accepted("ready", [{ type: "clear-result" }]);
      case "disable":
        if (state === "submitting") return rejected(state, "busy");
        if (state === "disabled") return rejected(state, "already-disabled");
        return accepted("disabled", [{ type: "disable-card" }]);
      case "enable":
        if (state === "disabled") return accepted("ready", [{ type: "enable-card" }]);
        return rejected(state, "not-disabled");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
