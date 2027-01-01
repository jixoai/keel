// TUI harness · Settings › 关于 › 更新 card alone, on the fixture transport.
//
// The update card's permission split (#784): `scenario=manage` holds both
// `update.read` and `update.manage`; `scenario=readonly` holds only
// `update.read` (the real permission gate `can()` answers, not a props
// override). The fixture transport answers the update routes with the
// remembered channel; a thin spy records every save/check call so a test can
// prove a switch really goes through the port (the badge alone reads the
// draft and would stay green with the save call deleted). No network and no
// boot probe: the store's own transport is installed and permissions are set
// before mount, like the other settings harnesses.
import { host, mount, signal, Text, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { setEffectivePermissions } from "../../data/permissions";
import { store } from "../../data/store";
import { FixtureClient } from "../../data/fixture";
import { color, lineHeight, space, typeScale } from "../../ui/kit";
import type { UpdateApi } from "../../data/update";
import { SettingsUpdateWeight } from "./update-weight";

const scenario = (): string => String(host.params.scenario ?? "readonly");

/** What the card's save/check went through (in order): `save:<channel>`,
 * `check:<channel>`. Read by the TUI test from the hidden diagnostics line. */
const calls = signal<string[]>([]);

const fixture = new FixtureClient();
const spy: UpdateApi = {
  updateStatus: () => fixture.updateStatus(),
  checkUpdate: async () => {
    const status = await fixture.checkUpdate();
    calls.set([...calls(), `check:${status.channel}`]);
    return status;
  },
  applyUpdate: () => fixture.applyUpdate(),
  saveUpdateSettings: async (settings) => {
    const status = await fixture.saveUpdateSettings(settings);
    calls.set([...calls(), `save:${settings.channel ?? ""}`]);
    return status;
  },
};
store.setUpdateTransport(spy);

// The store's boot probe may clear permissions once while it settles, so the
// scripted answer is re-applied briefly (the settings-team harness pattern).
const permission: Record<string, "tenant"> =
  scenario() === "manage"
    ? { "update.read": "tenant", "update.manage": "tenant" }
    : { "update.read": "tenant" };
const applyPermissions = () => setEffectivePermissions({ ...permission }, false);
applyPermissions();
const permissionTimer = setInterval(applyPermissions, 50);
setTimeout(() => clearInterval(permissionTimer), 1500);

function Harness() {
  return (
    <View
      testID="update-panel-harness"
      style={{ flex: 1, backgroundColor: color.background, padding: space.md, gap: space.md }}
    >
      <SettingsUpdateWeight hostVersion={() => "0.41.0"} />
      <Text
        testID="update-panel-calls"
        style={{ fontSize: typeScale.xs, lineHeight: Math.round(typeScale.xs * lineHeight.normal), color: color.mutedForeground }}
      >
        {`calls=${calls().join("|")}`}
      </Text>
    </View>
  );
}

void restoreAppearance();
mount(Harness);
