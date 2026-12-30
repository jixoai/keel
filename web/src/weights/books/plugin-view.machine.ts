// PluginViewMachine — the plugins screen's visible face (#717 misc lane).
// Pure (`import type` only): inventory when no plugin is open; otherwise the
// plugin's native in-app route, its hosted page (probing / ready / missing),
// the web view's load failure face, or the native-shell surface. The open
// plugin id, the probe record and the webview error are controller inputs; the
// visible face is derived from these facts.
import type { WeightMachine, WeightStep } from "../types";

export const PLUGIN_VIEW_STATES = [
  "inventory",
  "route",
  "native",
  "probing",
  "page-ready",
  "page-missing",
  "webview-error",
] as const;
export type PluginViewState = (typeof PLUGIN_VIEW_STATES)[number];

export interface PluginViewFacts {
  readonly openId: string | null;
  readonly hasRoute: boolean;
  readonly pageServed: boolean;
  readonly probe: "checking" | "ready" | "missing";
  readonly webviewError: boolean;
}

export type PluginViewEvent =
  | { readonly type: "facts"; readonly facts: PluginViewFacts }
  | { readonly type: "open"; readonly id: string }
  | { readonly type: "close" }
  | { readonly type: "probe-start" }
  | { readonly type: "probe-ready" }
  | { readonly type: "probe-missing" }
  | { readonly type: "webview-error" };

export type PluginViewEffect = "focus-plugin" | "reset-probe";

export function pluginViewStateOf(facts: PluginViewFacts): PluginViewState {
  if (facts.openId === null) return "inventory";
  if (facts.hasRoute) return "route";
  if (!facts.pageServed) return "native";
  if (facts.webviewError) return "webview-error";
  if (facts.probe === "checking") return "probing";
  if (facts.probe === "missing") return "page-missing";
  return "page-ready";
}

export type PluginPageFace = "loading" | "missing" | "webview" | "webview-error" | "none";

/** The page body's exclusive face for one view state: probing shows the
 * loading skeleton, page-missing the missing-route card, page-ready the web
 * view, webview-error the error card (never both). */
export function pluginPageFaceOf(state: PluginViewState): PluginPageFace {
  if (state === "probing") return "loading";
  if (state === "page-missing") return "missing";
  if (state === "page-ready") return "webview";
  if (state === "webview-error") return "webview-error";
  return "none";
}

export const machine: WeightMachine<PluginViewState, PluginViewEvent> = {
  id: "books.plugin-view",
  initial: "inventory",
  states: PLUGIN_VIEW_STATES,
  transition(state, event): WeightStep<PluginViewState> {
    switch (event.type) {
      case "facts":
        return { state: pluginViewStateOf(event.facts) };
      case "open":
        if (state !== "inventory") return { state, error: "already-open" };
        if (!event.id) return { state, error: "missing-id" };
        return {
          state: "probing",
          effects: [{ type: "focus-plugin", detail: event.id }],
        };
      case "close":
        if (state === "inventory") return { state, error: "not-open" };
        return { state: "inventory", effects: [{ type: "reset-probe" }] };
      case "probe-start":
        if (state === "inventory") return { state, error: "not-open" };
        return { state: "probing" };
      case "probe-ready":
        if (state !== "probing") return { state, error: "not-probing" };
        return { state: "page-ready" };
      case "probe-missing":
        if (state !== "probing") return { state, error: "not-probing" };
        return { state: "page-missing" };
      case "webview-error":
        if (state !== "page-ready") return { state, error: "not-ready" };
        return { state: "webview-error" };
      default:
        return { state, error: "unknown-event" };
    }
  },
};
