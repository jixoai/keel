// The settings information architecture (moved into the settings Weight domain
// by the #717 cleanup lane; `screens/settings-nav.ts` is a compatibility shim).
// (issues #145/#161).
//
// One model, no duplicated lists: every section belongs to exactly one group,
// the group's order is the tree's group order, and a group opens on its first
// section. The page, its URL (`/settings/<section>`) and the tests all read
// this one table; adding a section without a group (or dropping a section the
// nav promises) fails the pure test.
//
// Groups are the first level, sections the second: the navigation tree lists
// the groups with their sections nested directly under them (#672), and one
// section's body is the content column. 「能力」 is not a first-level
// destination: it is the read-only deployment diagnostics page inside 部署与诊断.
import type { IconName } from "../../ui/icons";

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
  /** A group whose one section is the group itself: the tree draws the group
   * row as the destination instead of a folder with a same-name child (#713). */
  directSection?: SettingsSection;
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
    icon: "blocks",
  },
  {
    id: "skills",
    labelKey: "settings.nav.group.skills",
    descriptionKey: "settings.nav.group.skills.description",
    icon: "tool",
  },
  {
    id: "team",
    labelKey: "settings.nav.group.team",
    descriptionKey: "settings.nav.group.team.description",
    icon: "users",
    directSection: "team",
  },
  {
    id: "appearance",
    labelKey: "settings.nav.group.appearance",
    descriptionKey: "settings.nav.group.appearance.description",
    icon: "palette",
  },
  {
    id: "deployment",
    labelKey: "settings.nav.group.deployment",
    descriptionKey: "settings.nav.group.deployment.description",
    icon: "monitor",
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
    icon: "at-sign",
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
    icon: "list-todo",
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

/** The section a direct group opens, or null for a folder group. A direct
 * group is a single section that would otherwise repeat its group row as a
 * same-name child (#713): the group row IS the destination. */
export function settingsGroupDirectSection(group: SettingsGroup): SettingsSection | null {
  return settingsGroupEntry(group).directSection ?? null;
}

export function settingsGroupIsDirect(group: SettingsGroup): boolean {
  return settingsGroupDirectSection(group) !== null;
}

/** The group a URI segment names, or null. An unknown section never guesses a
 * group: the page renders the settings home instead of a wrong destination. */
export function settingsGroupForPathSegment(segment: string | null | undefined): SettingsGroup | null {
  if (!segment || !isSettingsSection(segment)) return null;
  return settingsGroupOf(segment);
}

// ---- the two-level navigation tree (#672) ----------------------------------
//
// The navigation list carries both levels: a group is a folder item and its
// sections are the children nested under it. Tree ids are namespaced because
// a group and its first section can share a name (`account`, `models`,
// `skills`, `team`, `appearance`): `group:account` is the folder, `section:account`
// is the leaf. The rows are derived from the one table above, never copied.

/** The device's remembered expanded groups (`Storage`). */
export const SETTINGS_NAV_EXPANDED_STORAGE_KEY = "keel:settings:nav-expanded-groups";

/** A tree id's parsed meaning, or null when it names nothing in the table. */
export type SettingsTreeTarget =
  | { kind: "group"; group: SettingsGroup }
  | { kind: "section"; section: SettingsSection };

export function settingsTreeGroupId(group: SettingsGroup): string {
  return `group:${group}`;
}

export function settingsTreeSectionId(section: SettingsSection): string {
  return `section:${section}`;
}

export function parseSettingsTreeId(id: string): SettingsTreeTarget | null {
  if (id.startsWith("group:")) {
    const group = id.slice("group:".length);
    return SETTINGS_GROUPS.some((entry) => entry.id === group)
      ? { kind: "group", group: group as SettingsGroup }
      : null;
  }
  if (id.startsWith("section:")) {
    const section = id.slice("section:".length);
    return isSettingsSection(section) ? { kind: "section", section } : null;
  }
  return null;
}

/** The tree's rows: each group in rail order with its sections nested under
 * it. Pure projection of the one table. */
export interface SettingsTreeGroupRow {
  group: SettingsGroupEntry;
  sections: readonly SettingsSectionEntry[];
  /** The one section a direct group row opens; absent for a folder group. */
  directSection?: SettingsSectionEntry;
}

export function settingsTreeNodeRows(): SettingsTreeGroupRow[] {
  return SETTINGS_GROUPS.map((group) => {
    const direct = settingsGroupDirectSection(group.id);
    if (direct !== null) {
      const entry = settingsSectionEntry(direct);
      return { group, sections: [], directSection: entry };
    }
    return { group, sections: settingsSectionsOfGroup(group.id) };
  });
}

const isSettingsGroup = (value: string): value is SettingsGroup =>
  SETTINGS_GROUPS.some((entry) => entry.id === value);

/** A normalized expanded-group set: only known groups, rail order, no
 * duplicates. Order makes the stored value and the comparisons stable. */
export function normalizeExpandedGroups(groups: readonly string[]): SettingsGroup[] {
  const seen = new Set<string>(groups.filter(isSettingsGroup));
  return SETTINGS_GROUPS.map((entry) => entry.id).filter((id) => seen.has(id));
}

/** Parse the stored expanded set. `null` (absent or invalid) means the device
 * has never stored a choice; `[]` is an explicit all-collapsed choice and is
 * honoured. Unknown ids are dropped. */
export function parseSettingsExpandedGroups(raw: string | null | undefined): SettingsGroup[] | null {
  if (typeof raw !== "string" || raw === "") return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return null;
    if (!parsed.every((value) => typeof value === "string")) return null;
    return normalizeExpandedGroups(parsed as string[]);
  } catch {
    return null;
  }
}

export function serializeSettingsExpandedGroups(groups: readonly string[]): string {
  return JSON.stringify(normalizeExpandedGroups(groups));
}

/** Merge a stored set with the group the route currently reveals: a deep link
 * opens its owner even if the stored set collapsed it. */
export function mergeExpandedGroups(stored: readonly SettingsGroup[], revealed: SettingsGroup | null): SettingsGroup[] {
  return revealed === null ? normalizeExpandedGroups(stored) : normalizeExpandedGroups([...stored, revealed]);
}
