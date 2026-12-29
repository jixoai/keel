// The runtime half of a Keel-Weight: pure helpers over a WeightMachine plus a
// signal-backed controller for components. The machine module stays pure
// (types.ts); this module is the only place a Weight touches NSH reactivity and
// it forwards emitted effects to the injected port. No UI imports here.
import { signal } from "nsh";
import type {
  WeightEffect,
  WeightMachine,
  WeightMeta,
  WeightPort,
  WeightStateId,
  WeightStep,
} from "./types";

/** A reactive Weight handle for a component: read `state()`, call `dispatch(event)`.
 * The component holds no parallel flags; everything comes from the machine. */
export type WeightController<State extends WeightStateId, Event> = {
  readonly state: () => State;
  /** The last transition's rejection/error code, or undefined when accepted. */
  readonly error: () => string | undefined;
  /** Drive one transition; exposed for tests and event handlers. */
  readonly dispatch: (event: Event) => WeightStep<State>;
};

/** Resolve one transition without mutating anything: the pure seam tests and
 * preview hosts call. */
export function stepWeight<State extends WeightStateId, Event>(
  machine: WeightMachine<State, Event>,
  state: State,
  event: Event,
): WeightStep<State> {
  return machine.transition(state, event);
}

/** Fold a sequence of events from `machine.initial` (or `from`), returning the
 * final state plus every rejected step. Table-driven tests and preview state
 * fixtures use this instead of re-implementing the loop. */
export function foldWeight<State extends WeightStateId, Event>(
  machine: WeightMachine<State, Event>,
  events: readonly Event[],
  from?: State,
): { readonly state: State; readonly rejected: readonly { readonly state: State; readonly error: string }[] } {
  let state = from ?? machine.initial;
  const rejected: { state: State; error: string }[] = [];
  for (const event of events) {
    const step = machine.transition(state, event);
    state = step.state;
    if (step.error !== undefined) rejected.push({ state, error: step.error });
  }
  return { state, rejected };
}

/** Hand the transition's effects to the injected port. Returns effect types
 * that had no handler, so a missing seam is observable (never swallowed). */
export function runWeightEffects(
  effects: readonly WeightEffect[] | undefined,
  port?: WeightPort,
): readonly string[] {
  const unhandled: string[] = [];
  for (const effect of effects ?? []) {
    const handler = port?.[effect.type];
    if (handler) handler(effect);
    else unhandled.push(effect.type);
  }
  return unhandled;
}

/** Create the component-facing controller for a machine. Effects are emitted
 * after the state is committed, through the port passed at the seam; with no
 * port, effects are reported as unhandled by `runWeightEffects` and ignored. */
export function createWeightController<State extends WeightStateId, Event>(
  machine: WeightMachine<State, Event>,
  port?: WeightPort,
): WeightController<State, Event> {
  const current = signal<State>(machine.initial);
  const lastError = signal<string | undefined>(undefined);
  const dispatch = (event: Event): WeightStep<State> => {
    const step = machine.transition(current(), event);
    current.set(step.state);
    lastError.set(step.error);
    runWeightEffects(step.effects, port);
    return step;
  };
  return {
    state: () => current(),
    error: () => lastError(),
    dispatch,
  };
}

/** Machine states the metadata does not map to a preview state. A Weight whose
 * `WeightMeta.states` misses a declared machine state cannot render that state
 * in ComponentsPreview; the contract test and preview host fail loudly on it. */
export function weightMetaMissingStates<State extends WeightStateId, Event>(
  meta: WeightMeta,
  machine: WeightMachine<State, Event>,
): State[] {
  return machine.states.filter((state) => meta.states[state] === undefined);
}

/** The preview states a Weight can show, in machine state order (uniq). */
export function weightMetaPreviewStates(meta: WeightMeta): string[] {
  return [...new Set(Object.values(meta.states))];
}
