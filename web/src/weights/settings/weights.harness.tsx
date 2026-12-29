// TUI harness for the settings Weights (issue #717, change keel-ui-composition).
//
// Mounts one settings Weight per declared machine state. Each Weight receives
// the state's input facts from `./fixtures.ts` and derives the state through
// its pure machine (`resolve*State`) — no `state` prop bypass, no render rule
// copied into the harness. The production section still renders underneath.
import { host, mount, Text, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { color, space } from "../../ui/kit";
import { SettingsFrameWeight, SettingsGateWeight } from "./frame-weight";
import { SettingsModelsWeight } from "./models-weight";
import { SettingsSecretsWeight } from "./secrets-weight";
import { SettingsAboutWeight } from "./about-weight";
import { SettingsUpdateWeight } from "./update-weight";
import { SettingsProviderFormWeight } from "./provider-form-weight";
import {
  SettingsAccountWeight,
  SettingsCapabilitiesWeight,
  SettingsCheckpointsWeight,
  SettingsDevicesWeight,
  SettingsPluginsWeight,
  SettingsSkillsWeight,
  SettingsStorageWeight,
  SettingsTeamWeight,
} from "./section-weights";
import { SettingsAppearanceWeight } from "./appearance-weight";
import { SettingsGeneralWeight } from "./general-weight";
import { SettingsShortcutsWeight } from "./shortcuts-weight";
import {
  ABOUT_BASE,
  ABOUT_PREVIEW_FACTS,
  ACCOUNT_PREVIEW_FACTS,
  APPEARANCE_PREVIEW_FACTS,
  CAPABILITIES_PREVIEW_FACTS,
  CHECKPOINTS_PREVIEW_FACTS,
  DEVICES_PREVIEW_FACTS,
  FRAME_PREVIEW_FACTS,
  GATE_PREVIEW_FACTS,
  GENERAL_PREVIEW_FACTS,
  MODELS_BASE,
  MODELS_PREVIEW_FACTS,
  PLUGINS_PREVIEW_FACTS,
  PROVIDER_FORM_BASE,
  PROVIDER_FORM_PREVIEW_FACTS,
  SECRETS_BASE,
  SECRETS_PREVIEW_FACTS,
  SKILLS_PREVIEW_FACTS,
  STORAGE_PREVIEW_FACTS,
  TEAM_PREVIEW_FACTS,
  UPDATE_BASE,
  UPDATE_PREVIEW_FACTS,
} from "./fixtures";
import type { AboutState } from "./about.machine";
import type { AccountState } from "./account.machine";
import type { AppearanceState } from "./appearance.machine";
import type { CapabilitiesState } from "./capabilities.machine";
import type { CheckpointsState } from "./checkpoints.machine";
import type { DevicesState } from "./devices.machine";
import type { FrameState } from "./frame.machine";
import type { GateState } from "./gate.machine";
import type { GeneralState } from "./general.machine";
import type { ModelsState } from "./models.machine";
import type { PluginsState } from "./plugins.machine";
import type { ProviderFormState } from "./provider-form.machine";
import type { SecretsState } from "./secrets.machine";
import type { SkillsState } from "./skills.machine";
import type { StorageState } from "./storage.machine";
import type { TeamState } from "./team.machine";
import type { UpdateStateName } from "./update.machine";

void restoreAppearance();

function WeightFor(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  if (weight() === "frame") {
    return (
      <SettingsFrameWeight
        activeSection={() => null}
        activeGroup={() => "models"}
        onSelectSection={() => {}}
        onHome={() => {}}
        onBack={() => {}}
        breadcrumb={() => ["设置"]}
        facts={FRAME_PREVIEW_FACTS[state() as FrameState]}
        testID="weight-settings-frame-harness"
      >
        <View />
      </SettingsFrameWeight>
    );
  }
  if (weight() === "section-gate") {
    return (
      <SettingsGateWeight section="models" facts={GATE_PREVIEW_FACTS[state() as GateState]}>
        <Text testID="weight-settings-gate-body">gate body</Text>
      </SettingsGateWeight>
    );
  }
  if (weight() === "models") {
    return <SettingsModelsWeight facts={{ ...MODELS_BASE, ...MODELS_PREVIEW_FACTS[state() as ModelsState] }} />;
  }
  if (weight() === "secrets") {
    return <SettingsSecretsWeight facts={{ ...SECRETS_BASE, ...SECRETS_PREVIEW_FACTS[state() as SecretsState] }} />;
  }
  if (weight() === "about") {
    return <SettingsAboutWeight facts={{ ...ABOUT_BASE, ...ABOUT_PREVIEW_FACTS[state() as AboutState] }} />;
  }
  if (weight() === "update") {
    return <SettingsUpdateWeight facts={{ ...UPDATE_BASE, ...UPDATE_PREVIEW_FACTS[state() as UpdateStateName] }} />;
  }
  if (weight() === "provider-form") {
    return (
      <SettingsProviderFormWeight
        facts={{ ...PROVIDER_FORM_BASE, ...PROVIDER_FORM_PREVIEW_FACTS[state() as ProviderFormState] }}
      />
    );
  }
  if (weight() === "account") return <SettingsAccountWeight facts={ACCOUNT_PREVIEW_FACTS[state() as AccountState]} />;
  if (weight() === "appearance") {
    return (
      <SettingsAppearanceWeight facts={{ preference: APPEARANCE_PREVIEW_FACTS[state() as AppearanceState] }} />
    );
  }
  if (weight() === "general") {
    return <SettingsGeneralWeight facts={{ enabled: GENERAL_PREVIEW_FACTS[state() as GeneralState] }} />;
  }
  if (weight() === "shortcuts") return <SettingsShortcutsWeight />;
  if (weight() === "team") return <SettingsTeamWeight facts={TEAM_PREVIEW_FACTS[state() as TeamState]} />;
  if (weight() === "capabilities") {
    return <SettingsCapabilitiesWeight facts={CAPABILITIES_PREVIEW_FACTS[state() as CapabilitiesState]} />;
  }
  if (weight() === "devices") return <SettingsDevicesWeight facts={DEVICES_PREVIEW_FACTS[state() as DevicesState]} />;
  if (weight() === "storage") return <SettingsStorageWeight facts={STORAGE_PREVIEW_FACTS[state() as StorageState]} />;
  if (weight() === "checkpoints") {
    return <SettingsCheckpointsWeight facts={CHECKPOINTS_PREVIEW_FACTS[state() as CheckpointsState]} />;
  }
  if (weight() === "skills") return <SettingsSkillsWeight facts={SKILLS_PREVIEW_FACTS[state() as SkillsState]} />;
  if (weight() === "plugins") return <SettingsPluginsWeight facts={PLUGINS_PREVIEW_FACTS[state() as PluginsState]} />;
  return <View testID="weight-settings-unknown" />;
}

function Body(props: { weight: string; states: string[] }) {
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      <Each of={props.states} key={(state) => state}>
        {(state) => (
          <View testID={`weight-settings-slot-${state()}`}>
            <WeightFor weight={props.weight} state={state()} />
          </View>
        )}
      </Each>
    </View>
  );
}

function Harness() {
  return (
    <View testID="weight-settings-harness" style={{ flex: 1, backgroundColor: color.background, padding: space.md }}>
      <Body
        weight={String(host.params.weight ?? "section-gate")}
        states={String(host.params.states ?? host.params.state ?? "ready").split(",")}
      />
    </View>
  );
}

mount(Harness);
