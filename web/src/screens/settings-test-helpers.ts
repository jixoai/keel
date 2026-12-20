// Shared selectors and flows for the S2-B settings navigation (#528).
//
// NativeShell's secondary column exposes no per-row testIDs: each row carries
// the localized group title as its accessibilityLabel. These helpers read the
// one settings table (`settings-nav.ts`) for the labels, and fall back to the
// content's own group cards on the phone layout, where the shell hides the
// secondary column.
import { t } from "nsh/i18n";
import {
  defaultSectionOfGroup,
  SETTINGS_GROUPS,
  settingsGroupOf,
  settingsSectionEntry,
  settingsSectionsOfGroup,
  type SettingsGroup,
  type SettingsSection,
} from "./settings-nav";

export type SettingsTestView = {
  shows(selector: string): boolean;
  press(selector: string): Promise<void>;
  waitFor(selector: string, options?: { timeout?: number }): Promise<void>;
};

export const settingsGroupLabel = (group: SettingsGroup): string => {
  const entry = SETTINGS_GROUPS.find((candidate) => candidate.id === group);
  if (!entry) throw new Error(`settings: group ${group} has no entry`);
  return t(entry.labelKey as Parameters<typeof t>[0]);
};

export const settingsSectionLabel = (section: SettingsSection): string =>
  t(settingsSectionEntry(section).labelKey as Parameters<typeof t>[0]);

/** The shell's groups column row (desktop/non-mobile). */
export const settingsSecondaryGroup = (group: SettingsGroup): string =>
  `id:native-secondary-nav >> label:${settingsGroupLabel(group)}`;

/** The content home's group card (the only group navigation on a phone). */
export const settingsHomeGroup = (group: SettingsGroup): string => `id:settings-group-${group}`;

/** A section control: the content tab on a section page, or the home card's
 * section row. Both keep the settings section testID. */
export const settingsSectionControl = (section: SettingsSection): string =>
  `id:settings-section-${section}`;

/** Back to the settings home from a section page. */
export async function backToSettingsHome(view: SettingsTestView): Promise<void> {
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  else if (view.shows("id:settings-home-button")) await view.press("id:settings-home-button");
  await view.waitFor("id:settings-home");
}

/** Open a group's default section: the shell row on desktop, the content card
 * on a phone (going home first when a section is open). */
export async function openSettingsGroup(
  view: SettingsTestView,
  group: SettingsGroup,
): Promise<void> {
  if (view.shows("id:native-secondary-nav")) {
    await view.press(settingsSecondaryGroup(group));
  } else {
    if (!view.shows("id:settings-home")) await backToSettingsHome(view);
    await view.press(settingsHomeGroup(group));
  }
  await view.waitFor("id:settings-section-body");
}

/** Open any section from the home, a group's tabs, or the shell's group row.
 * The section's own body may still be loading; callers wait for its marker. */
export async function openSettingsSection(
  view: SettingsTestView,
  section: SettingsSection,
): Promise<void> {
  const control = settingsSectionControl(section);
  if (view.shows(control)) {
    await view.press(control);
  } else if (view.shows("id:native-secondary-nav")) {
    await view.press(settingsSecondaryGroup(settingsGroupOf(section)));
    if (view.shows(control)) await view.press(control);
  } else {
    await backToSettingsHome(view);
    await view.press(control);
  }
  await view.waitFor("id:settings-section-body");
}

/** A group and its default section, for tests that only need the destination. */
export async function openDefaultSettingsSection(
  view: SettingsTestView,
  group: SettingsGroup,
): Promise<SettingsSection> {
  const section = defaultSectionOfGroup(group);
  await openSettingsSection(view, section);
  return section;
}

/** The sections of a group, in table order (for assertions that a one-section
 * group has no phone tab strip). */
export const settingsSectionIds = (group: SettingsGroup): SettingsSection[] =>
  settingsSectionsOfGroup(group).map((section) => section.id);
