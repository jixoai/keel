// The settings groups as NativeShell's secondary navigation (S2-B, #528).
//
// `settings-nav.ts` stays the one table: this module only adapts its six
// groups into the pinned Solid Glass `NativeShellSecondaryNav` contract
// (`id`, `title`, `icon`) so the shell's second column and the settings content
// cannot disagree. Selecting a group opens that group's first section (its
// default section) through the settings screen's own choose path, so the URL,
// the device's remembered section and the content move together.
//
// The rows carry no `detail`: the six group descriptions are full sentences and
// the 200pt sg column ellipsized every one mid-clause. The accessibility label
// (the group title) is the row's contract; the one-line titles stay readable.
//
// The column is built from reactive getters at the call site: `activeId`
// follows the open section's group (or the last visited group on the home),
// and `onNavigate` re-checks the group id against the table before dispatching
// so a stale press can never open a destination the table does not name.
import { t } from "nsh/i18n";
import type { NativeShellSecondaryNav, SecondaryNavItem } from "../ui/solid-glass";
import {
  SETTINGS_GROUPS,
  settingsGroupOf,
  type SettingsGroup,
  type SettingsSection,
} from "./settings-nav";

/** The group the secondary column highlights: the open section's group, or
 * `visiting` (the last visited group) on the settings home. */
export function settingsSecondaryNav(
  activeSection: SettingsSection | null,
  visiting: SettingsGroup,
  onNavigate: (group: SettingsGroup) => void,
): NativeShellSecondaryNav {
  const activeId: SettingsGroup =
    activeSection !== null ? settingsGroupOf(activeSection) : visiting;
  const items: SecondaryNavItem[] = SETTINGS_GROUPS.map((group) => ({
    id: group.id,
    title: t(group.labelKey as Parameters<typeof t>[0]),
    icon: group.icon,
  }));
  return {
    items,
    activeId,
    onNavigate: (id: string) => {
      const group = SETTINGS_GROUPS.find((candidate) => candidate.id === id);
      if (group !== undefined) onNavigate(group.id);
    },
    accessibilityLabel: t("settings.title"),
  };
}
