// The settings information architecture (issues #145/#161).
//
// One model, no duplicated lists: every section belongs to exactly one group,
// the group's order is the rail's order, and a group opens on its first
// section. The page, its URL (`/settings/<section>`) and the tests all read
// this one table; adding a section without a group (or dropping a section the
// rail promises) fails the pure test.
//
// Groups are the first level, sections the second: the settings home is the
// group list; a group page lists its sections beside their content; the
// content is one section's own page. 「能力」 is not a first-level destination:
// it is the read-only deployment diagnostics page inside 部署与诊断.
import type { IconName } from "../ui/icons";

export type SettingsSection =
  | "account"
  | "general"
  | "appearance"
  | "models"
  | "storage"
  | "checkpoints"
  | "devices"
  | "capabilities"
  | "secrets"
  | "plugins"
  | "skills"
  | "shortcuts"
  | "about"
  | "team";

export type SettingsGroup = "account" | "models" | "skills" | "team" | "appearance" | "deployment";

export interface SettingsGroupEntry {
  id: SettingsGroup;
  labelKey: string;
  descriptionKey: string;
  icon: IconName;
}

export interface SettingsSectionEntry {
  id: SettingsSection;
  group: SettingsGroup;
  labelKey: string;
  descriptionKey: string;
  icon: IconName;
  /** The key a page's permission face names, when the page has one. A page
   * without a key has no permission state (its content is local). */
  permission?: string;
}

/** The rail's order. The settings home renders the same order. */
export const SETTINGS_GROUPS: readonly SettingsGroupEntry[] = [
  {
    id: "account",
    labelKey: "settings.nav.group.account",
    descriptionKey: "settings.nav.group.account.description",
    icon: "shield",
  },
  {
    id: "models",
    labelKey: "settings.nav.group.models",
    descriptionKey: "settings.nav.group.models.description",
    icon: "brain",
  },
  {
    id: "skills",
    labelKey: "settings.nav.group.skills",
    descriptionKey: "settings.nav.group.skills.description",
    icon: "spark",
  },
  {
    id: "team",
    labelKey: "settings.nav.group.team",
    descriptionKey: "settings.nav.group.team.description",
    icon: "users",
  },
  {
    id: "appearance",
    labelKey: "settings.nav.group.appearance",
    descriptionKey: "settings.nav.group.appearance.description",
    icon: "sun",
  },
  {
    id: "deployment",
    labelKey: "settings.nav.group.deployment",
    descriptionKey: "settings.nav.group.deployment.description",
    icon: "activity",
  },
];

/** Every section, in the order its group lists it. The group's first entry is
 * what selecting the group opens. */
export const SETTINGS_SECTIONS: readonly SettingsSectionEntry[] = [
  {
    id: "account",
    group: "account",
    labelKey: "settings.section.account",
    descriptionKey: "settings.section.account.description",
    icon: "shield",
  },
  {
    id: "secrets",
    group: "account",
    labelKey: "settings.section.secrets",
    descriptionKey: "settings.section.secrets.description",
    icon: "key",
    permission: "secret.read.metadata",
  },
  {
    id: "models",
    group: "models",
    labelKey: "settings.section.models",
    descriptionKey: "settings.section.models.description",
    icon: "brain",
    permission: "model.read",
  },
  {
    id: "skills",
    group: "skills",
    labelKey: "settings.section.skills",
    descriptionKey: "settings.section.skills.description",
    icon: "spark",
    permission: "skill.read",
  },
  {
    id: "plugins",
    group: "skills",
    labelKey: "settings.section.plugins",
    descriptionKey: "settings.section.plugins.description",
    icon: "layers",
    permission: "plugin.read",
  },
  {
    id: "team",
    group: "team",
    labelKey: "settings.section.team",
    descriptionKey: "settings.section.team.description",
    icon: "users",
  },
  {
    id: "appearance",
    group: "appearance",
    labelKey: "settings.section.appearance",
    descriptionKey: "settings.section.appearance.description",
    icon: "sun",
  },
  {
    id: "general",
    group: "appearance",
    labelKey: "settings.section.general",
    descriptionKey: "settings.section.general.description",
    icon: "settings",
  },
  {
    id: "shortcuts",
    group: "appearance",
    labelKey: "settings.section.shortcuts",
    descriptionKey: "settings.section.shortcuts.description",
    icon: "keyboard",
  },
  {
    id: "storage",
    group: "deployment",
    labelKey: "settings.section.storage",
    descriptionKey: "settings.section.storage.description",
    icon: "database",
  },
  {
    id: "checkpoints",
    group: "deployment",
    labelKey: "settings.section.checkpoints",
    descriptionKey: "settings.section.checkpoints.description",
    icon: "clock",
    permission: "session.read",
  },
  {
    id: "devices",
    group: "deployment",
    labelKey: "settings.section.devices",
    descriptionKey: "settings.section.devices.description",
    icon: "wifi",
    permission: "device.read",
  },
  {
    id: "capabilities",
    group: "deployment",
    labelKey: "settings.section.capabilities",
    descriptionKey: "settings.section.capabilities.description",
    icon: "activity",
    permission: "model.read",
  },
  {
    id: "about",
    group: "deployment",
    labelKey: "settings.section.about",
    descriptionKey: "settings.section.about.description",
    icon: "info",
  },
];

/** The settings default when neither the URL nor the device names one. */
export const DEFAULT_SETTINGS_SECTION: SettingsSection = "models";

export function isSettingsSection(value: string): value is SettingsSection {
  return SETTINGS_SECTIONS.some((entry) => entry.id === value);
}

export function settingsSectionEntry(section: SettingsSection): SettingsSectionEntry {
  const entry = SETTINGS_SECTIONS.find((candidate) => candidate.id === section);
  if (!entry) throw new Error(`settings: section ${section} has no entry`);
  return entry;
}

export function settingsGroupOf(section: SettingsSection): SettingsGroup {
  return settingsSectionEntry(section).group;
}

export function settingsSectionLabelKey(section: SettingsSection): string {
  return settingsSectionEntry(section).labelKey;
}

export function settingsSectionsOfGroup(group: SettingsGroup): SettingsSectionEntry[] {
  return SETTINGS_SECTIONS.filter((entry) => entry.group === group);
}

export function defaultSectionOfGroup(group: SettingsGroup): SettingsSection {
  const first = settingsSectionsOfGroup(group)[0];
  if (!first) throw new Error(`settings: group ${group} has no section`);
  return first.id;
}

export function settingsGroupEntry(group: SettingsGroup): SettingsGroupEntry {
  const entry = SETTINGS_GROUPS.find((candidate) => candidate.id === group);
  if (!entry) throw new Error(`settings: group ${group} has no entry`);
  return entry;
}

/** The group a URI segment names, or null. An unknown section never guesses a
 * group: the page renders the settings home instead of a wrong destination. */
export function settingsGroupForPathSegment(segment: string | null | undefined): SettingsGroup | null {
  if (!segment || !isSettingsSection(segment)) return null;
  return settingsGroupOf(segment);
}
