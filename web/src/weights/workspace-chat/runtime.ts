// Workspace-chat domain runtime (issue #717).
//
// Weight state lives in each pure `*.machine.ts` and is read through the
// doctrine runtime (`../runtime`: createWeightController / stepWeight /
// runWeightEffects). Because the chat Weights derive their state from the
// store's projected facts (the projection is the single source of truth), the
// domain adds `createDerivedController`: a controller whose state getter reads
// the derived facts while its dispatch executes the pure transition and hands
// effects to the injected port. It holds no transition logic of its own.
import { signal, type Signal } from "nsh";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { runWeightEffects, stepWeight } from "../runtime";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";

export interface DerivedWeightController<State extends string, Event> {
  readonly state: () => State;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Event) => WeightStep<State>;
}

/** A controller over a machine whose current state is derived from projected
 * facts. Dispatch runs the pure transition from that derived state, forwards
 * effects to the port, and remembers the last rejection code. */
export function createDerivedController<State extends string, Event>(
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

/** Create a reactive binding for a transient input/layout value. */
export function createLocalSignal<T>(initial: T): Signal<T> {
  return signal<T>(initial);
}

export type { WeightEffect, WeightMachine, WeightPort, WeightStep };
