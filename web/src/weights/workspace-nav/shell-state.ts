// App root shell state seam (#717 misc lane). The single-column screen
// (list/chat), the reader's right-pane intent (persisted), the measured
// card-content fit and the store's toast stack are controller inputs behind
// machines; the app root reads their derived faces (`app-shell.machine`,
// `single-screen.machine`, `side-pane.machine`, `toasts.machine`).
import { Storage, windowSize } from "nsh";
import type { ToastItem } from "../../ui/kit";
import { createDerivedWeightController, createWeightController, createWeightInput } from "../runtime";
import { machine as singleScreenMachine, type SingleScreenEvent, type SingleScreenState } from "./single-screen.machine";
import { machine as sidePaneMachine, type SidePaneEvent, type SidePaneState } from "./side-pane.machine";
import { machine as appShellMachine, appShellStateOf, type AppShellEvent, type AppShellState } from "./app-shell.machine";
import { machine as toastsMachine, toastsStateOf, type ToastsEvent, type ToastsState } from "./toasts.machine";

/** The key the pane's own choice is kept under. */
const SIDE_PANE_STORAGE_KEY = "keel:workspace-shell:side-pane-open";
/** The kit's own breakpoint, read only to know which screen the single column
 * shows: the shell decides the layout itself. */
const SINGLE_COLUMN_MAX_PX = 767;

const singleColumn = (): boolean => windowSize().width <= SINGLE_COLUMN_MAX_PX;

// ---- the single column screen ---------------------------------------------
const screenController = createWeightController<SingleScreenState, SingleScreenEvent>(singleScreenMachine);
/** Which screen the single column shows: the session list or the conversation. */
export const singleColumnScreen = () => screenController.state();
export const showSingleColumnChat = (): void => {
  if (screenController.state() !== "chat") screenController.dispatch({ type: "select", screen: "chat" });
};
export const showSingleColumnList = (): void => {
  if (screenController.state() !== "list") screenController.dispatch({ type: "select", screen: "list" });
};

// ---- the right pane --------------------------------------------------------
const sidePaneController = createWeightController<SidePaneState, SidePaneEvent>(sidePaneMachine, {
  "persist-side-pane": (effect) => {
    void Storage.setItem(SIDE_PANE_STORAGE_KEY, String(effect.detail ?? "0")).catch(() => {
      /* a host without storage just forgets the choice */
    });
  },
});
/** The reader's stored right-pane intent, as a machine state face. */
export const sidePaneOpen = () => sidePaneController.state() === "open";
/** The header's toggle: the user's choice, kept for the next launch. */
export const chooseSidePane = (open: boolean): void => {
  sidePaneTouched = true;
  sidePaneController.dispatch({ type: "toggle", open });
};
/** A policy move (auto-collapse / fit trip): the intent follows it, the stored
 * choice is not rewritten. */
export const setSidePaneOpenFromPolicy = (open: boolean): void => {
  sidePaneTouched = true;
  sidePaneController.dispatch({ type: "facts", open });
};

let sidePaneTouched = false;
let sidePaneRestored = false;
let storedSidePane: string | null | undefined = undefined;

/** Boot: the stored choice (it is the user's) over the width's own default. */
export const restoreSidePaneChoice = async (): Promise<void> => {
  if (sidePaneRestored) return;
  sidePaneRestored = true;
  try {
    storedSidePane = await Storage.getItem(SIDE_PANE_STORAGE_KEY);
  } catch {
    /* no storage: the width's own answer stands */
  }
  if (sidePaneTouched) return;
  if (storedSidePane === "1" || storedSidePane === "0") {
    sidePaneController.dispatch({ type: "restore", open: storedSidePane === "1" });
  }
};

// ---- measured card-content fit --------------------------------------------
const fitsInput = createWeightInput(false);
/** Reported by WorkspaceColumns (measured page width, not window width). */
export const setWorkspaceSidePaneFits = (fits: boolean): void => {
  fitsInput.set(fits);
};

const shellController = createDerivedWeightController<AppShellState, AppShellEvent>(
  appShellMachine,
  () =>
    appShellStateOf({
      singleColumn: singleColumn(),
      screen: screenController.state(),
      sidePaneOpen: sidePaneController.state() === "open",
      sidePaneFits: fitsInput(),
    }),
);

/** The app root's derived shell face. */
export const appShellState = () => shellController.state();
/** The reader's stored/toggled right-pane intent (the stored choice face). */
export const sidePaneIntentOpen = () => sidePaneController.state() === "open";
/** Whether the measured card-content page can hold the right status pane. */
export const sidePaneFits = () => !singleColumn() && fitsInput();
/** The pane's effective state: the reader's choice, only while it fits. */
export const paneOpen = () => shellController.state() === "wide-side-pane";
/** The narrow screen showing the list (not the conversation). */
export const listVisible = () => shellController.state() === "single-list";

// ---- the store's toast stack ---------------------------------------------
const toastPayload = createWeightInput<ToastItem[]>([]);
const toastController = createDerivedWeightController<ToastsState, ToastsEvent>(toastsMachine, () =>
  toastsStateOf({ count: toastPayload().length }),
);
export const toasts = toastPayload;
export const toastsFace = () => toastController.state();
export const syncToastsFacts = (): void => {
  toastController.dispatch({ type: "facts", facts: { count: toastPayload().length } });
};
