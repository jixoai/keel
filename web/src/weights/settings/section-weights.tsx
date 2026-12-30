// Section Weights — each composes the production settings section (the moved
// `./screen.tsx` / `./*-panel.tsx` panels inside this domain) and projects its
// pure machine state from the store's real facts (issue #717). No local signal,
// no copied UI: the machine owns the state derivation, the component only
// reads `state()`.
import { store } from "../../data/store";
import { can, canAny, permissionsLoaded } from "../../data/permissions";
import { botAccess } from "../../data/bots";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";
import { machine as accountMachine, resolveAccountState, type AccountEvent, type AccountFacts, type AccountState } from "./account.machine";
import { machine as teamMachine, resolveTeamState, type TeamEvent, type TeamFacts, type TeamState } from "./team.machine";
import { machine as capabilitiesMachine, resolveCapabilitiesState, type CapabilitiesEvent, type CapabilitiesFacts, type CapabilitiesState } from "./capabilities.machine";
import { machine as devicesMachine, resolveDevicesState, type DevicesEvent, type DevicesFacts, type DevicesState } from "./devices.machine";
import { machine as storageMachine, resolveStorageState, type StorageEvent, type StorageFacts, type StorageState } from "./storage.machine";
import { machine as checkpointsMachine, resolveCheckpointsState, type CheckpointsEvent, type CheckpointsFacts, type CheckpointsState } from "./checkpoints.machine";
import { machine as skillsMachine, resolveSkillsState, type SkillsEvent, type SkillsFacts, type SkillsState } from "./skills.machine";
import { machine as pluginsMachine, resolvePluginsState, type PluginsEvent, type PluginsFacts, type PluginsState } from "./plugins.machine";
import {
  AccountSection,
  AppearanceSection,
  CapabilitiesSection,
  GeneralSection,
  PluginsSection,
  ShortcutsSection,
  TeamAccessSection,
  capabilitiesState,
  teamAccessRequestedFor,
  teamPageFailure,
} from "./screen";
import { CheckpointsSection } from "./checkpoints-panel";
import { DevicesSection, devicesState } from "./devices-panel";
import { SkillsSection } from "./skills-panel";
import { StorageSection } from "./storage-panel";

const STATE_MARKER = (weight: string, state: string) => (
  <StateMarker testID={`weight-settings-${weight}-state-${state}`} state={state} />
);

export function SettingsAccountWeight(props: { facts?: AccountFacts } = {}) {
  const storeFacts = (): AccountFacts => ({
    identityKnown: store.identity() !== null || store.localAdmin(),
    localAdmin: store.localAdmin(),
    logoutPending: store.localLogoutPending(),
  });
  const derived = (): AccountState => resolveAccountState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<AccountState, AccountEvent>(accountMachine, derived);
  return (
    <WeightRoot testID="weight-settings-account" title="SettingsAccount" state={controller.state()}>
      {STATE_MARKER("account", controller.state())}
      <AccountSection />
    </WeightRoot>
  );
}

export function SettingsTeamWeight(props: { facts?: TeamFacts } = {}) {
  const botDoor = () => canAny(["bot.read", "bot.manage"]);
  const teamDoor = () => canAny(["team_bot.read", "team_bot.manage"]);
  const anyDoor = () => botDoor() || teamDoor();
  const principal = () => `${botAccess.sessionGeneration()}:${permissionsLoaded() ? `${botDoor() ? "b" : "-"}${teamDoor() ? "t" : "-"}` : "pending"}`;
  const record = () => {
    const current = teamPageFailure();
    return current && current.principal === principal() ? current : null;
  };
  const storeFacts = (): TeamFacts => ({
    permissionsLoaded: permissionsLoaded(),
    anyDoor: anyDoor(),
    pending:
      permissionsLoaded() && anyDoor() && teamAccessRequestedFor() !== principal() ||
      (botDoor() && botAccess.botsLoading()) ||
      (teamDoor() && botAccess.teamsLoading()),
    failure: !!((botDoor() ? record()?.bot : null) ?? (teamDoor() ? record()?.team : null)),
  });
  const derived = (): TeamState => resolveTeamState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<TeamState, TeamEvent>(teamMachine, derived);
  return (
    <WeightRoot testID="weight-settings-team" title="SettingsTeam" state={controller.state()}>
      {STATE_MARKER("team", controller.state())}
      <TeamAccessSection />
    </WeightRoot>
  );
}

