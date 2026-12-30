// The runtime half of a Keel-Weight: pure helpers over a WeightMachine plus a
// signal-backed controller for components. The machine module stays pure
// (types.ts); this module is the only place a Weight touches NSH reactivity and
// it forwards emitted effects to the injected port. No UI imports here.
import { signal, untracked } from "nsh";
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
    // An action reads the current state untracked: calling it from an effect
    // must not subscribe that effect to the state it writes.
    const step = machine.transition(untracked(() => current()), event);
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


/** A signal-backed controller input cell: `fn()` reads, `fn.set(value)` writes,
 * `fn.update(fn)` maps, `fn.get()` reads explicitly. Controller inputs are
 * *values, not machine states* (drafts, measured widths, payload records): the
 * visible face is derived by the Weight's pure machine and the input lives on
 * the domain runtime seam (docs/UI-COMPOSITION.md §3). */
export type WeightCell<T> = (() => T) & {
  readonly get: () => T;
  readonly set: (value: T) => void;
  readonly update: (updater: (value: T) => T) => void;
};

export function createWeightInput<T>(initial: T): WeightCell<T> {
  const current = signal<T>(initial);
  const read = (() => current()) as WeightCell<T>;
  return Object.assign(read, {
    get: () => untracked(() => current()),
    set: (value: T) => current.set(value),
    // Read the previous value untracked: native `Signal.update` does the same,
    // so an effect that updates a cell it wrote does not subscribe to it.
    update: (updater: (value: T) => T) => current.set(untracked(() => updater(current()))),
  });
}

/** Attach a setter to a getter (the callable store shape existing screens use
 * for their controls: `value()` reads, `value.set(v)` dispatches a transition). */
export function attachSet<T>(get: () => T, set: (value: T) => void): (() => T) & { readonly set: (value: T) => void } {
  return Object.assign(() => get(), { set });
}

/** A controller whose state is derived from live facts: `state()` returns the
 * state derived from the facts getter; `dispatch` runs the pure transition from
 * the derived state, records the rejection code and hands effects to the
 * injected port. Screens/Weights read `controller.state()` for rendering, so
 * the machine stays the single render authority. */
export type DerivedWeightController<State extends WeightStateId, Event> = {
  readonly state: () => State;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Event) => WeightStep<State>;
};

export function createDerivedWeightController<State extends WeightStateId, Event>(
  machine: WeightMachine<State, Event>,
  read: () => State,
  port?: WeightPort,
): DerivedWeightController<State, Event> {
  const lastError = signal<string | undefined>(undefined);
  const dispatch = (event: Event): WeightStep<State> => {
    const step = stepWeight(machine, untracked(read), event);
    lastError.set(step.error);
    runWeightEffects(step.effects, port);
    return step;
  };
  return { state: read, error: () => lastError(), dispatch };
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
