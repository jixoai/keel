// Pure state machine for the composer dock's session access-mode control
// (change keel-composer-model-context-access, #745).
// `import type` only: no nsh, kit or store values.
//
// The control reads the server-persisted access mode (`ask` | `auto` | `full`)
// from the open-session read and writes it through
// `PATCH /v1/sessions/{id}/access-mode`. Its state says what the control can
// honestly show: loading, an editable mode, a save in flight, a failed save
// that kept the previous value, a read-only account, or a deployment that does
// not carry the route.
import type { WeightMachine } from "../types";

export type SessionAccessMode = "ask" | "auto" | "full";

export type ComposerAccessModeState = "loading" | "editable" | "saving" | "error" | "unsupported" | "readonly";

export interface ComposerAccessModeFacts {
  /** The server's persisted mode; null/undefined = the open-session read has
   * not delivered it (or the deployment does not provide the field). */
  readonly mode?: SessionAccessMode | null;
  /** The open-session read is still in flight. */
  readonly loading: boolean;
  /** The transport exposes no access-mode route (old deployment). */
  readonly unsupported: boolean;
  /** The account holds no `session.write` (read-only face). */
  readonly readOnly: boolean;
  /** A write is in flight. */
  readonly saving: boolean;
  /** The last write's refusal message, when it failed. */
  readonly error?: string;
  /** The open-session read failed (network/5xx): a retryable error face,
   * distinct from a deployment that answered without the field. */
  readonly loadError?: string | null;
}

export type ComposerAccessModeEvent =
  | { readonly type: "facts"; readonly facts: ComposerAccessModeFacts }
  | { readonly type: "select"; readonly mode: SessionAccessMode }
  | { readonly type: "retry" };

export type ComposerAccessModeEffectType = "save-access-mode" | "retry-load";

export function composerAccessModeStateOf(facts: ComposerAccessModeFacts): ComposerAccessModeState {
  if (facts.unsupported) return "unsupported";
  if (facts.readOnly) return "readonly";
  if (facts.saving) return "saving";
  if (facts.error || facts.loadError) return "error";
  if (facts.loading) return "loading";
  // The open-session read answered without a mode: this deployment does not
  // carry the field, so the control honestly reports unsupported.
  if (!facts.mode) return "unsupported";
  return "editable";
}

/** The three choices the control offers, in Owner #745's words. The ids are the
 * wire vocabulary; labels/descriptions are localized at the component. */
export const ACCESS_MODE_OPTIONS: readonly SessionAccessMode[] = ["full", "auto", "ask"];

export const machine: WeightMachine<ComposerAccessModeState, ComposerAccessModeEvent> = {
  id: "workspace-chat.composer-access-mode",
  initial: "loading",
  states: ["loading", "editable", "saving", "error", "unsupported", "readonly"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return { state: composerAccessModeStateOf(event.facts) };
      case "select": {
        if (state !== "editable" && state !== "error") return { state, error: "not-editable" };
        return { state, effects: [{ type: "save-access-mode", detail: event.mode }] };
      }
      case "retry":
        if (state !== "error") return { state, error: "not-error" };
        return { state, effects: [{ type: "retry-load" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
