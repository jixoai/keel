// The Open Intelligent catalog — a default-enabled built-in UI plugin.
//
// It is wired like the OAR renderer (change keel-oar-renderer): a client
// builtin contribution installed before the first render, with a bundled chunk
// in `BUNDLED_CHUNKS`. No server manifest and no sidecar: the plugin is pure
// UI, so an inventory row would force a webview/sidecar kind or an artificial
// tool for no product gain. The plugin contributes one route on every target;
// the terminal renders the catalog's explicit TUI view.
import type { RegisterResult, SlotRegistry } from "./registry";
import type { SlotIssue } from "./types";

/** The plugin id the catalog declares itself under. */
export const OPEN_INTELLIGENT_PLUGIN_ID = "keel.open-intelligent";

/** The bundled chunk key (`BUNDLED_CHUNKS`), resolved without a fetch. */
export const OPEN_INTELLIGENT_ROUTE_ENTRY = "keel.open-intelligent:route";

export interface OpenIntelligentRegistration {
  ok: boolean;
  issues: SlotIssue[];
}

let lastRegistration: OpenIntelligentRegistration | null = null;

/** The latest registration result, so the Plugins card can distinguish a
 * registration rejection from a chunk that failed to load after a successful
 * declaration. */
export function openIntelligentRegistration(): OpenIntelligentRegistration | null {
  return lastRegistration;
}

/** Declare the builtin route. Idempotent by replacement, like every plugin
 * registration: registering the same id again swaps this contribution. */
export function registerOpenIntelligentPlugin(registry: SlotRegistry): RegisterResult {
  const result = registry.registerPlugin({
    pluginId: OPEN_INTELLIGENT_PLUGIN_ID,
    contributes: [
      {
        // A contribution id is namespaced like the manifest shape so a server
        // plugin cannot claim the same id in the shared registry.
        id: "keel.open-intelligent.catalog-route",
        slot: "keel.ui.route",
        form: "chunk",
        entry: OPEN_INTELLIGENT_ROUTE_ENTRY,
        title: "Open Intelligent 组件库",
        description: "open-intelligent-nsh 的原生 NSH 组件目录：52 个条目已移植，3 个 blocked。",
        targets: ["web", "native", "tui"],
        // The catalog reads no plugin tools or events; `state` is the minimum.
        capabilities: ["state"],
      },
    ],
  });
  lastRegistration = { ok: result.ok, issues: result.issues };
  return result;
}
