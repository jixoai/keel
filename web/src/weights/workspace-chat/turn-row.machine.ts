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

/** How the streaming partial relates to the last segment's committed text.
 *
 * The live preview is an overlay, never a second copy of the settled body:
 *
 *   - "none": no partial (or only whitespace) — the committed text is the
 *     whole answer;
 *   - "duplicate": the partial equals the committed segment text (a resumed
 *     preview or a stale frame replaying the committed body). Rendering both
 *     painted the same paragraph twice — once plain, once with the streaming
 *     caret (Owner #759). The committed paragraph renders once;
 *   - "extend": the partial continues the committed text (starts with it), so
 *     the preview already contains the settled body; only the preview renders
 *     (the committed block is suppressed);
 *   - "preview": a genuinely new step's text follows the committed steps (a
 *     multi-step tool turn), so it renders after the settled text.
 */
export function turnStreamPreview(
  partialText: string | undefined,
  committedText: string | undefined,
): "none" | "duplicate" | "extend" | "preview" {
  const partial = (partialText ?? "").trim();
  if (!partial) return "none";
  const committed = (committedText ?? "").trim();
  if (committed === "") return "preview";
  if (committed === partial) return "duplicate";
  if (committed.startsWith(partial) || partial.startsWith(committed)) return "extend";
  return "preview";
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
