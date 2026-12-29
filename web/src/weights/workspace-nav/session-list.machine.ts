// SessionList screen phase (#717, Keel-Weight): loading / ready / empty /
// search-empty / error / denied / refreshing. Pure state machine; the store
// keeps the rows and search hits.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const SESSION_LIST_STATES = ["loading", "ready", "empty", "search-empty", "error", "denied", "refreshing"] as const;
export type SessionListState = (typeof SESSION_LIST_STATES)[number];

export interface SessionListFacts {
  readonly loading: boolean;
  readonly error: boolean;
  /** The error is a session.read denial (403 / missing permission). */
  readonly denied: boolean;
  /** Rows after the source filter and local search. */
  readonly count: number;
  readonly query: string;
  readonly refreshing: boolean;
}

export function sessionListStateOf(facts: SessionListFacts): SessionListState {
  if (facts.loading) return "loading";
  if (facts.error) return facts.denied ? "denied" : "error";
  if (facts.count === 0) return facts.query.trim().length > 0 ? "search-empty" : "empty";
  if (facts.refreshing) return "refreshing";
  return "ready";
}

export type SessionListEvent =
  | { readonly type: "facts"; readonly facts: SessionListFacts }
  | { readonly type: "refresh-start" }
  | { readonly type: "refresh-end" }
  | { readonly type: "query-change"; readonly query: string }
  | { readonly type: "query-clear" }
  | { readonly type: "source-select"; readonly source: "all" | "mine" | "shared" };

export type SessionListEffectType = "search" | "clear-search" | "set-query" | "set-source" | "refresh";

const accepted = (state: SessionListState, effects?: readonly WeightEffect<SessionListEffectType>[]): WeightStep<SessionListState> =>
  effects && effects.length > 0 ? { state, effects } : { state };

const rejected = (state: SessionListState, error: string): WeightStep<SessionListState> => ({ state, error });

export const machine: WeightMachine<SessionListState, SessionListEvent> = {
  id: "workspace-nav.session-list",
  initial: "loading",
  states: SESSION_LIST_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(sessionListStateOf(event.facts));
      case "refresh-start":
        if (state === "loading") return rejected(state, "already-loading");
        return accepted(state, [{ type: "refresh" }]);
      case "refresh-end":
        if (state !== "refreshing") return rejected(state, "not-refreshing");
        return accepted("ready");
      case "query-change": {
        const effects: WeightEffect<SessionListEffectType>[] = [{ type: "set-query", detail: event.query }];
        if (event.query.trim().length >= 2) effects.push({ type: "search", detail: event.query.trim() });
        else effects.push({ type: "clear-search" });
        return accepted(state, effects);
      }
      case "query-clear":
        return accepted(state, [{ type: "set-query", detail: "" }, { type: "clear-search" }]);
      case "source-select":
        if (event.source !== "all" && event.source !== "mine" && event.source !== "shared") return rejected(state, "unknown-source");
        return accepted(state, [{ type: "set-source", detail: event.source }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
