// LoginScreenMachine — the auth gate's visible faces (#717 misc lane).
// Pure (`import type` only): the screen projects the store's auth stage/mode
// and its own controller inputs (submitting flag, form error) into `facts`.
// Every visible form face is a state, including per-form submitting and error
// faces, so the screen renders each form and its in-flight/refused face from
// `controller.state()` alone.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export const LOGIN_STATES = [
  "checking",
  "offline",
  "idle",
  "local-entry",
  "required",
  "required-submitting",
  "required-error",
  "bootstrap",
  "bootstrap-submitting",
  "bootstrap-error",
  "must-change",
  "must-change-submitting",
  "must-change-error",
  "local-submitting",
  "local-error",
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

const formState = (form: Exclude<LoginForm, "local"> | "local-entry"): LoginState =>
  form === "local-entry" ? "local-entry" : form;
const submittingState = (form: LoginForm): LoginState =>
  form === "bootstrap"
    ? "bootstrap-submitting"
    : form === "must-change"
      ? "must-change-submitting"
      : form === "local"
        ? "local-submitting"
        : "required-submitting";
const errorState = (form: LoginForm): LoginState =>
  form === "bootstrap"
    ? "bootstrap-error"
    : form === "must-change"
      ? "must-change-error"
      : form === "local"
        ? "local-error"
        : "required-error";

/** The base form face the facts select, before the submitting/error overlay. */
export function loginFormOf(facts: LoginFacts): LoginForm | "idle" | "checking" | "offline" {
  if (facts.mode === "checking" || (facts.stage === "unknown" && facts.mode !== "offline")) return "checking";
  if (facts.mode === "offline") return "offline";
  if (facts.stage === "bootstrap") return "bootstrap";
  if (facts.stage === "must-change") return "must-change";
  if (facts.stage === "required") return facts.localEntry ? "local" : "required";
  return "idle";
}

export function loginStateOf(facts: LoginFacts): LoginState {
  const base = loginFormOf(facts);
  if (base === "checking" || base === "offline" || base === "idle") return base;
  if (facts.submitting) return submittingState(base);
  if (facts.error) return errorState(base);
  return base === "local" ? "local-entry" : formState(base);
}

/** The form a state renders (null on checking/offline/idle). */
export function loginStateFormOf(state: LoginState): LoginForm | null {
  if (state.startsWith("local")) return "local";
  if (state.startsWith("required")) return "required";
  if (state.startsWith("bootstrap")) return "bootstrap";
  if (state.startsWith("must-change")) return "must-change";
  return null;
}

const accepted = (state: LoginState, effects?: readonly WeightEffect<LoginEffect>[]): WeightStep<LoginState> =>
  effects && effects.length > 0 ? { state, effects } : { state };
const rejected = (state: LoginState, error: string): WeightStep<LoginState> => ({ state, error });

/** The faces a form's submit may start from (the error face is the retry of
 * whichever form is visible; the caller passes the form). */
function submitAllowed(state: LoginState, form: LoginForm): boolean {
  if (state === "checking" || state === "offline" || state === "idle") return false;
  if (state.endsWith("-submitting")) return false;
  // Local mode renders both the passwordless entry and the credential form
  // side by side: whichever button is pressed may submit from any local face
  // (entry, or the refused/retry face of the credential form).
  if (state === "local-entry" || state === "local-submitting" || state === "local-error") {
    return form === "local" || form === "required";
  }
  return state === form || state === errorState(form);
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
        if (state.endsWith("-submitting")) return rejected(state, "already-submitting");
        if (!submitAllowed(state, event.form)) return rejected(state, "wrong-form");
        return accepted(submittingState(event.form), [{ type: "run-submit", detail: event.form }]);
      }
      default:
        return rejected(state, "unknown-event");
    }
  },
};
