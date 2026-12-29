// Settings domain preview facts (issue #717, change keel-ui-composition).
//
// One facts table per Weight machine: a fixture sets the input facts for a
// declared state and the Weight derives the state through its pure machine
// (`resolve*State`). No harness passes a state value into a component; the
// derivation stays the production path.
import type { ModelsFacts, ModelsState } from "./models.machine";
import type { ProviderFormFacts, ProviderFormState } from "./provider-form.machine";
import type { AboutFacts, AboutState } from "./about.machine";
import type { UpdateStateName } from "./update.machine";
import type { SecretsFacts, SecretsState } from "./secrets.machine";
import type { AccountFacts, AccountState } from "./account.machine";
import type { TeamFacts, TeamState } from "./team.machine";
import type { CapabilitiesFacts, CapabilitiesState } from "./capabilities.machine";
import type { DevicesFacts, DevicesState } from "./devices.machine";
import type { StorageFacts, StorageState } from "./storage.machine";
import type { CheckpointsFacts, CheckpointsState } from "./checkpoints.machine";
import type { SkillsFacts, SkillsState } from "./skills.machine";
import type { PluginsFacts, PluginsState } from "./plugins.machine";
import type { AppearanceState } from "./appearance.machine";
import type { GeneralState } from "./general.machine";
import type { FrameState } from "./frame.machine";
import type { GateState } from "./gate.machine";

export type UpdateFacts = {
  readonly canRead: boolean;
  readonly wireState: string;
  readonly busy: boolean;
  readonly error: string | null;
  readonly updateAvailable: boolean;
};

const NO = false;

// ---- frame / gate ----------------------------------------------------------
export const FRAME_PREVIEW_FACTS: Record<FrameState, { viewportWidth: number; hasSection: boolean; sheetOpen: boolean }> = {
  docked: { viewportWidth: 1280, hasSection: NO, sheetOpen: NO },
  home: { viewportWidth: 1024, hasSection: NO, sheetOpen: NO },
  section: { viewportWidth: 1024, hasSection: true, sheetOpen: NO },
  "sheet-open": { viewportWidth: 1024, hasSection: true, sheetOpen: true },
};

export const GATE_PREVIEW_FACTS: Record<GateState, { hasPermissionKey: boolean; permissionsLoaded: boolean; allowed: boolean }> = {
  loading: { hasPermissionKey: true, permissionsLoaded: NO, allowed: NO },
  permission: { hasPermissionKey: true, permissionsLoaded: true, allowed: NO },
  ready: { hasPermissionKey: true, permissionsLoaded: true, allowed: true },
};

// ---- models ----------------------------------------------------------------
export const MODELS_BASE: ModelsFacts = {
  denied: NO,
  loaded: true,
  loading: NO,
  loadError: NO,
  providerCount: 2,
  dialogOpen: NO,
  dirty: NO,
  saving: NO,
  validationError: NO,
  saveError: NO,
};

export const MODELS_PREVIEW_FACTS: Record<ModelsState, Partial<ModelsFacts>> = {
  loading: { loaded: NO, loading: true },
  permission: { denied: true },
  error: { loaded: NO, loading: NO, loadError: true },
  empty: { providerCount: 0 },
  saved: {},
  "provider-editing": { dialogOpen: true },
  dirty: { dialogOpen: true, dirty: true },
  saving: { dialogOpen: true, saving: true },
  "validation-error": { dialogOpen: true, validationError: true },
};

// ---- provider form ---------------------------------------------------------
export const PROVIDER_FORM_BASE: ProviderFormFacts = {
  open: NO,
  saving: NO,
  editingError: NO,
  saveError: NO,
  confirmingDelete: NO,
};

export const PROVIDER_FORM_PREVIEW_FACTS: Record<ProviderFormState, Partial<ProviderFormFacts>> = {
  closed: {},
  editing: { open: true },
  "validation-error": { open: true, editingError: true },
  saving: { open: true, saving: true },
  error: { open: true, saveError: true },
  "delete-confirm": { open: true, confirmingDelete: true },
};

// ---- about -----------------------------------------------------------------
export const ABOUT_BASE: AboutFacts = {
  loaded: true,
  hostAvailable: true,
  hostError: NO,
  online: true,
  nshVersionPresent: true,
};

export const ABOUT_PREVIEW_FACTS: Record<AboutState, Partial<AboutFacts>> = {
  loading: { loaded: NO, online: undefined },
  online: { online: true },
  offline: { online: NO },
  "unknown-online": { online: undefined },
  "no-host": { hostAvailable: NO, loaded: NO, online: undefined, nshVersionPresent: true },
  "build-missing": { nshVersionPresent: NO },
  error: { hostError: true },
};

// ---- update ----------------------------------------------------------------
export const UPDATE_BASE: UpdateFacts = {
  canRead: true,
  wireState: "idle",
  busy: NO,
  error: null,
  updateAvailable: NO,
};

export const UPDATE_PREVIEW_FACTS: Record<UpdateStateName, Partial<UpdateFacts>> = {
  permission: { canRead: NO },
  idle: {},
  checking: { wireState: "checking", busy: true },
  available: { wireState: "available", updateAvailable: true },
  "up-to-date": { wireState: "up-to-date" },
  downloading: { wireState: "downloading", busy: true },
  "restart-required": { wireState: "restart-required" },
  error: { wireState: "error", error: "update-check-failed" },
};

// ---- secrets ---------------------------------------------------------------
export const SECRETS_BASE: SecretsFacts = {
  available: true,
  loading: NO,
  error: NO,
  count: 1,
  busy: NO,
  actionError: NO,
  confirming: NO,
  dirty: NO,
};

