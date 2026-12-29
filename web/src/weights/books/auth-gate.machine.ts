// AuthGateMachine — the outer gate's web-login vs native administrator faces (#717).
import type { WeightMachine, WeightStep } from "../types";

export const AUTH_GATE_STATES = [
  "web-login",
  "native-checking",
  "native-offline",
  "native-unavailable",
] as const;
export type AuthGateState = (typeof AUTH_GATE_STATES)[number];

export interface AuthGateFacts {
  readonly nativeShell: boolean;
  readonly mode: "checking" | "http" | "offline" | string;
  readonly auth: string;
}

export type AuthGateEvent =
  | { readonly type: "facts"; readonly facts: AuthGateFacts }
  | { readonly type: "retry" };

export type AuthGateEffect = { readonly type: "reconnect" };

export function authGateStateOf(facts: AuthGateFacts): AuthGateState {
  if (!facts.nativeShell) return "web-login";
  if (facts.mode === "checking" || (facts.auth === "unknown" && facts.mode !== "offline")) return "native-checking";
  if (facts.mode === "offline") return "native-offline";
  return "native-unavailable";
}

export const machine: WeightMachine<AuthGateState, AuthGateEvent> = {
  id: "books.auth-gate",
  // First paint on the native gate is the checking face (the component is
  // mounted only inside the native shell); `web-login` is reached by facts.
  initial: "native-checking",
  states: AUTH_GATE_STATES,
  transition(state, event): WeightStep<AuthGateState> {
    switch (event.type) {
      case "facts":
        return { state: authGateStateOf(event.facts) };
      case "retry":
        if (state === "native-checking" || state === "web-login") return { state, error: "not-retryable" };
        return { state, effects: [{ type: "reconnect" }] };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
