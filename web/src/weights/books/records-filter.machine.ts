// Records phone filter sheet machine (issue #717, Keel-Weight cleanup): the
// bottom sheet's closed/kind/result faces are machine states.
import type { WeightMachine, WeightStep } from "../types";

export const RECORDS_FILTER_STATES = ["closed", "kind", "result"] as const;
export type RecordsFilterState = (typeof RECORDS_FILTER_STATES)[number];

export type RecordsFilterEvent = { readonly type: "set"; readonly value: "kind" | "result" | null };

export const machine: WeightMachine<RecordsFilterState, RecordsFilterEvent> = {
  id: "books.records-filter",
  initial: "closed",
  states: RECORDS_FILTER_STATES,
  transition(state, event): WeightStep<RecordsFilterState> {
    if (event.type !== "set") return { state, error: "unknown-event" };
    if (event.value === "kind" || event.value === "result") return { state: event.value };
    if (event.value === null) return { state: "closed" };
    return { state, error: "unknown-filter" };
  },
};