export const SECRETS_PREVIEW_FACTS: Record<SecretsState, Partial<SecretsFacts>> = {
  loading: { loading: true, count: 0 },
  unavailable: { available: NO, count: 0 },
  error: { error: true, count: 0 },
  empty: { count: 0 },
  listing: {},
  editing: { dirty: true },
  saving: { busy: true },
  "save-error": { actionError: true },
  "delete-confirm": { confirming: true },
};

// ---- account ---------------------------------------------------------------
export const ACCOUNT_PREVIEW_FACTS: Record<AccountState, AccountFacts> = {
  loading: { identityKnown: NO, localAdmin: NO, logoutPending: NO },
  "signed-in": { identityKnown: true, localAdmin: NO, logoutPending: NO },
  "local-admin": { identityKnown: true, localAdmin: true, logoutPending: NO },
  "logout-pending": { identityKnown: true, localAdmin: NO, logoutPending: true },
};

// ---- appearance / general / shortcuts --------------------------------------
export const APPEARANCE_PREVIEW_FACTS: Record<AppearanceState, AppearanceState> = { system: "system", light: "light", dark: "dark" };
export const GENERAL_PREVIEW_FACTS: Record<GeneralState, boolean> = { off: NO, on: true };

// ---- team ------------------------------------------------------------------
export const TEAM_PREVIEW_FACTS: Record<TeamState, TeamFacts> = {
  loading: { permissionsLoaded: true, anyDoor: true, pending: true, failure: NO },
  permission: { permissionsLoaded: true, anyDoor: NO, pending: NO, failure: NO },
  error: { permissionsLoaded: true, anyDoor: true, pending: NO, failure: true },
  success: { permissionsLoaded: true, anyDoor: true, pending: NO, failure: NO },
};

// ---- capabilities ----------------------------------------------------------
export const CAPABILITIES_PREVIEW_FACTS: Record<CapabilitiesState, CapabilitiesFacts> = {
  loading: { loading: true, notice: null },
  ready: { loading: NO, notice: null },
  auth: { loading: NO, notice: "auth" },
  unsupported: { loading: NO, notice: "unsupported" },
  unreachable: { loading: NO, notice: "unreachable" },
};

// ---- devices ---------------------------------------------------------------
export const DEVICES_PREVIEW_FACTS: Record<DevicesState, DevicesFacts> = {
  loading: { loading: true, notice: null, deviceCount: 0 },
  permission: { loading: NO, notice: "permission", deviceCount: 0 },
  error: { loading: NO, notice: "error", deviceCount: 0 },
  empty: { loading: NO, notice: null, deviceCount: 0 },
  ready: { loading: NO, notice: null, deviceCount: 2 },
};

// ---- storage ---------------------------------------------------------------
export const STORAGE_PREVIEW_FACTS: Record<StorageState, StorageFacts> = {
  loading: { started: NO, loading: NO, mountsLoaded: NO, failureKind: null, writable: NO },
  error: { started: true, loading: NO, mountsLoaded: NO, failureKind: "network", writable: NO },
  "not-wired": { started: true, loading: NO, mountsLoaded: NO, failureKind: "not-wired", writable: NO },
  permission: { started: true, loading: NO, mountsLoaded: true, failureKind: "permission", writable: NO },
  readonly: { started: true, loading: NO, mountsLoaded: true, failureKind: null, writable: NO },
  ready: { started: true, loading: NO, mountsLoaded: true, failureKind: null, writable: true },
};

// ---- checkpoints -----------------------------------------------------------
export const CHECKPOINTS_PREVIEW_FACTS: Record<CheckpointsState, CheckpointsFacts> = {
  "permission-read": { canRead: NO, canWrite: NO, sessionCount: 1, loading: NO, error: NO, viewLoaded: NO, saving: NO },
  "permission-write": { canRead: true, canWrite: NO, sessionCount: 1, loading: NO, error: NO, viewLoaded: true, saving: NO },
  loading: { canRead: true, canWrite: true, sessionCount: 1, loading: true, error: NO, viewLoaded: NO, saving: NO },
  empty: { canRead: true, canWrite: true, sessionCount: 0, loading: NO, error: NO, viewLoaded: NO, saving: NO },
  error: { canRead: true, canWrite: true, sessionCount: 1, loading: NO, error: true, viewLoaded: NO, saving: NO },
  saving: { canRead: true, canWrite: true, sessionCount: 1, loading: NO, error: NO, viewLoaded: true, saving: true },
  ready: { canRead: true, canWrite: true, sessionCount: 1, loading: NO, error: NO, viewLoaded: true, saving: NO },
};

// ---- skills / plugins ------------------------------------------------------
export const SKILLS_PREVIEW_FACTS: Record<SkillsState, SkillsFacts> = {
  loading: { loading: true, error: NO, loaded: NO, skillCount: 0, actionError: NO },
  error: { loading: NO, error: true, loaded: NO, skillCount: 0, actionError: NO },
  empty: { loading: NO, error: NO, loaded: true, skillCount: 0, actionError: NO },
  "action-error": { loading: NO, error: NO, loaded: true, skillCount: 2, actionError: true },
  ready: { loading: NO, error: NO, loaded: true, skillCount: 2, actionError: NO },
};

export const PLUGINS_PREVIEW_FACTS: Record<PluginsState, PluginsFacts> = {
  loading: { loading: true, error: NO, pluginCount: 0 },
  error: { loading: NO, error: true, pluginCount: 0 },
  empty: { loading: NO, error: NO, pluginCount: 0 },
  ready: { loading: NO, error: NO, pluginCount: 1 },
};
