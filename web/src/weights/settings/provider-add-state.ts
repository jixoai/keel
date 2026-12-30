// Settings add-provider rendered-face stores (issue #717 cleanup).
//
// The add-provider sheet's saved/cleanup/capability/import faces are machine
// states: `settings.notice` for the saved result and the pending cleanup
// banner, `settings.sheet` for the open capability panel key, and
// `settings.provider-import` / `settings.provider-import-file` for the import
// preview and file intake. Only the payload/draft data lives in controller
// input cells, and each payload is read only while its owning state says the
// face is visible.
import type { ImportedProviderRow } from "../../data/provider-presets";
import {
  createCell,
  createDerivedWeightController,
  createKeyed,
  createNotice,
  createWeightController,
} from "./runtime";
import {
  machine as providerImportMachine,
  resolveProviderImportState,
  type ProviderImportEvent,
  type ProviderImportState,
} from "./provider-import.machine";
import {
  machine as providerImportFileMachine,
  type ProviderImportFileEvent,
  type ProviderImportFileState,
} from "./provider-import-file.machine";

export interface ProviderAddCleanupPending {
  draftId: string;
  secrets: string[];
  reason: string;
  /** The settings revision when the flow closed (null: unreadable settings). */
  revision: number | null;
  /** Canonical JSON of the draft row at close (empty: no row to delete). */
  fingerprint: string;
}

export interface ProviderAddSavedRecord {
  kind: "provider" | "import";
  ids: string[];
  name?: string;
  endpoint?: string;
  modelCount?: number;
}

/** The success step's saved result: the shown face is `settings.notice`'s
 * success state; the record is payload read only while shown. */
export const providerAddSaved = createNotice<ProviderAddSavedRecord>(() => "success");

/** A cleanup that failed (draft row kept), shown as a danger notice; the
 * pending record is payload read only while shown. */
export const providerAddCleanup = createNotice<ProviderAddCleanupPending>(() => "danger");

/** The model id whose capability editor is expanded (null = none): the
 * open/closed face is `settings.sheet`'s state, the model id is keyed payload. */
const capabilityKey = createKeyed<string>();
export const providerAddCapabilityOpen = Object.assign(
  () => capabilityKey() ?? "",
  {
    set: (value: string) => {
      capabilityKey.set(value === "" ? null : value);
    },
  },
);

// ---- import preview -------------------------------------------------------

const previewRows = createCell<ImportedProviderRow[]>([]);
const previewErrors = createCell<string[]>([]);
const previewController = createDerivedWeightController<ProviderImportState, ProviderImportEvent>(
  providerImportMachine,
  () => resolveProviderImportState({ rows: previewRows().length, errors: previewErrors().length }),
);

export type ImportRowsStore = (() => ImportedProviderRow[]) & { readonly set: (value: ImportedProviderRow[]) => void };
export type ImportErrorsStore = (() => string[]) & { readonly set: (value: string[]) => void };

/** Rows the reader can import: visible only while the preview machine is
 * `parsed` or `partial`; empty on `idle`/`invalid`. */
export const providerAddImportRows: ImportRowsStore = Object.assign(
  () => {
    const state = previewController.state();
    return state === "parsed" || state === "partial" ? previewRows() : [];
  },
  { set: (value: ImportedProviderRow[]) => previewRows.set(value) },
);

/** Parse errors: visible only while the preview machine is `invalid` or
 * `partial`; empty on `idle`/`parsed`. */
export const providerAddImportErrors: ImportErrorsStore = Object.assign(
  () => {
    const state = previewController.state();
    return state === "invalid" || state === "partial" ? previewErrors() : [];
  },
  { set: (value: string[]) => previewErrors.set(value) },
);

// ---- import file intake ---------------------------------------------------

const fileController = createWeightController<ProviderImportFileState, ProviderImportFileEvent>(providerImportFileMachine);
const fileNamePayload = createCell("");
const fileErrorPayload = createCell<string | null>(null);

/** The picked file intake: reading/loaded/error are the machine's states; the
 * file name and failure sentence are payload read only while visible. */
export const providerAddImportFile = {
  state: (): ProviderImportFileState => fileController.state(),
  reading: (): boolean => fileController.state() === "reading",
  name: (): string => {
    const state = fileController.state();
    return state === "loaded" || state === "error" ? fileNamePayload() : "";
  },
  error: (): string | null => (fileController.state() === "error" ? fileErrorPayload() : null),
  start: (): void => {
    fileController.dispatch({ type: "start" });
  },
  loaded: (name: string): void => {
    fileNamePayload.set(name);
    fileController.dispatch({ type: "loaded" });
  },
  failed: (message: string): void => {
    fileErrorPayload.set(message);
    fileController.dispatch({ type: "fail" });
  },
  reject: (message: string): void => {
    fileErrorPayload.set(message);
    fileController.dispatch({ type: "reject" });
  },
  cancel: (): void => {
    fileController.dispatch({ type: "cancel", hasFile: fileNamePayload() !== "" });
  },
  clearError: (): void => {
    fileController.dispatch({ type: "clear-error", hasFile: fileNamePayload() !== "" });
  },
  reset: (): void => {
    fileNamePayload.set("");
    fileErrorPayload.set(null);
    fileController.dispatch({ type: "reset" });
  },
};
