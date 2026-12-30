// NoticeFeedMachine — a notice list's empty/items face (#717 misc lane).
// Used by the notification panel's recent history and the app toast stack;
// the list payload itself is a controller input, the visible face (empty
// explanation vs rows) is the machine state.
import type { WeightMachine, WeightStep } from "../types";

export const NOTICE_FEED_STATES = ["empty", "items"] as const;
export type NoticeFeedState = (typeof NOTICE_FEED_STATES)[number];

export interface NoticeFeedFacts {
  readonly count: number;
}

export type NoticeFeedEvent = { readonly type: "facts"; readonly facts: NoticeFeedFacts };

export function noticeFeedStateOf(facts: NoticeFeedFacts): NoticeFeedState {
  return facts.count === 0 ? "empty" : "items";
}

export const machine: WeightMachine<NoticeFeedState, NoticeFeedEvent> = {
  id: "books.notice-feed",
  initial: "empty",
  states: NOTICE_FEED_STATES,
  transition(state, event): WeightStep<NoticeFeedState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: noticeFeedStateOf(event.facts) };
  },
};
