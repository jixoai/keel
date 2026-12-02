// Where the plugin page probe runs (change keel-native-shell, task 4.2).
//
// `/plugins/<id>` is the page host's route. The native shell has no page and
// its fetch refuses relative URLs, so the probe must never run there; the app
// shows the plugin's own settings/action surface instead. Pure, no network.
import { expect, test } from "nsh/test";
import { pluginPageServedBy } from "./plugins";

test("plugin page probe is web-only", () => {
  expect(pluginPageServedBy("web")).toBe(true);
  expect(pluginPageServedBy("macos")).toBe(false);
  expect(pluginPageServedBy("ios")).toBe(false);
  expect(pluginPageServedBy("windows")).toBe(false);
  expect(pluginPageServedBy("linux")).toBe(false);
});
