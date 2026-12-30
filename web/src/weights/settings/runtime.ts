// Settings domain runtime (issue #717, change keel-ui-composition; cleanup lane).
//
// The doctrine contract (`../runtime`) owns `createWeightController` for
// machines whose state moves purely by events. The settings Weights derive
// their state from the store's real facts (the store is the single source of
// truth), so this module adds `createDerivedWeightController`: the state getter
// reads the derived state while `dispatch` runs the pure transition from it,
// hands effects to the injected port and records the last rejection code.
//
// It also carries the machine-backed stores the settings components use for
// their per-mount/module-level inputs and faces (the same domain runtime seam
// as board/books): `createCell` (transient input cell), `createWeightInput`,
// `createSheet` (settings.sheet), `createFold` (settings.fold), `createToggle`
// (settings.toggle), `createSelection` (the pane/tab/step/mode selection
// machines), `createNotice` (settings.notice) and `createErrorField` (a
// validation/error face over the notice machine's danger state). The busy face
// of flows with no rendered error (`createBusy`) is settings.action's idle/busy
// state. Every visible open/closed/fold/tab/step/notice/action/error face is
// the machine's state; only the payload/draft/error text lives in a controller
// input cell read through the owning state gate. `runtime.ts` is the one file
// in this domain sanctioned to hold the internal signals (the rejection code
// and the input cells); components declare no `signal(...)`.
import { signal } from "nsh";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { createWeightController, runWeightEffects, stepWeight } from "../runtime";
import { machine as sheetMachine, type SettingsSheetEvent, type SettingsSheetState } from "./sheet.machine";
import { machine as foldMachine, type SettingsFoldEvent, type SettingsFoldState } from "./fold.machine";
import { machine as toggleMachine, type SettingsToggleEvent, type SettingsToggleState } from "./toggle.machine";
import { machine as actionMachine, type SettingsActionEvent, type SettingsActionState } from "./action.machine";
import { machine as noticeMachine, type SettingsNoticeEvent, type SettingsNoticeState, type SettingsNoticeTone } from "./notice.machine";
import { createCell, type SettingsCell } from "./ui-state";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";
export { createCell, type SettingsCell } from "./ui-state";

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

/** Attach a setter to a getter (the callable store shape the settings controls
 * use: `value()` reads machine state, `value.set(v)` dispatches the event). */
export type ValueStore<T> = (() => T) & { readonly set: (value: T) => void };

export function attachSet<T>(get: () => T, set: (value: T) => void): ValueStore<T> {
  const store = function (): T {
    return get();
  } as ValueStore<T>;
  Object.assign(store, { set });
  return store;
}

