// Books domain transient controller inputs (issue #717 cleanup).
//
// The visible faces are machine states (`weights/books/*.machine.ts`), read
// through `createWeightController` / `createDerivedWeightController`: a
// dialog/sheet open face is `books.sheet` or `books.form-dialog`, action
// busy/error is `books.action`, a notice tone is `books.notice`, the high-risk
// checklist gate is `books.checks`, a domain fold is `books.fold`, a copied
// flag is `books.toggle`, a keyed dialog's presence is the `books.sheet` gate.
//
// What stays in this cell is *transient input data* the machines derive facts
// from: a form draft field, a filter query, an error message string, a dialog
// payload record, a result payload, a keyboard cursor index. Content read
// through this cell is gated by the owning machine state (e.g. `result()` is
// null unless the dialog is `done`, `errorText()` is null unless `error`).
// No rendered face flag lives here. The declaration sits in the scanned
// `weights/` root (never a `data/` module), and carries the doctrine's
// reasoned `allow-weight-bare-signal` exemption (docs/UI-COMPOSITION.md §6),
// same as the board lane's `weights/board/ui-state.ts`.
import { signal } from "nsh";

/** Callable controller-input cell: `fn()` reads, `fn.set(value)` writes,
 * `fn.update(fn)` maps. */
export type BooksCell<T> = (() => T) & {
  readonly set: (value: T) => void;
  readonly update: (fn: (value: T) => T) => void;
};

/** One callable controller-input cell: transient input data only (draft text,
 * query, error string, keyed/result payload, cursor). Per-mount calls create a
 * fresh cell, mirroring the component-local drafts the screens held before the
 * cleanup. Faces are machine states, never cells. */
export function createCell<T>(initial: T): BooksCell<T> {
  // ui-composition: allow-weight-bare-signal transient controller input cell (draft/query/error-string/keyed-payload/result-payload/cursor data, not a rendered face); the visible face is the owning books machine state in *.machine.ts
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
