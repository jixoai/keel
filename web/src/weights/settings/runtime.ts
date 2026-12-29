// Settings domain runtime (issue #717, change keel-ui-composition).
//
// The doctrine contract (`../runtime`) owns `createWeightController` for
// machines whose state moves purely by events. The settings Weights derive
// their state from the store's real facts (the store is the single source of
// truth), so this module adds `createDerivedWeightController`: the state getter
// reads the derived state while `dispatch` runs the pure transition from it,
// hands effects to the injected port and records the last rejection code.
// It carries no transition logic of its own, and it is the one file in this
// domain allowed to hold the internal rejection signal (runtime.ts is the
// runtime seam named by docs/UI-COMPOSITION.md).
import { signal } from "nsh";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { runWeightEffects, stepWeight } from "../runtime";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";

export interface DerivedWeightController<State extends string, Event> {
  readonly state: () => State;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Event) => WeightStep<State>;
}

/** A controller whose state is derived from real facts; dispatch transitions
 * from the derived state and forwards effects to the injected port. */
export function createDerivedWeightController<State extends string, Event>(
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

export type { WeightEffect, WeightMachine, WeightPort, WeightStep };

/** Controller-owned transient input/draft state for one Weight mount (e.g. a
 * form draft, a delete-question target, a disclosure flag). This is NOT a
 * machine state: the machine derives its state from real facts that include
 * these inputs, and every mutation still goes through a machine event. Kept
 * here because `runtime.ts` is the one sanctioned signal seam in the domain
 * (a Weight component itself declares no `signal(...)`, and module-level data
 * modules are not the place for per-mount UI state). */
export function createWeightInput<T>(initial: T): { readonly get: () => T; readonly set: (value: T) => void } {
  const value = signal<T>(initial);
  return { get: () => value(), set: (next: T) => value.set(next) };
}
