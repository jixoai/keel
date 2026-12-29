// Pure state machine for the TurnRow Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { TurnStatus, TurnView } from "../../data/contract";
import type { WeightMachine } from "../types";

export type TurnRowState = "synthetic" | "waiting" | "streaming" | "running" | "interrupted" | "failed" | "completed";

export interface TurnRowFacts {
  readonly status: TurnStatus;
  readonly visibleInputCount: number;
  readonly maintenanceOnly: boolean;
  readonly isLastRunning: boolean;
  readonly waiting: boolean;
  readonly hasPartial: boolean;
}

export type TurnRowEvent = { readonly type: "facts"; readonly facts: TurnRowFacts };

export function turnRowStateOf(facts: TurnRowFacts): TurnRowState {
  if (facts.visibleInputCount === 0 && facts.maintenanceOnly) return "synthetic";
  if (facts.status === "running" || facts.status === "settling") {
    if (facts.waiting) return "waiting";
    if (facts.isLastRunning && facts.status === "running" && facts.hasPartial) return "streaming";
    return "running";
  }
  if (facts.status === "interrupted") return "interrupted";
  if (facts.status === "failed") return "failed";
  return "completed";
}

/** The turn's partial text belongs in the last work segment when one exists. */
export function turnStreamPosition(state: TurnRowState, facts: { hasSegments: boolean }): "none" | "float" | "segment" {
  if (state !== "streaming") return "none";
  return facts.hasSegments ? "segment" : "float";
}

export function turnFactsOf(
  turn: TurnView,
  opts: { isLastRunning: boolean; waiting: boolean; partialText: string | undefined },
): TurnRowFacts {
  return {
    status: turn.status,
    visibleInputCount: turn.visibleInputs.length,
    maintenanceOnly: turn.workSegments.every(
      (segment) => !segment.assistantText && !segment.assistantThinking && segment.toolCalls.length === 0,
    ),
    isLastRunning: opts.isLastRunning,
    waiting: opts.waiting,
    hasPartial: !!opts.partialText,
  };
}

export const machine: WeightMachine<TurnRowState, TurnRowEvent> = {
  id: "workspace-chat.turn-row",
  initial: "completed",
  states: ["synthetic", "waiting", "streaming", "running", "interrupted", "failed", "completed"],
  transition(state, event) {
    if (event.type !== "facts") return { state, error: "unknown-event" };
    return { state: turnRowStateOf(event.facts) };
  },
};