export function SettingsCapabilitiesWeight(props: { facts?: CapabilitiesFacts } = {}) {
  const storeFacts = (): CapabilitiesFacts => ({
    loading: capabilitiesState().loading,
    notice: capabilitiesState().notice,
  });
  const derived = (): CapabilitiesState => resolveCapabilitiesState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<CapabilitiesState, CapabilitiesEvent>(capabilitiesMachine, derived);
  return (
    <WeightRoot testID="weight-settings-capabilities" title="SettingsCapabilities" state={controller.state()}>
      {STATE_MARKER("capabilities", controller.state())}
      <CapabilitiesSection />
    </WeightRoot>
  );
}

export function SettingsDevicesWeight(props: { facts?: DevicesFacts } = {}) {
  const storeFacts = (): DevicesFacts => ({
    loading: devicesState().loading,
    notice: devicesState().notice,
    deviceCount: devicesState().devices.length,
  });
  const derived = (): DevicesState => resolveDevicesState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<DevicesState, DevicesEvent>(devicesMachine, derived);
  return (
    <WeightRoot testID="weight-settings-devices" title="SettingsDevices" state={controller.state()}>
      {STATE_MARKER("devices", controller.state())}
      <DevicesSection />
    </WeightRoot>
  );
}

export function SettingsStorageWeight(props: { facts?: StorageFacts } = {}) {
  const storeFacts = (): StorageFacts => {
    const failure = store.storageFailure();
    return {
      started: store.storageStarted(),
      loading: store.storageLoading(),
      mountsLoaded: store.storageMounts() !== null,
      failureKind: failure ? failure.kind : null,
      writable: can("storage.manage"),
    };
  };
  const derived = (): StorageState => resolveStorageState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<StorageState, StorageEvent>(storageMachine, derived);
  return (
    <WeightRoot testID="weight-settings-storage" title="SettingsStorage" state={controller.state()}>
      {STATE_MARKER("storage", controller.state())}
      <StorageSection />
    </WeightRoot>
  );
}

export function SettingsCheckpointsWeight(props: { facts?: CheckpointsFacts } = {}) {
  const storeFacts = (): CheckpointsFacts => ({
    canRead: can("session.read"),
    canWrite: can("session.write"),
    sessionCount: store.sessions().length,
    loading: store.checkpointPolicyLoading(),
    error: !!store.checkpointPolicyError(),
    viewLoaded: store.checkpointPolicy() !== null,
    saving: store.checkpointPolicySaving(),
  });
  const derived = (): CheckpointsState => resolveCheckpointsState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<CheckpointsState, CheckpointsEvent>(checkpointsMachine, derived);
  return (
    <WeightRoot testID="weight-settings-checkpoints" title="SettingsCheckpoints" state={controller.state()}>
      {STATE_MARKER("checkpoints", controller.state())}
      <CheckpointsSection />
    </WeightRoot>
  );
}

export function SettingsSkillsWeight(props: { facts?: SkillsFacts } = {}) {
  const storeFacts = (): SkillsFacts => ({
    loading: store.skillsLoading(),
    error: !!store.skillsError(),
    loaded: store.skills() !== null,
    skillCount: store.skills()?.skills?.length ?? 0,
    actionError: !!store.skillsActionError(),
  });
  const derived = (): SkillsState => resolveSkillsState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<SkillsState, SkillsEvent>(skillsMachine, derived);
  return (
    <WeightRoot testID="weight-settings-skills" title="SettingsSkills" state={controller.state()}>
      {STATE_MARKER("skills", controller.state())}
      <SkillsSection />
    </WeightRoot>
  );
}

export function SettingsPluginsWeight(props: { facts?: PluginsFacts } = {}) {
  const storeFacts = (): PluginsFacts => ({
    loading: store.pluginsLoading(),
    error: !!store.pluginsError(),
    pluginCount: store.plugins()?.plugins?.length ?? 0,
  });
  const derived = (): PluginsState => resolvePluginsState(props.facts ?? storeFacts());
  const controller = createDerivedWeightController<PluginsState, PluginsEvent>(pluginsMachine, derived);
  return (
    <WeightRoot testID="weight-settings-plugins" title="SettingsPlugins" state={controller.state()}>
      {STATE_MARKER("plugins", controller.state())}
      <PluginsSection />
    </WeightRoot>
  );
}
