// WorkNavigation column phase — pure state machine (#717, Keel-Weight).
// Imports only types (no nsh, no kit, no store): the screen projects live facts
// into `stateOf()` and dispatches events; effects leave through the injected
// port (see ../runtime.ts). One Weight face per declared state.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const WORK_NAVIGATION_STATES = ["denied", "loading", "unavailable", "error", "empty", "ready"] as const;
export type WorkNavigationState = (typeof WORK_NAVIGATION_STATES)[number];

export interface WorkNavigationFacts {
  /** The account may read this mode's surface (session.read / bot.read / project.read). */
  readonly allowed: boolean;
  /** The transport cannot serve this surface (Projects without WorkApi). */
  readonly unavailable: boolean;
  /** A read failed; the error face is the authority. */
  readonly error: boolean;
  /** The read is in flight (or the first read has not resolved yet). */
  readonly loading: boolean;
  /** Rows in the current mode (pinned rows included only for sessions/ready). */
  readonly count: number;
}

/** Derive the column's visible phase from the live facts. Order matters:
 * permission wins over transport, transport over failure, failure over loading. */
export function workNavigationStateOf(facts: WorkNavigationFacts): WorkNavigationState {
  if (!facts.allowed) return "denied";
  if (facts.unavailable) return "unavailable";
  if (facts.error) return "error";
  if (facts.loading) return "loading";
  if (facts.count === 0) return "empty";
  return "ready";
}

export type WorkNavigationEvent =
  | { readonly type: "facts"; readonly facts: WorkNavigationFacts }
  | { readonly type: "mode-select"; readonly mode: "bots" | "projects" | "sessions" }
  | { readonly type: "query-change"; readonly query: string }
  | { readonly type: "query-clear" }
  | { readonly type: "sandbox-open"; readonly projectId: string }
  | { readonly type: "sandbox-close" }
  | { readonly type: "active-sync"; readonly sessionId: string | null };

export type WorkNavigationEffectType =
  | "persist-mode"
  | "clear-selection"
  | "ensure-data"
  | "set-query"
  | "search"
  | "clear-search"
  | "open-sandbox"
  | "close-sandbox"
  | "sync-active";

const accepted = (state: WorkNavigationState, effects?: readonly WeightEffect<WorkNavigationEffectType>[]): WeightStep<WorkNavigationState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: WorkNavigationState, error: string): WeightStep<WorkNavigationState> => ({ state, error });

export const machine: WeightMachine<WorkNavigationState, WorkNavigationEvent> = {
  id: "workspace-nav.work-navigation",
  initial: "loading",
  states: WORK_NAVIGATION_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(workNavigationStateOf(event.facts));
      case "mode-select":
        if (event.mode !== "bots" && event.mode !== "projects" && event.mode !== "sessions") return rejected(state, "unknown-mode");
        return accepted(state, [
          { type: "persist-mode", detail: event.mode },
          { type: "clear-selection" },
          { type: "ensure-data", detail: event.mode },
        ]);
      case "query-change": {
        const trimmed = event.query.trim();
        if (trimmed.length < 2) return accepted(state, [{ type: "set-query", detail: event.query }, { type: "clear-search" }]);
        return accepted(state, [{ type: "set-query", detail: event.query }, { type: "search", detail: trimmed }]);
      }
      case "query-clear":
        return accepted(state, [{ type: "set-query", detail: "" }, { type: "clear-search" }]);
      case "sandbox-open":
        return event.projectId ? accepted(state, [{ type: "open-sandbox", detail: event.projectId }]) : rejected(state, "missing-project");
      case "sandbox-close":
        return accepted(state, [{ type: "close-sandbox" }]);
      case "active-sync":
        return accepted(state, [{ type: "sync-active", detail: event.sessionId ?? "" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
