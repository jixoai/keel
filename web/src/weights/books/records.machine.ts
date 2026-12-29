// RecordsPageMachine — the 记录 chapter's permission / loading / unavailable /
// error / empty / success states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const RECORDS_STATES = ["permission", "loading", "unavailable", "error", "empty", "success"] as const;
export type RecordsState = (typeof RECORDS_STATES)[number];

export interface RecordsFacts {
  readonly allowed: boolean;
  readonly forbidden: boolean;
  readonly unavailable: boolean;
  readonly loading: boolean;
  readonly hasError: boolean;
  readonly count: number;
}

export type RecordsEvent = { readonly type: "facts"; readonly facts: RecordsFacts };

export function recordsStateOf(facts: RecordsFacts): RecordsState {
  if (!facts.allowed || facts.forbidden) return "permission";
  if (facts.unavailable) return "unavailable";
  if (facts.loading && facts.count === 0) return "loading";
  if (facts.hasError) return "error";
  if (facts.count === 0) return "empty";
  return "success";
}

export const machine: WeightMachine<RecordsState, RecordsEvent> = {
  id: "books.records",
  initial: "loading",
  states: RECORDS_STATES,
  transition(state, event): WeightStep<RecordsState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: recordsStateOf(event.facts) };
  },
};
