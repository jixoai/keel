// LoginScreenMachine — the auth gate's visible face (#717 misc lane).
// Pure (`import type` only): the screen projects the store's auth stage/mode
// and its own controller inputs (submitting flag, form error) into `facts`.
// States are the visible faces: checking (boot probe) / offline (no live
// service) / idle (no credential form, e.g. already authenticated harness) /
// local-entry (required + the explicit local-admin entry) / required /
// bootstrap (no accounts yet: the one-time setup form) / must-change (the
// temporary password must be replaced) / submitting / error.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const LOGIN_STATES = [
  "checking",
  "offline",
  "idle",
  "local-entry",
  "required",
  "bootstrap",
  "must-change",
  "submitting",
  "error",
] as const;
export type LoginState = (typeof LOGIN_STATES)[number];

export type LoginForm = "required" | "local" | "bootstrap" | "must-change";

export interface LoginFacts {
  readonly mode: "checking" | "http" | "offline";
  readonly stage: "unknown" | "ok" | "required" | "bootstrap" | "must-change";
  readonly localEntry: boolean;
  readonly submitting: boolean;
  readonly error: boolean;
}

export type LoginEvent =
  | { readonly type: "facts"; readonly facts: LoginFacts }
  | { readonly type: "submit"; readonly form: LoginForm };

export type LoginEffect = "run-submit";

export function loginStateOf(facts: LoginFacts): LoginState {
  if (facts.mode === "checking" || (facts.stage === "unknown" && facts.mode !== "offline")) return "checking";
  if (facts.mode === "offline") return "offline";
  if (facts.submitting) return "submitting";
  if (facts.error) return "error";
  if (facts.stage === "bootstrap") return "bootstrap";
  if (facts.stage === "must-change") return "must-change";
  if (facts.stage === "required") return facts.localEntry ? "local-entry" : "required";
  return "idle";
}

const accepted = (state: LoginState, effects?: readonly WeightEffect<LoginEffect>[]): WeightStep<LoginState> =>
  effects && effects.length > 0 ? { state, effects } : { state };
const rejected = (state: LoginState, error: string): WeightStep<LoginState> => ({ state, error });

/** The faces a form's submit may start from (the error face is the retry of
 * whichever form is visible; the caller passes the form). */
function submitAllowed(state: LoginState, form: LoginForm): boolean {
  if (state === "checking" || state === "offline" || state === "idle") return false;
  if (state === "submitting") return false;
  if (state === "error") return true;
  if (form === "required") return state === "required" || state === "local-entry";
  if (form === "local") return state === "local-entry";
  if (form === "bootstrap") return state === "bootstrap";
  return state === "must-change";
}

export const machine: WeightMachine<LoginState, LoginEvent> = {
  id: "books.login",
  initial: "checking",
  states: LOGIN_STATES,
  transition(state, event): WeightStep<LoginState> {
    switch (event.type) {
      case "facts":
        return accepted(loginStateOf(event.facts));
      case "submit": {
        if (state === "checking" || state === "offline" || state === "idle") return rejected(state, "not-ready");
        if (state === "submitting") return rejected(state, "already-submitting");
        if (!submitAllowed(state, event.form)) return rejected(state, "wrong-form");
        return accepted("submitting", [{ type: "run-submit", detail: event.form }]);
      }
      default:
        return rejected(state, "unknown-event");
    }
  },
};
