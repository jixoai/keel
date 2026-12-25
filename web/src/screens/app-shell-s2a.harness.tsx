// App-root harness for the S2-A shell boundaries (#528): mounts the real App
// with a settled store state so the tests can observe the shell-less AuthGate
// and the /kit bypass without the product boot probe.
import { host, mount } from "nsh";
import { setClientCapabilities, setDeploymentCapabilities } from "../data/capabilities";
import { setEffectivePermissions } from "../data/permissions";
import { store } from "../data/store";

const scenario = String(host.params?.scenario ?? "kit");
const globals = globalThis as typeof globalThis & { __KEEL_APP_EMBEDDED__?: boolean };
globals.__KEEL_APP_EMBEDDED__ = true;

store.skipBootForTest();
if (scenario === "auth") {
  store.resetAuthForTest();
  store.auth.set("required");
} else if (scenario === "native-gate") {
  store.resetAuthForTest();
  store.setNativeShellForTest(true);
  store.auth.set("required");
} else {
  store.auth.set("ok");
  setClientCapabilities({ board: true });
  setDeploymentCapabilities({ features: { board: true } });
  if (scenario === "limited-2") {
    // Only workspace + the ungated settings door: NativeShell must still show
    // More on a phone, or headerMeta has no phone-reachable home.
    setEffectivePermissions({ "session.read": "team" }, false);
  } else if (scenario === "limited-3") {
    // workspace + teams + settings (board is hidden by its missing keys).
    setEffectivePermissions({ "session.read": "team", "team_bot.read": "team" }, false);
  } else {
    setEffectivePermissions({}, true);
  }
  if (scenario === "kit") store.route.set("kit");
}

const { App } = await import("../../App");
mount(App);
