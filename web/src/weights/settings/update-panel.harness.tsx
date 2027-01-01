// TUI harness · Settings › 关于 › 更新 card alone, on the fixture transport.
//
// The update card's permission split (#784): `scenario=manage` holds both
// `update.read` and `update.manage`; `scenario=readonly` holds only
// `update.read` (the real permission gate `can()` answers, not a props
// override). The fixture transport answers the update routes with the
// remembered channel; no network and no boot probe (the store's own transport
// is installed and permissions are set before mount, like the other settings
// harnesses).
import { host, mount, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { setEffectivePermissions } from "../../data/permissions";
import { store } from "../../data/store";
import { FixtureClient } from "../../data/fixture";
import { color, space } from "../../ui/kit";
import { SettingsUpdateWeight } from "./update-weight";

const scenario = (): string => String(host.params.scenario ?? "readonly");

store.setUpdateTransport(new FixtureClient());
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
    </View>
  );
}

void restoreAppearance();
mount(Harness);
