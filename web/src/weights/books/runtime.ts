// Books domain runtime (issue #717, change keel-ui-composition).
//
// The doctrine runtime (`../runtime`) owns `createWeightController` for
// machines whose state moves purely by events. This domain module derives
// Weight states from live facts (`createDerivedWeightController`), executes
// effects through injected ports, and wraps machine controllers in the
// callable stores the books components consume. Visible faces are machine
// states in `./*.machine.ts`; the transient input cells those stores hold
// (form drafts, query text, an error message string, dialog payload records,
// result payloads, cursor indexes) live in `./ui-state.ts` — inside the
// scanned `weights/` root, each documented as input data rather than a
// rendered face (one reasoned `allow-weight-bare-signal` exemption there).
import { signal, untracked } from "nsh";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { createWeightController, runWeightEffects, stepWeight } from "../runtime";
import { createCell, type BooksCell } from "./ui-state";
import { machine as toggleMachine, type ToggleEvent, type ToggleState } from "./toggle.machine";
import { machine as sheetMachine, type SheetEvent, type SheetState } from "./sheet.machine";
import { machine as actionMachine, type ActionEvent, type ActionState } from "./action.machine";
import { machine as noticeMachine, type NoticeEvent, type NoticeState } from "./notice.machine";
import { machine as formDialogMachine, type FormDialogEvent, type FormDialogState } from "./form-dialog.machine";
import { machine as checksMachine, type ChecksEvent, type ChecksState } from "./checks.machine";
import { machine as foldMachine, type FoldEvent, type FoldState } from "./fold.machine";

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

/** Callable controller-input cell (`fn()` reads, `fn.set(value)` writes,
 * `fn.update(fn)` maps). Re-exported from `./ui-state` so components keep one
 * import path; the cell holds transient input *data* only (form drafts, query
 * text, an error message string, a dialog payload record, a result payload, a
 * keyboard cursor index) and its inline exemption lives with the declaration.
 * Whether a face renders (open/busy/done/error/notice tone/checklist gate/fold/
 * tab) is always a machine state; the payload content is read only while that
 * state says so. */
export { createCell };
export type { BooksCell };

/** The callable store shape components consume (`value()` reads the machine
 * state, `value.set(v)` dispatches the event). */
export type ValueStore<T> = (() => T) & { readonly set: (value: T) => void };

