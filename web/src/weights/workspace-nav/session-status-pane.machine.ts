// Session status pane phase (#717, Keel-Weight): empty / ready / plugins-* /
// deliverables-* / preview-open. Pure state machine; the store keeps plugin
// and deliverables reads.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const STATUS_PANE_STATES = [
  "empty",
  "ready",
  "plugins-loading",
  "plugins-denied",
  "plugins-error",
  "deliverables-loading",
  "deliverables-denied",
  "deliverables-error",
  "deliverables-empty",
  "preview-open",
] as const;
export type StatusPaneState = (typeof STATUS_PANE_STATES)[number];

export type PluginsPhase = "idle" | "loading" | "ready" | "denied" | "error";
export type DeliverablesPhase = "unavailable" | "loading" | "ready" | "denied" | "error" | "empty";

export interface StatusPaneFacts {
  readonly activeSessionId: string | null;
  readonly pluginsPhase: PluginsPhase;
  readonly deliverablesPhase: DeliverablesPhase;
  readonly previewOpen: boolean;
}

export function statusPaneStateOf(facts: StatusPaneFacts): StatusPaneState {
  if (facts.activeSessionId === null) return "empty";
  if (facts.previewOpen) return "preview-open";
  if (facts.deliverablesPhase === "loading") return "deliverables-loading";
  if (facts.deliverablesPhase === "denied") return "deliverables-denied";
  if (facts.deliverablesPhase === "error") return "deliverables-error";
  if (facts.deliverablesPhase === "empty") return "deliverables-empty";
  if (facts.pluginsPhase === "loading") return "plugins-loading";
  if (facts.pluginsPhase === "denied") return "plugins-denied";
  if (facts.pluginsPhase === "error") return "plugins-error";
  return "ready";
}

export type StatusPaneEvent =
  | { readonly type: "facts"; readonly facts: StatusPaneFacts }
  | { readonly type: "session-activated"; readonly sessionId: string }
  | { readonly type: "plugins-retry" }
  | { readonly type: "refresh-deliverables" }
  | { readonly type: "preview-open"; readonly path: string }
  | { readonly type: "preview-close" };

export type StatusPaneEffectType =
  | "load-plugins"
  | "ensure-deliverables"
  | "open-preview"
  | "close-preview"
  | "refresh-deliverables";

const accepted = (state: StatusPaneState, effects?: readonly WeightEffect<StatusPaneEffectType>[]): WeightStep<StatusPaneState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: StatusPaneState, error: string): WeightStep<StatusPaneState> => ({ state, error });

export const machine: WeightMachine<StatusPaneState, StatusPaneEvent> = {
  id: "workspace-nav.session-status-pane",
  initial: "empty",
  states: STATUS_PANE_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(statusPaneStateOf(event.facts));
      case "session-activated":
        if (!event.sessionId) return rejected(state, "missing-session");
        return accepted(state, [
          { type: "load-plugins", detail: "session" },
          { type: "ensure-deliverables", detail: event.sessionId },
        ]);
      case "plugins-retry":
        if (state === "empty") return rejected(state, "empty");
        return accepted(state, [{ type: "load-plugins", detail: "retry" }]);
      case "refresh-deliverables":
        if (state === "empty") return rejected(state, "empty");
        return accepted(state, [{ type: "refresh-deliverables" }]);
      case "preview-open":
        if (state === "empty") return rejected(state, "empty");
        if (!event.path) return rejected(state, "missing-path");
        return accepted("preview-open", [{ type: "open-preview", detail: event.path }]);
      case "preview-close":
        if (state !== "preview-open") return rejected(state, "not-preview-open");
        return accepted("ready", [{ type: "close-preview" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
