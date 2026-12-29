// Shared selectors and flows for the settings navigation tree (#672).
//
// The settings navigation is a two-level tree: each group is a tree item with
// its sections nested under it. sg `Tree` labels each row with the item's
// localized label; the row content also carries `settings-nav-group-<id>` /
// `settings-nav-section-<id>` testIDs (works in every placement, including the
// drawer sheet). On the wide home the group cards keep their own selectors.
import { t } from "nsh/i18n";
import {
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  settingsGroupDirectSection,
  settingsGroupOf,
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

export const settingsSectionLabel = (section: SettingsSection): string => {
  const entry = SETTINGS_SECTIONS.find((candidate) => candidate.id === section);
  if (!entry) throw new Error(`settings: section ${section} has no entry`);
  return t(entry.labelKey as Parameters<typeof t>[0]);
};

/** The tree root (docked column, inline home or the drawer sheet). */
export const settingsNavTree = (): string => "id:settings-nav-tree";

/** A group's tree item, addressed by its accessible label inside the tree. */
export const settingsTreeGroup = (group: SettingsGroup): string =>
  `id:settings-nav-tree >> role:treeitem[${settingsGroupLabel(group)}]`;

/** A section's tree item, addressed by its accessible label inside the tree. */
export const settingsTreeSection = (section: SettingsSection): string =>
  `id:settings-nav-tree >> role:treeitem[${settingsSectionLabel(section)}]`;

/** The row content's testID (works in every placement, including the sheet). */
export const settingsTreeGroupRow = (group: SettingsGroup): string =>
  `id:settings-nav-group-${group}`;

export const settingsTreeSectionRow = (section: SettingsSection): string =>
  `id:settings-nav-section-${section}`;

/** The wide home's group card. */
export const settingsHomeGroup = (group: SettingsGroup): string => `id:settings-group-${group}`;

/** A section control: the tree section row or the home card's section row. */
export const settingsSectionControl = (section: SettingsSection): string =>
  settingsTreeSectionRow(section);

/** Back to the settings home from a section page. */
export async function backToSettingsHome(view: SettingsTestView): Promise<void> {
  if (view.shows("id:settings-back-section")) await view.press("id:settings-back-section");
  else if (view.shows("id:settings-home-button")) await view.press("id:settings-home-button");
  await view.waitFor("id:settings-home");
}

const firstSectionOf = (group: SettingsGroup): SettingsSection => {
  const first = SETTINGS_SECTIONS.find((section) => section.group === group);
  if (!first) throw new Error(`settings: group ${group} has no section`);
  return first.id;
};

/** Make the tree visible: on a section page at <1280 it lives in the drawer
 * (open it from the breadcrumb's nav action), otherwise it is docked or the
 * home is the inline tree; fall back to the home when no tree is reachable. */
export async function showSettingsTree(view: SettingsTestView): Promise<void> {
  if (view.shows("id:settings-nav-tree")) return;
  if (view.shows("id:settings-nav-button")) {
    await view.press("id:settings-nav-button");
    await view.waitFor("id:settings-nav-tree");
    return;
  }
  if (!view.shows("id:settings-home")) await backToSettingsHome(view);
  await view.waitFor("id:settings-home");
}

/** Open a group's default section: the tree item when the tree is on screen
 * (docked at ≥1280, the drawer at <1280 section pages, the inline home tree),
 * else the wide home card. The group is expanded first when its sections are
 * not showing. */
export async function openSettingsGroup(
  view: SettingsTestView,
  group: SettingsGroup,
): Promise<void> {
  await showSettingsTree(view);
  if (view.shows("id:settings-nav-tree")) {
    if (settingsGroupDirectSection(group) !== null) {
      // A direct group row is the destination itself (no same-name child).
      await view.press(settingsTreeGroupRow(group));
    } else {
      if (!view.shows(settingsTreeSectionRow(firstSectionOf(group)))) {
        await view.press(settingsTreeGroupRow(group));
      }
      await view.press(settingsTreeSectionRow(firstSectionOf(group)));
    }
  } else {
    await view.press(settingsHomeGroup(group));
  }
  await view.waitFor("id:settings-section-body");
}

/** Open any section: the tree item when the tree is on screen, else the wide
 * home card's section control. */
export async function openSettingsSection(
  view: SettingsTestView,
  section: SettingsSection,
): Promise<void> {
  await showSettingsTree(view);
  if (view.shows("id:settings-nav-tree")) {
    const group = settingsGroupOf(section);
    if (settingsGroupDirectSection(group) === section) {
      // A direct group row is the destination itself (no same-name child).
      await view.press(settingsTreeGroupRow(group));
    } else {
      if (!view.shows(settingsTreeSectionRow(section))) {
        await view.press(settingsTreeGroupRow(group));
      }
      await view.press(settingsTreeSectionRow(section));
    }
  } else {
    await view.press(settingsSectionControl(section));
  }
  await view.waitFor("id:settings-section-body");
}
