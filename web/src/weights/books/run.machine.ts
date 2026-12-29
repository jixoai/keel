// RunMachine — the team run page's loading / permission / error / empty /
// partial (gaps) / success states (#717).
import type { WeightMachine, WeightStep } from "../types";

export const RUN_STATES = ["loading", "permission", "error", "empty", "partial", "success"] as const;
export type RunState = (typeof RUN_STATES)[number];

export type RunError = "none" | "forbidden" | "other";

export interface RunFacts {
  readonly hasRun: boolean;
  readonly error: RunError;
  readonly empty: boolean;
  readonly gaps: number;
}

export type RunEvent = { readonly type: "facts"; readonly facts: RunFacts };

export function runStateOf(facts: RunFacts): RunState {
  if (facts.error === "forbidden") return "permission";
  if (facts.error === "other") return "error";
  // No projection yet (first read in flight or not started) is the loading face.
  if (!facts.hasRun) return "loading";
  if (facts.empty) return "empty";
  if (facts.gaps > 0) return "partial";
  return "success";
}

export const machine: WeightMachine<RunState, RunEvent> = {
  id: "books.run",
  initial: "loading",
  states: RUN_STATES,
  transition(state, event): WeightStep<RunState> {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: runStateOf(event.facts) };
  },
};