/** An open/closed face backed by `settings.sheet` (dialogs and sheets). */
export function createSheet(initial = false): ValueStore<boolean> {
  const controller = createWeightController<SettingsSheetState, SettingsSheetEvent>(sheetMachine);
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

/** A collapsed/expanded face backed by `settings.fold` (Collapsible disclosures). */
export function createFold(initial = false): ValueStore<boolean> {
  const controller = createWeightController<SettingsFoldState, SettingsFoldEvent>(foldMachine);
  if (initial) controller.dispatch({ type: "set", open: true });
  return attachSet(
    () => controller.state() === "expanded",
    (value) => controller.dispatch({ type: "set", open: value }),
  );
}

/** A keyed open/closed face: the payload is a controller input cell; the
 * open/closed face is the sheet machine's state. */
export type KeyedStore<T> = (() => T | null) & { readonly set: (value: T | null) => void };

export function createKeyed<T>(initial: T | null = null): KeyedStore<T> {
  const payload = createCell<T | null>(initial);
  const open = createSheet(initial !== null);
  return attachSet(
    () => (open() ? payload() : null),
    (value) => {
      if (value === null) {
        payload.set(null);
        if (open()) open.set(false);
        return;
      }
      payload.set(value);
      if (!open()) open.set(true);
    },
  );
}

/** A keyed target whose presence is the sheet face (e.g. the device being
 * removed or the model whose capability panel is open). */
export function createKeyedTarget<T>(): KeyedStore<T> {
  return createKeyed<T>();
}

/** A boolean face backed by `settings.toggle` (draft/dirty/flag switches). */
export type BooleanStore = ValueStore<boolean> & { readonly update: (fn: (value: boolean) => boolean) => void };

export function createToggle(initial = false): BooleanStore {
  const controller = createWeightController<SettingsToggleState, SettingsToggleEvent>(toggleMachine);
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

/** A busy face backed by `settings.action` (idle/busy): true begins, false
 * succeeds an in-flight action (or resets a settled one). Error text is owned
 * by `createErrorField`/`createNotice` beside it, never by this boolean. */
export function createBusy(): ValueStore<boolean> {
  const controller = createWeightController<SettingsActionState, SettingsActionEvent>(actionMachine);
  return attachSet(
    () => controller.state() === "busy",
    (value) => {
      if (value) {
        if (controller.state() !== "busy") controller.dispatch({ type: "begin" });
        return;
      }
      if (controller.state() === "busy") controller.dispatch({ type: "succeed" });
      else controller.dispatch({ type: "reset" });
    },
  );
}

/** A validation/error face over the notice machine's danger state: reading
 * returns the error text only while the face is shown; `.set(message)` shows
 * it, `.set(null)` (or "") hides it. The text is payload, the face is state. */
export type ErrorFieldStore = (() => string | null) & { readonly set: (value: string | null) => void };

export function createErrorField(): ErrorFieldStore {
  const notice = createNotice<string>(() => "danger");
  return attachSet(
    () => notice(),
    (value) => {
      notice.set(value === null || value === "" ? null : value);
    },
  );
}

/** A fold registry backed by `settings.fold`: per-key collapsed/expanded faces
 * (the settings nav tree's group folders). `openOf(key, initial)` registers the
 * key's fold machine on first sight with its default face; `set`/`toggle` mark
 * the key decided and drive its machine, so the visible face is always the
 * fold state. */
export type FoldRegistry = {
  readonly openOf: (key: string, initial: boolean) => boolean;
  readonly set: (key: string, open: boolean) => void;
  readonly toggle: (key: string, initial: boolean) => void;
};

export function createFoldRegistry(): FoldRegistry {
  const folds = new Map<string, ReturnType<typeof createWeightController<SettingsFoldState, SettingsFoldEvent>>>();
  const decided = new Set<string>();
  const controllerOf = (key: string, initial: boolean) => {
    let controller = folds.get(key);
    if (!controller) {
      controller = createWeightController<SettingsFoldState, SettingsFoldEvent>(foldMachine);
      folds.set(key, controller);
    }
    if (!decided.has(key) && (controller.state() === "expanded") !== initial) {
      controller.dispatch({ type: "set", open: initial });
    }
    return controller;
  };
  return {
    openOf: (key, initial) => {
      const controller = controllerOf(key, initial);
      void controller.state();
      return decided.has(key) ? controller.state() === "expanded" : initial;
    },
    set: (key, open) => {
      controllerOf(key, open);
      decided.add(key);
      folds.get(key)!.dispatch({ type: "set", open });
    },
    toggle: (key, initial) => {
      controllerOf(key, initial);
      decided.add(key);
      folds.get(key)!.dispatch({ type: "toggle" });
    },
  };
}

/** A selection face backed by a pane/tab/step selection machine. */
export type SelectionStore<State extends string> = (() => State) & {
  readonly set: (value: State) => void;
  readonly reset: () => void;
};

export function createSelection<State extends string>(
  machine: WeightMachine<State, { readonly type: "select"; readonly value: State } | { readonly type: "reset" }>,
): SelectionStore<State> {
  const controller = createWeightController<State, { readonly type: "select"; readonly value: State } | { readonly type: "reset" }>(machine);
  return Object.assign(() => controller.state(), {
    set: (value: State) => {
      controller.dispatch({ type: "select", value });
    },
    reset: () => {
      controller.dispatch({ type: "reset" });
    },
  });
}

/** A notice face backed by `settings.notice`: payload is a controller input;
 * the hidden/success/danger face is the machine state. */
export type NoticeStore<T> = (() => T | null) & { readonly set: (value: T | null) => void };

export function createNotice<T>(toneOf: (value: T) => SettingsNoticeTone = () => "success"): NoticeStore<T> {
  const payload = createCell<T | null>(null);
  const controller = createWeightController<SettingsNoticeState, SettingsNoticeEvent>(noticeMachine);
  return attachSet(
    () => (controller.state() === "hidden" ? null : payload()),
    (value) => {
      if (value === null) {
        payload.set(null);
        controller.dispatch({ type: "hide" });
        return;
      }
      payload.set(value);
      controller.dispatch({ type: "show", tone: toneOf(value) });
    },
  );
}
