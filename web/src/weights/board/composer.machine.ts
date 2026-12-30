// Board reply composer state machine (issue #717, Keel-Weight).
// Pure module (`import type` only): the reply box's own faces.
import type { WeightEffect, WeightMachine } from "../types";

export const BOARD_COMPOSER_STATES = [
  "disabled",
  "idle",
  "typing",
  "sending",
  "error",
  "stale",
] as const;
export type BoardComposerState = (typeof BOARD_COMPOSER_STATES)[number];

export interface BoardComposerFacts {
  readonly allowed: boolean;
  readonly readOnly: boolean;
  readonly stale: boolean;
  readonly sending: boolean;
  readonly error: boolean;
  readonly draft: string;
}

/** Derive the reply box's face from the live facts. */
export function composerStateOf(facts: BoardComposerFacts): BoardComposerState {
  if (facts.stale) return "stale";
  if (facts.readOnly || !facts.allowed) return "disabled";
  if (facts.sending) return "sending";
  if (facts.error) return "error";
  return facts.draft.trim() === "" ? "idle" : "typing";
}

export type BoardComposerEvent =
  | { readonly type: "ready"; readonly allowed: boolean; readonly stale: boolean }
  | { readonly type: "type"; readonly text: string }
  | { readonly type: "send" }
  | { readonly type: "sent" }
  | { readonly type: "failed" };

export type BoardComposerEffectType = "reply-send";

export const machine: WeightMachine<BoardComposerState, BoardComposerEvent> = {
  id: "board.composer",
  initial: "disabled",
  states: BOARD_COMPOSER_STATES,
  transition(state, event) {
    switch (event.type) {
      case "ready":
        if (event.stale) return { state: "stale" };
        if (!event.allowed) return { state: "disabled" };
        return { state: state === "typing" || state === "error" ? state : "idle" };
      case "type":
        if (state === "disabled" || state === "stale" || state === "sending") return { state, error: "composer-unavailable" };
        return { state: event.text.trim() === "" ? "idle" : "typing" };
      case "send":
        if (state !== "typing") return { state, error: state === "sending" ? "already-sending" : "empty-draft" };
        return { state: "sending", effects: [{ type: "reply-send" } as WeightEffect<BoardComposerEffectType>] };
      case "sent":
        if (state !== "sending") return { state, error: "not-sending" };
        return { state: "idle" };
      case "failed":
        if (state !== "sending") return { state, error: "not-sending" };
        return { state: "error" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
