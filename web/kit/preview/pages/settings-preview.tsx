// Preview-only page wrapper: the real SettingsScreen / SettingsFrame / section
// bodies over the real store + fixture (web/kit/preview/pages/app-fixture.ts).
// One entry point per page-level composite: the screen names the section and
// state through `props`, and the real screen renders its own faces.
import { cleanup, effect, View, type ViewStyle } from "nsh";
import { color } from "../../../src/ui/kit";
import { SettingsScreen as ProductionSettingsScreen } from "../../../src/screens/settings";
import { SettingsFrame as ProductionSettingsFrame } from "../../../src/screens/settings-frame";
import { SettingsHomeGroups } from "../../../src/screens/settings-frame";
import { ModelsSection, SecretsSection, AccountSection } from "../../../src/screens/settings";
import { DevicesSection } from "../../../src/screens/settings-devices";
import { store } from "../../../src/data/store";
import { applyFixturePermissions, bootAppFixture, resetAppPreview, setAppFixtureFailure, setAppFixtureRoutes } from "./app-fixture";

const frameStyle = (): ViewStyle => ({ width: "100%", flex: 1, minHeight: 0, overflow: "hidden", backgroundColor: color.background });

/** SettingsScreen: the settings page at a real section, driven by the fixture
 * store. loading/empty/error/permission states are produced by the real store
 * signals the screen reads (settingsLoading / empty providers / settingsError /
 * a stripped model.read permission). */
export function SettingsScreen(props: { state?: string; section?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const section = () => props.section ?? "models";
  effect(() => {
    const current = state();
    void (async () => {
      await bootAppFixture();
      resetAppPreview();
      await applyFixturePermissions(
        current === "permission-denied" || current === "disabled" ? ["model.read", "secret.read.metadata"] : [],
      );
      if (current === "loading") {
        store.settings.set(null);
        store.settingsLoading.set(true);
        store.providers.set([]);
        store.models.set([]);
        store.registryLoaded.set(false);
      } else if (current === "empty") {
        // A deployment with no configured providers/selection answers the real
        // routes with empty documents; the screen's own ModelsSection shows
        // its "还没有默认模型" face (not the fixture's sample providers).
        setAppFixtureRoutes({
          "/v1/settings/models": { body: { revision: 1, source: "deployment", document: { providers: [] }, issues: [] } },
          "/v1/providers": { body: { providers: [], issues: [] } },
          "/v1/models": { body: { models: [], issues: [], enforcement: { toolCall: false, media: false } } },
        });
      } else if (current === "error") {
        // The real read path fails: /v1/settings/models + /v1/providers +
        // /v1/models answer a scripted 502 like a broken server would, so the
        // screen's own loadModelsPanel records the error (not a painted one).
        setAppFixtureFailure({ routes: ["/v1/settings/models", "/v1/providers", "/v1/models"], status: 502, error: "模型配置不可用（示例错误）：无法连接服务。" });
        store.settingsLoading.set(false);
        store.settings.set(null);
        store.settingsError.set(null);
      }
      store.openSettingsSection(section());
    })();
    cleanup(() => resetAppPreview());
  });
  return (
    <View testID="preview-page-settings-screen" accessibilityLabel={`SettingsScreen 页面预览 · ${state()}`} style={frameStyle()}>
      <ProductionSettingsScreen />
    </View>
  );
}

/** SettingsFrame: the content frame with the two-level nav tree and home
 * groups, at the home (section null) or one section. */
export function SettingsFrame(props: { state?: string; section?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const section = () => (props.section ?? null) as "models" | null;
  effect(() => {
    void (async () => { await bootAppFixture(); resetAppPreview(); await applyFixturePermissions(); })();
    cleanup(() => resetAppPreview());
  });
  return (
    <View testID="preview-page-settings-frame" accessibilityLabel={`SettingsFrame 页面预览 · ${state()}`} style={frameStyle()}>
      <ProductionSettingsFrame
        activeSection={() => section()}
        activeGroup={() => "models"}
        onSelectSection={() => {}}
        onHome={() => {}}
        onBack={() => {}}
        breadcrumb={() => ["设置", "模型与 Provider", "模型接入"]}
      >
        <View testID="settings-section-body" style={{ flexDirection: "column" }}>
          <If when={section() === null} else={<ModelsSection />}>
            <SettingsHomeGroups activeGroup={() => "models"} activeSection={() => null} onSelectGroup={() => {}} onSelectSection={() => {}} />
          </If>
        </View>
      </ProductionSettingsFrame>
    </View>
  );
}

/** A real settings section body under the fixture store (Models / Secrets /
 * Account / Devices), for the section-level composites. */
export function SettingsSectionPreview(props: { state?: string; section?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const section = () => props.section ?? "models";
  effect(() => {
    const current = state();
    void (async () => {
      await bootAppFixture();
      resetAppPreview();
      await applyFixturePermissions(current === "permission-denied" || current === "disabled" ? ["model.read", "secret.read.metadata"] : []);
      if (current === "loading") {
        store.settingsLoading.set(true);
        store.secretsLoading.set(true);
      } else if (current === "empty") {
        store.settingsLoading.set(false);
        store.secretsLoading.set(false);
        store.secrets.set([]);
        store.settings.set({ revision: 1, source: "deployment", document: { providers: [] }, issues: [] });
      } else if (current === "error") {
        store.settingsLoading.set(false);
        store.secretsLoading.set(false);
        store.settingsError.set("模型配置不可用（示例错误）：无法连接服务。");
        store.secretsError.set("密钥读取失败（示例错误）");
      } else {
        store.settingsLoading.set(false);
        store.settingsError.set(null);
        store.secretsError.set(null);
        if (section() === "models") void store.loadModelsPanel();
        if (section() === "secrets") void store.loadSecrets();
      }
    })();
    cleanup(() => resetAppPreview());
  });
  return (
    <View testID="preview-page-settings-section" accessibilityLabel={`SettingsSection 页面预览 · ${section()} · ${state()}`} style={frameStyle()}>
      <If when={section() === "secrets"} else={<If when={section() === "account"} else={<If when={section() === "devices"} else={<ModelsSection />}><DevicesSection /></If>}><AccountSection /></If>}>
        <SecretsSection />
      </If>
    </View>
  );
}
