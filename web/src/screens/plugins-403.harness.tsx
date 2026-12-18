import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · the Plugins inventory's 403 recovery (issue #312).
//
// Mounts the real `PluginsScreen` with the store's plugin-read seam
// (`setPluginTransport`): the first answer is the route's own 403, the second
// (after the reader presses 「重新读取」) is a real inventory. The test can then
// tell a working recovery control from one that is only drawn.
import { host, mount, signal, Text, View } from "nsh";
import { KeelApiError } from "../data/http";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";
import { PluginsScreen } from "./plugins";

store.skipBootForTest();
store.identity.set({
  tenantId: "t-plugins",
  accountId: "owner",
  username: "owner",
  displayName: "Owner",
  disabled: false,
  isSuperAdmin: false,
  permissions: {},
});
setEffectivePermissions({ "plugin.read": "tenant" }, false);

/** The recovery inventory is revealed by the test through a host event; every
 * read until then is the route's own 403, so an unrelated re-read cannot make
 * the assertion pass for the wrong reason. */
let serveInventory = false;
const probes = signal(0);
store.setPluginTransport({
  async plugins() {
    probes.update((value) => value + 1);
    if (!serveInventory) {
      throw new KeelApiError(403, "没有权限读取插件。", [], undefined, "forbidden", { requiredKey: "plugin.read" });
    }
    return {
      generation: 1,
      plugins: [
        {
          id: "demo.plugin",
          version: "1.0.0",
          state: "enabled",
          provides: {},
          requires: [],
          tools: [],
          hooks: [],
          triggers: [],
          diagnostics: [],
        },
      ],
      tools: [],
    };
  },
  async triggers() {
    return { triggers: [] };
  },
});

host.on("plugins-harness:serve-inventory", () => {
  serveInventory = true;
});

void restoreAppearance();
mount(() => (
  <View style={{ flex: 1 }}>
    <Text testID="plugins-403-probes" style={{ opacity: 0 }}>{`probes=${probes()}`}</Text>
    <PluginsScreen />
  </View>
));
