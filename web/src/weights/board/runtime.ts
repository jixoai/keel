// Board domain runtime (issue #717, change keel-ui-composition).
//
// The doctrine runtime (`../runtime`) owns `createWeightController` for
// machines whose state moves purely by events. The board Weights derive their
// state from the store's real facts (boardStore is the single source of truth),
// so this module adds `createDerivedWeightController`: the state getter reads
// the derived state while `dispatch` runs the pure transition from it, hands
// effects to the injected port and records the last rejection code. It carries
// no transition logic of its own, and it is the one file in this domain allowed
// to hold the internal rejection signal (the runtime seam named by
// docs/UI-COMPOSITION.md).
import { signal, type Signal } from "nsh";
import { runWeightEffects, stepWeight } from "../runtime";
import type { WeightEffect, WeightMachine, WeightMeta, WeightPort, WeightStateId, WeightStep } from "../types";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";
export type { WeightEffect, WeightMachine, WeightMeta, WeightPort, WeightStateId, WeightStep };

/** The controller a Weight component consumes: `state()` is the live state,
 * `dispatch(event)` runs the pure transition and executes effects via the port. */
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
    const step = stepWeight(machine, read(), event);
    lastError.set(step.error);
    runWeightEffects(step.effects, port);
    return step;
  };
  return { state: read, error: () => lastError(), dispatch };
}

/** A port that ignores effects (preview/tests that assert render only). */
export const silentPort = (): WeightPort => ({});

/** Create a reactive binding for a transient layout/input value (a measured
 * view ref, focus self-state) that is a value, not a machine state. */
export function createLocalSignal<T>(initial: T): Signal<T> {
  return signal<T>(initial);
}
