// The Open Intelligent catalog and chat renderer — a default-enabled built-in
// UI plugin.
//
// It is wired like the OAR renderer (change keel-oar-renderer): client builtin
// contributions installed before the first render, with bundled chunks in
// `BUNDLED_CHUNKS`. The catalog route is pure UI and needs no inventory row.
// Issue #241 P3 adds the missing model-facing half: a builtin in-process tool
// (`open_intelligent_render`) declared by the server manifest, and a
// `keel.ui.tool-renderer` contribution bound to that tool name. The terminal
// keeps the catalog's explicit TUI view and the host's text tool row.
import type { RegisterResult, SlotRegistry } from "./registry";
import type { SlotIssue } from "./types";

/** The plugin id the catalog declares itself under. */
export const OPEN_INTELLIGENT_PLUGIN_ID = "keel.open-intelligent";

/** The bundled chunk key (`BUNDLED_CHUNKS`), resolved without a fetch. */
export const OPEN_INTELLIGENT_ROUTE_ENTRY = "keel.open-intelligent:route";

/** The model-facing tool the server manifest publishes. The renderer is bound
 * to this exact name; an in-process manifest declares it verbatim. */
export const OPEN_INTELLIGENT_TOOL_NAME = "open_intelligent_render";

/** The bundled chunk key for the chat tool renderer. */
export const OPEN_INTELLIGENT_RENDERER_ENTRY = "keel.open-intelligent:tool-renderer";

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
        description: "open-intelligent-nsh 的原生 NSH 组件目录：55 个条目已移植，0 个 blocked。",
        targets: ["web", "native", "tui"],
        // The catalog reads no plugin tools or events; `state` is the minimum.
        capabilities: ["state"],
      },
      {
        // #241 P3: the model calls this tool; the row draws the returned
        // `{component, props}` with the vendored Open Intelligent Stat.
        id: "keel.open-intelligent.chat-renderer",
        slot: "keel.ui.tool-renderer",
        form: "chunk",
        entry: OPEN_INTELLIGENT_RENDERER_ENTRY,
        title: "Open Intelligent 组件",
        description: "在工具行内渲染 Open Intelligent Stat；未知组件或参数显示可读降级。",
        toolName: OPEN_INTELLIGENT_TOOL_NAME,
        targets: ["web", "native"],
        // The renderer draws host-provided props; it never calls the bridge.
        capabilities: ["state"],
      },
    ],
  });
  lastRegistration = { ok: result.ok, issues: result.issues };
  return result;
}
