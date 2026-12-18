import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · settings「密钥」— the section alone, on the fixture transport.
//
// `host.params.fixture === true` swaps in the development transport (the same
// switch App.tsx's tests use), so the assertions exercise the real store and the
// real `SecretsSection`. The demo seeds one long-preview row, one fixed-mask row
// and one legacy row with no preview (the 「已保存」 state).
import { cleanup, effect, host, mount, View } from "nsh";
import { t } from "nsh/i18n";
import { color } from "../ui/kit";
import { store } from "../data/store";
import { SecretsSection } from "./settings";
import { SystemBar } from "./system-bar";
import { SettingsFrame } from "./settings-frame";
import { settingsGroupEntry, settingsGroupOf, settingsSectionEntry } from "./settings-nav";
import { seedEvidenceChrome } from "./evidence-chrome";

const scenario = (): string => String(host.params?.scenario ?? "success");
seedEvidenceChrome();

// The same breadcrumb the product passes for settings → Account & security →
// Keys/密钥, so the shell does not drift to English labels in a Chinese face.
const breadcrumb = (): string[] => [
  t("settings.title"),
  t(settingsGroupEntry(settingsGroupOf("secrets")).labelKey as Parameters<typeof t>[0]),
  t(settingsSectionEntry("secrets").labelKey as Parameters<typeof t>[0]),
];

function Harness() {
  effect(() => {
    if (store.mode() === "checking") return;
    // The system bar names the route it is on; a standalone harness must say
    // Settings, not the default Work/工作台.
    if (store.route() !== "settings") store.route.set("settings");
    if (scenario() === "loading") {
      store.secretsLoading.set(true);
      return;
    }
    const timer = setTimeout(() => {
      void store.loadSecrets().then(() => {
        const apply = () => {
          if (scenario() === "error") store.secretsError.set(t("common.serviceUnavailable"));
          if (scenario() === "empty") store.secrets.set([]);
          // This face is not a permission denial: the deployment simply has no
          // secret box (KEEL_SECRET_KEY unset). Name it what it is.
          if (scenario() === "storage-disabled") {
            store.secretsAvailable.set(false);
            store.secretsReason.set("tenant secret storage is not enabled: KEEL_SECRET_KEY is not configured");
          }
        };
        apply();
      });
    }, 0);
    cleanup(() => clearTimeout(timer));
  });
  return (
    <View style={{ flex: 1, flexDirection: "column", backgroundColor: color.background }}>
      <SystemBar />
      <SettingsFrame
        activeSection={() => "secrets"}
        activeGroup={() => "account"}
        onSelectGroup={() => {}}
        onSelectSection={() => {}}
        onHome={() => {}}
        onBack={() => {}}
        breadcrumb={breadcrumb}
      >
        <SecretsSection />
      </SettingsFrame>
    </View>
  );
}

void restoreAppearance();
mount(Harness);
