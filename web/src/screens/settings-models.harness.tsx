import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · settings「模型接入」— the section alone, on the fixture
// transport.
//
// The launch parameter `host.params.fixture === true` is the one way the
// store swaps in the development transport (the same switch App.tsx's tests
// use), so the assertions exercise the real store, the real `ModelsSection`
// and the fixture's model document — not a second fake client.
import { Scroll, cleanup, effect, host, mount, platform, signal, View } from "nsh";
import { store } from "../data/store";
import { can, permissionsLoaded, resetPermissions, setEffectivePermissions } from "../data/permissions";
import { SETTINGS_CONTENT_MAX_WIDTH_PX, color } from "../ui/kit";
import { ModelsSection, SecretsSection } from "./settings";

function Harness() {
  // The transport is chosen by the store's boot probe; wait for it to settle,
  // then load the four resources the section shows (document, providers,
  // models, secrets — the editor's direct-credential preview reads the
  // secret list). The load leaves the effect's own turn so a mount-time signal
  // write never lands inside the tree's first render.
  const secretsUnavailable = host.params?.secretsUnavailable === true;
  // The permission face's trigger: the fixture whoami grants `model.read`, so
  // a caller without it clears the effective set once the grant lands (the
  // identity itself stays known, as a real 403 tenant's would). TUI tests pass
  // it as a launch parameter; a packaged browser page passes `?denyModelRead=1`
  // in its query string (the same split `?fixture=1` already has).
  const queryDeniesModelRead = signal(false);
  effect(() => {
    if (!host.available()) return;
    void (async () => {
      try {
        const route = await host.call<{ search?: string }>("keel.route", {}, { timeout: 1200 });
        const search = new URLSearchParams(route?.search ?? "");
        if (search.get("denyModelRead") === "1") queryDeniesModelRead.set(true);
      } catch {
        /* a host without the route keeps the launch parameter */
      }
    })();
  });
  const denyModelRead = () => host.params?.denyModelRead === true || queryDeniesModelRead();
  effect(() => {
    if (!denyModelRead()) return;
    if (permissionsLoaded() && can("model.read")) setEffectivePermissions({}, false);
  });
  // The window `finishSignIn` creates before whoami answers: the session
  // account is published and the permission set is cleared (not yet read). A
  // permitted reader must keep the normal page; the permission face waits for
  // `permissionsLoaded()`.
  const permissionsPending = host.params?.permissionsPending === true;
  effect(() => {
    if (!permissionsPending) return;
    if (!store.identity()) return;
    if (permissionsLoaded()) resetPermissions();
  });
  const forcedSettingsError =
    typeof host.params?.settingsError === "string" ? host.params.settingsError : null;
  // The denied/error face of the add sheet: force the same message the store
  // records for a 403/transport failure, and keep it there across a reload.
  effect(() => {
    if (!forcedSettingsError) return;
    if (store.settingsError() !== forcedSettingsError) store.settingsError.set(forcedSettingsError);
  });
  const loadingHold = host.params?.loading === true;
  effect(() => {
    if (loadingHold) store.settingsLoading.set(true);
  });
  effect(() => {
    if (store.mode() === "checking" || loadingHold) return;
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
      style={{ flex: 1, backgroundColor: color.background }}
    >
      {/* The real page's content column: max-w-4xl, centered. The harness has
          no settings shell, so without this a 1280 window would draw a 1250px
          card; the evidence screenshots would not match the product. */}
      <View
        style={{
          width: "100%",
          maxWidth: SETTINGS_CONTENT_MAX_WIDTH_PX,
          marginHorizontal: "auto",
          flexDirection: "column",
          padding: 8,
        }}
      >
        <ModelsSection />
        <If when={showSecrets}>
          <SecretsSection />
        </If>
      </View>
    </Scroll>
  );
}

void restoreAppearance();
mount(Harness);
