// Books domain transient controller inputs (issue #717 cleanup).
//
// The visible faces are machine states (`weights/books/*.machine.ts`), read
// through `createWeightController` / `createDerivedWeightController`. What
// stays here is *transient input data* the machines derive facts from: a
// form draft field, a filter query, a keyed dialog payload, a search text.
// The declarations live inside the scanned `weights/` root (never a data/
// module), and each `signal(` carries the doctrine's reasoned
// `allow-weight-bare-signal` exemption (docs/UI-COMPOSITION.md §6), same as
// the board lane's `weights/board/ui-state.ts`.
import { signal } from "nsh";

/** Callable controller-input cell: `fn()` reads, `fn.set(value)` writes,
 * `fn.update(fn)` maps. */
export type BooksCell<T> = (() => T) & {
  readonly set: (value: T) => void;
  readonly update: (fn: (value: T) => T) => void;
};

/** One callable controller-input cell. Per-mount calls create a fresh cell,
 * mirroring the component-local drafts the screens held before the cleanup. */
export function createCell<T>(initial: T): BooksCell<T> {
  // ui-composition: allow-weight-bare-signal per-mount Weight controller input cell; the visible face is the owning books Weight machine state
  const value = signal<T>(initial);
  const cell = function (): T {
    return value();
  } as BooksCell<T>;
  Object.assign(cell, {
    set: (next: T) => value.set(next),
    update: (fn: (value: T) => T) => value.set(fn(value())),
  });
  return cell;
}
