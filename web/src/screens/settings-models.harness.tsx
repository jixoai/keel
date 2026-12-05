// TUI harness · settings「模型接入」— the section alone, on the fixture
// transport.
//
// The launch parameter `host.params.fixture === true` is the one way the
// store swaps in the development transport (the same switch App.tsx's tests
// use), so the assertions exercise the real store, the real `ModelsSection`
// and the fixture's model document — not a second fake client.
import { Scroll, cleanup, effect, host, mount, platform, View } from "nsh";
import { store } from "../data/store";
import { ModelsSection, SecretsSection } from "./settings";

function Harness() {
  // The transport is chosen by the store's boot probe; wait for it to settle,
  // then load the four resources the section shows (document, providers,
  // models, secrets — the editor's direct-credential preview reads the
  // secret list). The load leaves the effect's own turn so a mount-time signal
  // write never lands inside the tree's first render.
  const secretsUnavailable = host.params?.secretsUnavailable === true;
  const forcedSettingsError =
    typeof host.params?.settingsError === "string" ? host.params.settingsError : null;
  // The denied/error face of the add sheet: force the same message the store
  // records for a 403/transport failure, and keep it there across a reload.
  effect(() => {
    if (!forcedSettingsError) return;
    if (store.settingsError() !== forcedSettingsError) store.settingsError.set(forcedSettingsError);
  });
  effect(() => {
    if (store.mode() === "checking") return;
    const timer = setTimeout(() => {
      void store.loadModelsPanel();
      void store.loadSecrets().then(() => {
        if (!secretsUnavailable) return;
        store.secretsAvailable.set(false);
        store.secretsReason.set("tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured");
      });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  // A dialog may refresh the secret list after the harness's first load (the
  // add sheet does). The harness's "no secret box" deployment must stay that
  // way, so the forced answer wins over every later fixture refresh — just as
  // the real server's `available:false` would.
  effect(() => {
    if (!secretsUnavailable) return;
    if (store.secretsAvailable()) store.secretsAvailable.set(false);
    if (store.secretsReason() !== "tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured") {
      store.secretsReason.set("tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured");
    }
  });
  // A test that asserts the tenant secret rows mounts the 密钥 section too; the
  // provider add flow's cleanup tests need to see the list, not only the card.
  const showSecrets = host.params?.secretsHarness === true;
  // The section is taller than the test viewport (each provider card carries
  // its resolved facts); the real page scrolls, so the harness does too — a
  // bottom action is reached the way a reader reaches it.
  return (
    // The host the app runs as rides on the scroll's accessible name, so a
    // picker test can tell a scripted headless engine from a real terminal or
    // web host without adding a line that would shift scroll positions.
    <Scroll
      testID="settings-models-scroll"
      accessibilityLabel={`target=${platform.idiom}:${platform.os}`}
      style={{ flex: 1 }}
    >
      <View style={{ flexDirection: "column", padding: 8 }}>
        <ModelsSection />
        <If when={showSecrets}>
          <SecretsSection />
        </If>
      </View>
    </Scroll>
  );
}

mount(Harness);
