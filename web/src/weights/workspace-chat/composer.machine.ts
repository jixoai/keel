// Pure state machine for the Composer Keel-Weight (issue #717).
// `import type` only: no nsh, kit or store values.
import type { Delivery } from "../../data/contract";
import type { WeightMachine } from "../types";

export type ComposerState =
  | "disabled"
  | "stopping"
  | "sending"
  | "busy-guide"
  | "busy-queue"
  | "idle-ready"
  | "idle-empty";

export interface ComposerFacts {
  readonly enabled: boolean;
  readonly send: boolean;
  readonly readOnly: boolean;
  readonly busy: boolean;
  readonly stopping: boolean;
  readonly sending: boolean;
  readonly commandSubmitting: boolean;
  readonly hasContent: boolean;
  readonly guide: boolean;
  readonly mode: Delivery;
}

export type ComposerEvent =
  | { readonly type: "facts"; readonly facts: ComposerFacts }
  | { readonly type: "mode"; readonly mode: Delivery }
  | { readonly type: "submit" }
  | { readonly type: "stop" };

export type ComposerEffectType = "set-mode" | "submit" | "stop";

export function composerStateOf(facts: ComposerFacts): ComposerState {
  if (!facts.enabled || !facts.send || facts.readOnly) return "disabled";
  if (facts.stopping) return "stopping";
  if (facts.sending || facts.commandSubmitting) return "sending";
  if (facts.busy) return facts.guide && facts.mode === "guide" ? "busy-guide" : "busy-queue";
  return facts.hasContent ? "idle-ready" : "idle-empty";
}

/** Effective delivery mode: guide applies only while a run is active and the
 * host offers the guide tab; an idle session always sends queue. */
export function composerEffectiveMode(facts: Pick<ComposerFacts, "busy" | "guide" | "mode">): Delivery {
  return facts.busy && facts.guide ? facts.mode : "queue";
}

export function composerCanSend(facts: ComposerFacts): boolean {
  const state = composerStateOf(facts);
  return facts.hasContent && facts.enabled && facts.send && !facts.readOnly && state !== "sending" && state !== "stopping";
}

/** The placeholder face key, derived from the machine state alone. */
export function composerPlaceholderKey(state: ComposerState, narrow: boolean, custom: string | undefined): string {
  if (custom) return "custom";
  switch (state) {
    case "stopping":
      return narrow ? "stoppingNarrow" : "stopping";
    case "busy-guide":
      return narrow ? "guideNarrow" : "guide";
    case "busy-queue":
      return narrow ? "queueNarrow" : "queue";
    default:
      return "idle";
  }
}

/** The toolbar hint key, derived from the machine state alone. */
export function composerHintKey(state: ComposerState): string {
  switch (state) {
    case "stopping":
      return "stopping";
    case "busy-guide":
      return "guide";
    case "busy-queue":
      return "queue";
    default:
      return "idle";
  }
}

export const machine: WeightMachine<ComposerState, ComposerEvent> = {
  id: "workspace-chat.composer",
  initial: "idle-empty",
  states: ["disabled", "stopping", "sending", "busy-guide", "busy-queue", "idle-ready", "idle-empty"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: composerStateOf(event.facts) };
      case "mode":
        return { state, effects: [{ type: "set-mode", detail: event.mode }] };
      case "submit":
        if (state !== "idle-ready" && state !== "busy-queue" && state !== "busy-guide") {
          return { state, error: "cannot-submit" };
        }
        return { state, effects: [{ type: "submit" }] };
      case "stop":
        if (state !== "busy-queue" && state !== "busy-guide") return { state, error: "cannot-stop" };
        return { state, effects: [{ type: "stop" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