export function attachSet<T>(get: () => T, set: (value: T) => void): ValueStore<T> {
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

/** A section/tab selection backed by its machine (select/reset events). */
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

/** A boolean face backed by `toggle.machine` (disclosure/copied flags). */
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

/** A keyed open/closed face: the payload is a controller input; the
 * open/closed face is the sheet machine's state. */
export function createKeyed<T>(initial: T | null = null): ValueStore<T | null> {
  const payload = createCell<T | null>(initial);
  const open = createSheet(initial !== null);
  const read = () => (open() ? payload() : null);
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

/** A dialog target keyed by id (e.g. which account/group/key): the target is
 * a controller input, presence is the sheet machine state. */
export function createKeyedTarget<T>(): ValueStore<T | null> {
  return createKeyed<T>();
}

/** An async action store backed by `action.machine`: busy/error faces come
 * from the machine; the error message is a controller input. */
export type ActionStore = {
  readonly state: () => ActionState;
  readonly busy: () => boolean;
  readonly error: () => boolean;
  readonly errorText: () => string | null;
  readonly begin: () => void;
  readonly succeed: () => void;
  readonly fail: (message: string) => void;
  readonly reject: (message: string) => void;
  readonly reset: () => void;
};

export function createAction(): ActionStore {
  const controller = createWeightController<ActionState, ActionEvent>(actionMachine);
  const errorText = createCell<string | null>(null);
  return {
    state: () => controller.state(),
    busy: () => controller.state() === "busy",
    error: () => controller.state() === "error",
    errorText: () => (controller.state() === "error" ? errorText() : null),
    begin: () => {
      errorText.set(null);
      controller.dispatch({ type: "begin" });
    },
    succeed: () => controller.dispatch({ type: "succeed" }),
    fail: (message) => {
      errorText.set(message);
      controller.dispatch({ type: "fail" });
    },
    reject: (message) => {
      errorText.set(message);
      controller.dispatch({ type: "reject" });
    },
    reset: () => {
      errorText.set(null);
      controller.dispatch({ type: "reset" });
    },
  };
}

/** An async action with a target: the in-flight target is a controller input
 * (null when idle), while the busy/error face is `action.machine`'s state.
 * `start(value)` sets the target and begins; `finish()` settles back to idle. */
export type ActionTargetStore<T> = ActionStore & {
  readonly target: () => T | null;
  readonly start: (value: T) => void;
  readonly finish: () => void;
};

export function createActionTarget<T>(): ActionTargetStore<T> {
  const action = createAction();
  const target = createCell<T | null>(null);
  return {
    state: action.state,
    busy: action.busy,
    error: action.error,
    errorText: action.errorText,
    target: () => (action.busy() ? target() : null),
    begin: action.begin,
    succeed: () => {
      target.set(null);
      action.succeed();
    },
    fail: (message) => {
      target.set(null);
      action.fail(message);
    },
    reject: (message) => {
      target.set(null);
      action.reject(message);
    },
    reset: () => {
      target.set(null);
      action.reset();
    },
    start: (value) => {
      target.set(value);
      action.begin();
    },
    finish: () => {
      target.set(null);
      action.succeed();
    },
  };
}

/** A notice face backed by `notice.machine`: the hidden/success/danger face is
 * the machine state; the notice text is a controller input. */
export function createNotice<T>(toneOf: (value: T) => "success" | "danger" = () => "success"): ValueStore<T | null> {
  const payload = createCell<T | null>(null);
  const controller = createWeightController<NoticeState, NoticeEvent>(noticeMachine);
  return attachSet(
    () => (controller.state() === "hidden" ? null : payload()),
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

/** A form-dialog lifecycle store (closed/open/busy/error/done from
 * `form-dialog.machine`). Drafts and the result payload are controller inputs;
 * error and result presence are machine states. */
export type FormDialogStore<R = unknown> = {
  readonly state: () => FormDialogState;
  readonly open: () => boolean;
  readonly busy: () => boolean;
  readonly error: () => boolean;
  readonly done: () => boolean;
  readonly errorText: () => string | null;
  readonly result: () => R | null;
  readonly clearInputs: () => void;
  readonly updateResult: (result: R) => void;
  readonly syncOpen: (open: boolean) => void;
  readonly begin: () => void;
  readonly invalid: (message: string) => void;
  readonly fail: (message: string) => void;
  readonly succeed: (result?: R) => void;
  readonly close: () => void;
  readonly reset: () => void;
};

export function createFormDialog<R = unknown>(openInitial = false): FormDialogStore<R> {
  const controller = createWeightController<FormDialogState, FormDialogEvent>(formDialogMachine);
  if (openInitial) controller.dispatch({ type: "open" });
  const errorText = createCell<string | null>(null);
  const result = createCell<R | null>(null);
  return {
    state: () => controller.state(),
    open: () => controller.state() !== "closed",
    busy: () => controller.state() === "busy",
    error: () => controller.state() === "error",
    done: () => controller.state() === "done",
    errorText: () => (controller.state() === "error" ? errorText() : null),
    result: () => (controller.state() === "done" ? result() : null),
    clearInputs: () => {
      errorText.set(null);
      result.set(null);
    },
    updateResult: (value: R) => {
      result.set(value);
    },
    syncOpen: (open) => {
      const state = controller.state();
      if (open && state === "closed") {
        errorText.set(null);
        result.set(null);
        controller.dispatch({ type: "open" });
      } else if (!open && state !== "closed") controller.dispatch({ type: "close" });
    },
    begin: () => {
      errorText.set(null);
      controller.dispatch({ type: "begin" });
    },
    invalid: (message) => {
      errorText.set(message);
      controller.dispatch({ type: "invalid", detail: message });
    },
    fail: (message) => {
      errorText.set(message);
      controller.dispatch({ type: "fail", detail: message });
    },
    succeed: (value) => {
      result.set((value ?? null) as R | null);
      controller.dispatch({ type: "succeed" });
    },
    close: () => controller.dispatch({ type: "close" }),
    reset: () => {
      errorText.set(null);
      result.set(null);
      controller.dispatch({ type: "reset" });
    },
  };
}

/** A high-risk confirmation checklist backed by `checks.machine`: `all()`
 * reports whether every required key is ticked (empty list = all). */
export type ChecksStore = {
  readonly checked: (key: string) => boolean;
  readonly set: (key: string, checked: boolean) => void;
  readonly required: (keys: readonly string[]) => void;
  readonly all: () => boolean;
  readonly reset: () => void;
};

export function createChecks(): ChecksStore {
  const map = createCell<Record<string, boolean>>({});
  const requiredKeys = createCell<readonly string[]>([]);
  const controller = createWeightController<ChecksState, ChecksEvent>(checksMachine);
  // Reads here are untracked: `required` runs from an effect, and a tracked
  // read of the cells this store writes would resubscribe that effect to its
  // own write (the high-risk ledger checklist's required keys never change).
  const sync = () => {
    const keys = untracked(() => requiredKeys());
    const checked = keys.filter((key) => untracked(() => map())[key] === true).length;
    controller.dispatch({ type: "facts", facts: { required: keys.length, checked } });
  };
  return {
    checked: (key) => map()[key] === true,
    set: (key, checked) => {
      map.update((current) => ({ ...current, [key]: checked }));
      sync();
    },
    required: (keys) => {
      const current = untracked(() => requiredKeys());
      if (current.length !== keys.length || current.some((key, index) => key !== keys[index])) requiredKeys.set(keys);
      sync();
    },
    all: () => {
      const state = controller.state();
      return state === "all" || state === "empty";
    },
    reset: () => {
      map.set({});
      if (untracked(() => requiredKeys()).length > 0) requiredKeys.set([]);
      sync();
    },
  };
}

/** A fold registry backed by `fold.machine`: per-key expanded/collapsed faces
 * (permission-group capability domains). `openOf(key, initial)` creates the
 * key's machine on first sight with its default face. */
export type FoldRegistry = {
  readonly openOf: (key: string, initial: boolean) => boolean;
  readonly toggle: (key: string, initial: boolean) => void;
};

export function createFoldRegistry(): FoldRegistry {
  const folds = new Map<string, ReturnType<typeof createWeightController<FoldState, FoldEvent>>>();
  const decided = new Set<string>();
  const controllerOf = (key: string, initial: boolean) => {
    let controller = folds.get(key);
    if (!controller) {
      controller = createWeightController<FoldState, FoldEvent>(foldMachine);
      folds.set(key, controller);
    }
    if (!decided.has(key) && (controller.state() === "expanded") !== initial) {
      controller.dispatch({ type: "set", open: initial });
    }
    return controller;
  };
  return {
    // Reading registers the key's fold machine so the render subscribes to its
    // state. Until the reader toggles it the key follows the caller's default
    // face (which can change as grants load); its state read still keeps the
    // binding live for the toggle.
    openOf: (key, initial) => {
      const controller = controllerOf(key, initial);
      void controller.state();
      return decided.has(key) ? controller.state() === "expanded" : initial;
    },
    toggle: (key, initial) => {
      controllerOf(key, initial);
      decided.add(key);
      folds.get(key)!.dispatch({ type: "toggle" });
    },
  };
}
