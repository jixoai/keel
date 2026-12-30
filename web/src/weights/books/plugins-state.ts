// Plugins screen state seam (#717 misc lane): the open plugin id, the page
// probe, the web view error and the terminal browser hand-off are controller
// inputs; the visible face (inventory / route / native / probing / page-ready /
// page-missing / webview-error) is derived by `plugin-view.machine`. The
// built-in card's registry outcome is `plugin-builtin.machine`'s facts-driven
// state. The per-plugin detail fold is a controller input map.
import { platform } from "nsh";
import { createDerivedWeightController, createWeightInput } from "../runtime";
import { machine as viewMachine, pluginViewStateOf, type PluginViewEvent, type PluginViewState } from "./plugin-view.machine";
import { machine as builtinMachine, pluginBuiltinStateOf, type PluginBuiltinEvent, type PluginBuiltinState } from "./plugin-builtin.machine";

export interface PluginPageProbe {
  readonly state: "checking" | "ready" | "missing";
  readonly detail: string;
}

export interface BrowserOutcome {
  readonly id: string;
  readonly ok: boolean;
  readonly text: string;
}

export interface BuiltinRouteState {
  readonly state: "ready" | "registration-failed" | "route-failed" | "unavailable" | "missing";
  readonly code?: string;
  readonly reason?: string;
}

/** Whether this launch serves the plugin's hosted `/plugins/<id>` page. The
 * route belongs to the web page host; the packaged native app has no page and
 * its fetch refuses relative URLs. */
export const pluginPageServedBy = (platformOs: string): boolean => platformOs === "web";

// ---- plugin view (open id / probe / webview error / route) ----------------

const openIdInput = createWeightInput<string | null>(null);
const probeInput = createWeightInput<PluginPageProbe>({ state: "checking", detail: "" });
const webviewErrorInput = createWeightInput<string | null>(null);
const hasRouteInput = createWeightInput(false);

/** The id of the plugin whose page/native surface is open; null on inventory. */
export const openId = () => openIdInput();
export const setOpenId = (id: string | null): void => {
  openIdInput.set(id);
};
export const pageProbe = () => probeInput();
export const setPageProbe = (probe: PluginPageProbe): void => {
  probeInput.set(probe);
};
export const webviewError = () => webviewErrorInput();
export const setWebviewError = (detail: string | null): void => {
  webviewErrorInput.set(detail);
};
/** Whether the open plugin contributes a native in-app route. */
export const setOpenPluginHasRoute = (has: boolean): void => {
  hasRouteInput.set(has);
};

const viewController = createDerivedWeightController<PluginViewState, PluginViewEvent>(viewMachine, () =>
  pluginViewStateOf({
    openId: openIdInput(),
    hasRoute: hasRouteInput(),
    pageServed: pluginPageServedBy(platform.os),
    probe: probeInput().state,
    webviewError: webviewErrorInput() !== null,
  }),
);

/** The visible plugin view face. */
export const pluginViewState = (): PluginViewState => viewController.state();

// ---- terminal browser hand-off --------------------------------------------
const browserOutcomeInput = createWeightInput<BrowserOutcome | null>(null);
export const browserOutcome = () => browserOutcomeInput();
export const setBrowserOutcome = (outcome: BrowserOutcome | null): void => {
  browserOutcomeInput.set(outcome);
};

// ---- builtin card registry state ------------------------------------------
const builtinInput = createWeightInput<BuiltinRouteState>({ state: "missing" });
let reloadChunkOp: () => void = () => {};
let registerBuiltinOp: () => void = () => {};
const builtinController = createDerivedWeightController<PluginBuiltinState, PluginBuiltinEvent>(
  builtinMachine,
  () => pluginBuiltinStateOf({ state: builtinInput().state }),
  {
    "reload-chunk": () => reloadChunkOp(),
    "register-builtin": () => registerBuiltinOp(),
  },
);
/** Bind the registry operations the builtin retry effect runs (the state seam
 * must not import plugin runtime values). */
export const bindBuiltinRegistryOps = (ops: {
  readonly reload: () => void;
  readonly register: () => void;
}): void => {
  reloadChunkOp = ops.reload;
  registerBuiltinOp = ops.register;
};
/** Feed the registry facts into the builtin machine. */
export const refreshBuiltinState = (next: BuiltinRouteState): void => {
  builtinInput.set(next);
  builtinController.dispatch({ type: "facts", facts: { state: next.state } });
};
export const builtinState = (): BuiltinRouteState => builtinInput();
export const builtinFace = (): PluginBuiltinState => builtinController.state();
/** The retry control: a failed chunk reloads, anything else re-registers. */
export const retryBuiltinCard = (): void => {
  if (builtinController.state() === "route-failed") builtinController.dispatch({ type: "retry" });
  else builtinController.dispatch({ type: "register" });
};

// ---- per-plugin detail fold -----------------------------------------------
const detailInput = createWeightInput<Record<string, boolean>>({});
export const detailShown = (id: string): boolean => detailInput()[id] ?? false;
export const toggleDetail = (id: string): void => {
  const next = { ...detailInput() };
  next[id] = !(next[id] ?? false);
  detailInput.set(next);
};

// ---- per-mount page ticket -------------------------------------------------
const ticketInput = createWeightInput("");
/** A controller input cell for the plugin page's web ticket; the effect lives
 * in the page component (per mount). */
export const pluginTicket = () => ticketInput;
export const resetPluginTicket = (): void => {
  ticketInput.set("");
};

// ---- page origin -----------------------------------------------------------
const originInput = createWeightInput("");
export const apiOrigin = () => originInput();
export const setApiOrigin = (origin: string): void => {
  originInput.set(origin);
};
export const flushPluginTestState = (): void => {
  openIdInput.set(null);
  probeInput.set({ state: "checking", detail: "" });
  webviewErrorInput.set(null);
  hasRouteInput.set(false);
  browserOutcomeInput.set(null);
  detailInput.set({});
};
