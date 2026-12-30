// Settings domain Weight metadata (issue #717, change keel-ui-composition).
//
// The doctrine contract (PR #720): a domain manifest exports `domainWeights:
// WeightMeta[]`. Every entry names its pure machine module (`./<name>.machine`,
// `import type` only) and maps EVERY machine state to one solid-glass
// PreviewStateId (default / hover / focus / disabled / loading / empty / error).
// The ComponentsPreview lane consumes this list; components resolve separately
// from `web/src/weights/settings/*-weight.tsx`.
//
// Only the 18 production Weight components are listed here (the same count as
// the base). Runtime helper machines (sheet/fold/toggle/action/notice
// and the selection/flow machines: skills-pane, devices-tab, provider-add-step,
// provider-add-mode, provider-import, provider-import-file, device-removal) are
// store-level machines consumed inside the components; they are not standalone
// preview components and are documented in machines.test.ts, not inflated into
// the manifest count.
import type { WeightMeta } from "../types";

export const domainWeights: WeightMeta[] = [
  {
    id: "settings.frame",
    domain: "settings",
    title: "SettingsFrame",
    states: { docked: "default", home: "default", section: "default", "sheet-open": "hover" },
    machine: "./frame.machine",
  },
  {
    id: "settings.section-gate",
    domain: "settings",
    title: "SettingsSectionGate",
    states: { loading: "loading", permission: "disabled", ready: "default" },
    machine: "./gate.machine",
  },
  {
    id: "settings.models",
    domain: "settings",
    title: "SettingsModels",
    states: {
      loading: "loading",
      empty: "empty",
      error: "error",
      permission: "disabled",
      "provider-editing": "default",
      dirty: "focus",
      saving: "loading",
      saved: "default",
      "validation-error": "error",
    },
    machine: "./models.machine",
  },
  {
    id: "settings.provider-form",
    domain: "settings",
    title: "SettingsProviderForm",
    states: {
      closed: "empty",
      editing: "default",
      "validation-error": "error",
      saving: "loading",
      error: "error",
      "delete-confirm": "focus",
    },
    machine: "./provider-form.machine",
  },
  {
    id: "settings.about",
    domain: "settings",
    title: "SettingsAbout",
    states: {
      loading: "loading",
      online: "default",
      offline: "disabled",
      "unknown-online": "default",
      "no-host": "empty",
      "build-missing": "empty",
      error: "error",
    },
    machine: "./about.machine",
  },
  {
    id: "settings.update",
    domain: "settings",
    title: "SettingsUpdate",
    states: {
      permission: "disabled",
      idle: "default",
      checking: "loading",
      available: "default",
      "up-to-date": "default",
      downloading: "loading",
      "restart-required": "focus",
      error: "error",
    },
    machine: "./update.machine",
  },
  {
    id: "settings.secrets",
    domain: "settings",
    title: "SettingsSecrets",
    states: {
      loading: "loading",
      unavailable: "disabled",
      error: "error",
      empty: "empty",
      listing: "default",
      editing: "focus",
      saving: "loading",
      "save-error": "error",
      "delete-confirm": "hover",
    },
    machine: "./secrets.machine",
  },
  {
    id: "settings.account",
    domain: "settings",
    title: "SettingsAccount",
    states: { loading: "loading", "signed-in": "default", "local-admin": "default", "logout-pending": "error" },
    machine: "./account.machine",
  },
  {
    id: "settings.appearance",
    domain: "settings",
    title: "SettingsAppearance",
    states: { system: "default", light: "default", dark: "default" },
    machine: "./appearance.machine",
  },
  {
    id: "settings.general",
    domain: "settings",
    title: "SettingsGeneral",
    states: { off: "disabled", on: "default" },
    machine: "./general.machine",
  },
  {
    id: "settings.shortcuts",
    domain: "settings",
    title: "SettingsShortcuts",
    states: { readonly: "default" },
    machine: "./shortcuts.machine",
  },
  {
    id: "settings.team",
    domain: "settings",
    title: "SettingsTeam",
    states: { loading: "loading", permission: "disabled", error: "error", success: "default" },
    machine: "./team.machine",
  },
  {
    id: "settings.capabilities",
    domain: "settings",
    title: "SettingsCapabilities",
    states: {
      loading: "loading",
      ready: "default",
      auth: "disabled",
      unsupported: "disabled",
      unreachable: "error",
    },
    machine: "./capabilities.machine",
  },
  {
    id: "settings.devices",
    domain: "settings",
    title: "SettingsDevices",
    states: { loading: "loading", permission: "disabled", error: "error", empty: "empty", ready: "default" },
    machine: "./devices.machine",
  },
  {
    id: "settings.storage",
    domain: "settings",
    title: "SettingsStorage",
    states: {
      loading: "loading",
      error: "error",
      "not-wired": "disabled",
      permission: "disabled",
      readonly: "disabled",
      ready: "default",
    },
    machine: "./storage.machine",
  },
  {
    id: "settings.checkpoints",
    domain: "settings",
    title: "SettingsCheckpoints",
    states: {
      "permission-read": "disabled",
      "permission-write": "disabled",
      loading: "loading",
      empty: "empty",
      error: "error",
      saving: "loading",
      ready: "default",
    },
    machine: "./checkpoints.machine",
  },
  {
    id: "settings.skills",
    domain: "settings",
    title: "SettingsSkills",
    states: { loading: "loading", error: "error", empty: "empty", "action-error": "error", ready: "default" },
    machine: "./skills.machine",
  },
  {
    id: "settings.plugins",
    domain: "settings",
    title: "SettingsPlugins",
    states: { loading: "loading", error: "error", empty: "empty", ready: "default" },
    machine: "./plugins.machine",
  },
];

export default domainWeights;
