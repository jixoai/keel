// Pure state machine for the composer dock's context-capacity readout
// (change keel-composer-model-context-access, #745).
// `import type` only: no nsh, kit or store values.
//
// The readout joins two real facts: the session's latest context-token usage
// (the latest run's `runSummary.contextTokens`, else the latest completed
// answer's own usage context tokens) and the effective model's declared
// `contextWindow`. Either may be unknown; the state names what the readout can
// honestly show. No state ever invents a number.
import type { WeightMachine } from "../types";

export type ComposerContextState = "loading" | "known" | "unknown";

export interface ComposerContextFacts {
  /** The session's latest context-token count; undefined = unknown. */
  readonly usedTokens?: number;
  /** The effective model's declared context window; undefined = undeclared. */
  readonly contextWindow?: number;
  /** The model registry / session read has not answered yet. */
  readonly loading: boolean;
}

export type ComposerContextEvent = { readonly type: "facts"; readonly facts: ComposerContextFacts };

export function composerContextStateOf(facts: ComposerContextFacts): ComposerContextState {
  if (facts.loading) return "loading";
  const used = facts.usedTokens;
  const window = facts.contextWindow;
  if (typeof used === "number" && Number.isFinite(used) && used > 0 && typeof window === "number" && window > 0) {
    return "known";
  }
  return "unknown";
}

/** The used/window/remaining/percentage facts of a `known` readout. Values are
 * clamped for display only: the meter never paints over 100% or a negative
 * remaining. */
export interface ComposerContextMeter {
  readonly used: number;
  readonly window: number;
  readonly remaining: number;
  /** 0..1 fraction for the Progress meter. */
  readonly ratio: number;
  /** Rounded 0..100 percentage. */
  readonly percent: number;
}

export function composerContextMeter(facts: ComposerContextFacts): ComposerContextMeter | undefined {
  if (composerContextStateOf(facts) !== "known") return undefined;
  const used = facts.usedTokens as number;
  const window = facts.contextWindow as number;
  const ratio = Math.min(1, Math.max(0, used / window));
  return {
    used,
    window,
    remaining: Math.max(0, window - used),
    ratio,
    percent: Math.round(ratio * 100),
  };
}

/** One turn's structural shape for the usage derivation (no store value). */
export interface ComposerContextTurnLike {
  readonly runSummary?: { readonly contextTokens?: number };
  readonly workSegments?: ReadonlyArray<{ readonly contextTokens?: number }>;
}

export interface ComposerContextViewLike {
  readonly turns?: ReadonlyArray<ComposerContextTurnLike>;
}

/** The latest known context-token count of a conversation: the newest turn
 * with a `runSummary.contextTokens` wins; within one turn a run summary beats
 * its segments; a turn without a run usage falls back to its latest completed
 * answer's usage tokens. Undefined when no turn carries usage yet. */
export function composerContextUsedTokens(view: ComposerContextViewLike | null | undefined): number | undefined {
  const turns = view?.turns;
  if (!turns) return undefined;
  for (let i = turns.length - 1; i >= 0; i -= 1) {
    const turn = turns[i];
    if (!turn) continue;
    const summary = turn.runSummary?.contextTokens;
    if (typeof summary === "number" && Number.isFinite(summary) && summary > 0) return summary;
    const segments = turn.workSegments;
    if (segments) {
      for (let j = segments.length - 1; j >= 0; j -= 1) {
        const tokens = segments[j]?.contextTokens;
        if (typeof tokens === "number" && Number.isFinite(tokens) && tokens > 0) return tokens;
      }
    }
  }
  return undefined;
}

export const machine: WeightMachine<ComposerContextState, ComposerContextEvent> = {
  id: "workspace-chat.composer-context",
  initial: "loading",
  states: ["loading", "known", "unknown"],
  transition(state, event) {
    if (event.type === "facts") return { state: composerContextStateOf(event.facts) };
    return { state, error: "unknown-event" };
  },
};
