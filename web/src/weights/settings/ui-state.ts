// Settings domain transient controller inputs (issue #717 cleanup lane).
//
// The visible settings faces are machine states (`weights/settings/*.machine.ts`)
// read through `createWeightController` / `createDerivedWeightController`. What
// stays here is *transient input data* the machines derive facts from: a form
// draft field, a query/picker text, a draft payload object, a guard record, a
// read-run bookkeeping string. The declarations live inside the scanned
// `weights/` root (never a `data/` module), and the one cell factory carries
// the doctrine's reasoned `allow-weight-bare-signal` exemption
// (docs/UI-COMPOSITION.md §6), same as `weights/board/ui-state.ts` and
// `weights/books/ui-state.ts`.
//
// Faces are never the cell: open/closed = settings.sheet, disclosure =
// settings.fold, boolean flag = settings.toggle, busy = settings.action,
// notice/error = settings.notice (createErrorField), tabs/steps/modes =
// selection machines, device list = settings.devices, device removal =
// settings.device-removal, import preview = settings.provider-import, file
// intake = settings.provider-import-file, capabilities = settings.capabilities,
// team access = settings.team. Each payload cell is read only while its owning
// machine state says the face is visible (e.g. the team error sentence only in
// `settings.team`'s error state; the capability rows only outside loading).
import { signal } from "nsh";

/** Callable controller-input cell: `cell()` reads, `cell.set(value)` writes,
 * `cell.update(fn)` maps. */
export type SettingsCell<T> = (() => T) & {
  readonly set: (value: T) => void;
  readonly update: (fn: (value: T) => T) => void;
};

/** One callable controller-input cell. Per-mount calls create a fresh cell,
 * mirroring the component-local drafts the screens held before the cleanup. */
export function createCell<T>(initial: T): SettingsCell<T> {
  // ui-composition: allow-weight-bare-signal transient controller input cell only (form draft, query/filter text, keyed payload, row list payload, error text read through an owning machine state); visible faces are machine states in *.machine.ts
  const value = signal<T>(initial);
  const cell = function (): T {
    return value();
  } as SettingsCell<T>;
  Object.assign(cell, {
    set: (next: T) => value.set(next),
    update: (fn: (value: T) => T) => value.set(fn(value())),
  });
  return cell;
}
