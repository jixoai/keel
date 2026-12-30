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
import { createWeightController, runWeightEffects, stepWeight } from "../runtime";
import { machine as toggleMachine, type ToggleEvent, type ToggleState } from "./toggle.machine";
import { machine as sheetMachine, type SheetEvent, type SheetState } from "./sheet.machine";
import { machine as actionMachine, type ActionEvent, type ActionState } from "./action.machine";
import { machine as noticeMachine, type NoticeEvent, type NoticeState } from "./notice.machine";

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

export { createCell, type BooksCell } from "./ui-state";
import { createCell } from "./ui-state";

/** Attach a setter to a getter (the callable store shape existing screens use
 * for their controls: `value()` reads the machine state, `value.set(v)`
 * dispatches the event). */
export type ValueStore<T> = (() => T) & { readonly set: (value: T) => void };

export function attachSet<T>(get: () => T, set: (value: T) => void): ValueStore<T> {
  // Wrap in a normal function: callable + `.set` is the shape the existing
  // books screens use for their form controls (`value()` / `value.set(v)`).
  const store = function (): T {
    return get();
  } as ValueStore<T>;
  Object.assign(store, { set });
  return store;
}

export type SelectionStore<State extends string> = (() => State) & {
  readonly set: (value: State) => void;
  readonly reset: () => void;
};

/** A section/tab selection backed by a `*.section.machine` / `inspector-tab`
 * machine: reading returns the machine state, set dispatches select, reset
 * returns to the machine's initial tab. */
export function createSelection<State extends string>(
  machine: WeightMachine<State, { readonly type: "select"; readonly value: State } | { readonly type: "reset" }>,
): SelectionStore<State> {
  const controller = createWeightController<State, { readonly type: "select"; readonly value: State } | { readonly type: "reset" }>(machine);
  const store = function (): State {
    return controller.state();
  } as SelectionStore<State>;
  return Object.assign(store, {
    set: (value: State) => {
      controller.dispatch({ type: "select", value });
    },
    reset: () => {
      controller.dispatch({ type: "reset" });
    },
  });
}

/** A boolean face backed by `toggle.machine` (draft/copied/disclosure flags). */
export type BooleanStore = ValueStore<boolean> & { readonly update: (fn: (value: boolean) => boolean) => void };

export function createToggle(initial = false): BooleanStore {
  const controller = createWeightController<ToggleState, ToggleEvent>(toggleMachine);
  if (initial) controller.dispatch({ type: "set", value: true });
  const store = attachSet(
    () => controller.state() === "on",
    (value) => controller.dispatch({ type: "set", value }),
  ) as BooleanStore;
  Object.assign(store, {
    update: (fn: (value: boolean) => boolean) => controller.dispatch({ type: "set", value: fn(controller.state() === "on") }),
  });
  return store;
}

/** An open/closed face backed by `sheet.machine` (dialogs and sheets). */
export function createSheet(initial = false): ValueStore<boolean> {
  const controller = createWeightController<SheetState, SheetEvent>(sheetMachine);
  if (initial) controller.dispatch({ type: "open" });
  return attachSet(
    () => controller.state() === "open",
    (value) => {
      const open = controller.state() === "open";
      if (value && !open) controller.dispatch({ type: "open" });
      else if (!value && open) controller.dispatch({ type: "close" });
    },
  );
}

/** A keyed open/closed face: the payload is a controller input cell; the
 * open/closed face and reactivity are the sheet machine's state. */
export function createKeyed<T>(initial: T | null = null): ValueStore<T | null> {
  const payload = createCell<T | null>(initial);
  const open = createSheet(initial !== null);
  const read = () => {
    const isOpen = open();
    return isOpen ? payload() : null;
  };
  return attachSet(read, (value) => {
    if (value === null) {
      payload.set(null);
      if (open()) open.set(false);
      return;
    }
    payload.set(value);
    if (!open()) open.set(true);
  });
}

/** A busy face backed by `action.machine`; true = idle→busy, false = settle. */
export function createBusy(): ValueStore<boolean> {
  const controller = createWeightController<ActionState, ActionEvent>(actionMachine);
  return attachSet(
    () => controller.state() === "busy",
    (value) => controller.dispatch({ type: "facts", busy: value, error: false }),
  );
}

/** A busy target: `value()` is the in-flight target (null when idle) while the
 * busy/idle face is `action.machine`'s state. */
export function createBusyTarget<T>(): ValueStore<T | null> {
  const target = createCell<T | null>(null);
  const busy = createBusy();
  return attachSet(
    () => {
      const inFlight = busy();
      return inFlight ? target() : null;
    },
    (value) => {
      target.set(value);
      busy.set(value !== null);
    },
  );
}

/** A notice face backed by `notice.machine`: payload is a controller input;
 * the hidden/success/danger face is the machine state. */
export function createNotice<T>(toneOf: (value: T) => "success" | "danger" = () => "success"): ValueStore<T | null> {
  const payload = createCell<T | null>(null);
  const controller = createWeightController<NoticeState, NoticeEvent>(noticeMachine);
  return attachSet(
    () => {
      const state = controller.state();
      return state === "hidden" ? null : payload();
    },
    (value) => {
      if (value === null) {
        payload.set(null);
        controller.dispatch({ type: "hide" });
        return;
      }
      payload.set(value);
      controller.dispatch(toneOf(value) === "danger" ? { type: "show-danger" } : { type: "show-success" });
    },
  );
}
