// Where the plugin page probe runs (change keel-native-shell, task 4.2).
//
// `/plugins/<id>` is the page host's route. The native shell has no page and
// its fetch refuses relative URLs, so the probe must never run there; the app
// shows the plugin's own settings/action surface instead. Pure, no network.
import { expect, test } from "nsh/test";
import type {
  MountedContribution,
  SlotDeclaration,
  SlotForm,
  SlotView,
} from "../plugins/types";
import { pluginPageServedBy } from "./plugins";
import { routeCanOpenInApp, selectInAppRoute } from "../plugins/routes";

test("plugin page probe is web-only", () => {
  expect(pluginPageServedBy("web")).toBe(true);
  expect(pluginPageServedBy("macos")).toBe(false);
  expect(pluginPageServedBy("ios")).toBe(false);
  expect(pluginPageServedBy("windows")).toBe(false);
  expect(pluginPageServedBy("linux")).toBe(false);
});

// P1-1 (change keel-open-intelligent-plugin): only a runnable chunk/iframe
// route is a native in-app route. A data payload, a target-unavailable
// contribution and a failed chunk keep the host's original fallback.
const routeSlot: SlotDeclaration = {
  id: "keel.ui.route",
  provider: "keel.ui",
  forms: ["chunk", "iframe", "data"],
  arity: "multi",
  targets: ["web", "native", "tui"],
};

const mounted = (
  form: SlotForm,
  status: MountedContribution["status"] = "ready",
  pluginId = "test.plugin",
  id = "route",
): MountedContribution => ({
  status,
  declaration: {
    id,
    pluginId,
    slot: "keel.ui.route",
    form,
    targets: ["web", "native", "tui"],
    capabilities: ["state"],
  },
});

const view = (
  contributions: MountedContribution[] = [],
  unavailable: MountedContribution[] = [],
): SlotView => ({ slot: routeSlot, contributions, unavailable });

test("native route: chunk and iframe are in-app; data is not", () => {
  expect(routeCanOpenInApp(view([mounted("chunk")]), "test.plugin")).toBe(true);
  expect(routeCanOpenInApp(view([mounted("iframe")]), "test.plugin")).toBe(true);
  expect(routeCanOpenInApp(view([mounted("data")]), "test.plugin")).toBe(false);
});

test("native route: unavailable and failed contributions keep the fallback", () => {
  expect(routeCanOpenInApp(view([], [mounted("chunk", "unavailable")]), "test.plugin")).toBe(false);
  expect(routeCanOpenInApp(view([], [mounted("chunk", "failed")]), "test.plugin")).toBe(false);
  expect(routeCanOpenInApp(view([mounted("chunk", "loading")]), "test.plugin")).toBe(true);
});

test("native route: only the named plugin counts", () => {
  expect(routeCanOpenInApp(view([mounted("chunk", "ready", "other.plugin")]), "test.plugin")).toBe(false);
  expect(routeCanOpenInApp(view([mounted("chunk", "ready", "other.plugin")]), "other.plugin")).toBe(true);
});

test("native route: a data-first declaration still selects the chunk", () => {
  // [data, chunk] is the exact server shape that made the entry say in-app
  // while the route host selected the data entry and showed a failure face.
  const data = mounted("data", "ready", "test.plugin", "data-route");
  const chunk = mounted("chunk", "loading", "test.plugin", "chunk-route");
  const selected = selectInAppRoute(view([data, chunk]), "test.plugin");
  expect(selected?.declaration.id).toBe("chunk-route");
  expect(routeCanOpenInApp(view([data, chunk]), "test.plugin")).toBe(true);
  // A data-only plugin stays on the fallback.
  expect(selectInAppRoute(view([data]), "test.plugin")).toBeUndefined();
  expect(routeCanOpenInApp(view([data]), "test.plugin")).toBe(false);
});
