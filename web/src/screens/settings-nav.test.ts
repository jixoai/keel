// The settings information architecture's pure table (#145/#161).
//
// These cases pin the one mapping every surface reads: six groups, every
// section in exactly one group, the group's first section as its default, the
// two-level tree projection, and the settings-specific pure geometry (the
// phone one-column band; the ≥1280 docked tree column breakpoint). A section
// added without a group, a duplicate id, or a group with no section fails here
// before a screen can draw an empty tree.
import { expect, test } from "nsh/test";
import { setLocale, t } from "nsh/i18n";
import {
  DEFAULT_SETTINGS_SECTION,
  defaultSectionOfGroup,
  isSettingsSection,
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  settingsGroupDirectSection,
  settingsGroupEntry,
  settingsGroupForPathSegment,
  settingsGroupOf,
  settingsSectionEntry,
  settingsSectionsOfGroup,
  type SettingsGroup,
} from "./settings-nav";
import {
  settingsNavDocked,
  settingsPhoneLayout,
  SETTINGS_PHONE_MAX_WINDOW_PX,
} from "./settings-frame";
import {
  mergeExpandedGroups,
  normalizeExpandedGroups,
  parseSettingsExpandedGroups,
  parseSettingsTreeId,
  serializeSettingsExpandedGroups,
  SETTINGS_NAV_EXPANDED_STORAGE_KEY,
  settingsTreeNodeRows,
  settingsTreeGroupId,
  settingsTreeSectionId,
} from "./settings-nav";
import { settingsNavSheetMaxHeight } from "./settings-frame";
import { settingsDestinationTreeId, settingsNavContentHeight } from "./settings-nav-tree";

test("settings IA: six groups in rail order", () => {
  expect(SETTINGS_GROUPS.map((group) => group.id)).toEqual([
    "account",
    "models",
    "skills",
    "team",
    "appearance",
    "deployment",
  ]);
  for (const group of SETTINGS_GROUPS) {
    expect(group.labelKey).not.toBe("");
    expect(group.descriptionKey).not.toBe("");
    expect(settingsSectionsOfGroup(group.id).length).toBeGreaterThan(0);
  }
});

test("settings IA: every section belongs to exactly one existing group", () => {
  const ids = SETTINGS_SECTIONS.map((section) => section.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const section of SETTINGS_SECTIONS) {
    expect(SETTINGS_GROUPS.some((group) => group.id === section.group)).toBe(true);
    expect(settingsGroupOf(section.id)).toBe(section.group);
    expect(settingsSectionsOfGroup(section.group).some((entry) => entry.id === section.id)).toBe(true);
  }
  // The six groups together cover every section: no orphaned page can exist.
  const covered = SETTINGS_GROUPS.flatMap((group) =>
    settingsSectionsOfGroup(group.id).map((section) => section.id),
  );
  expect(covered.sort()).toEqual([...ids].sort());
});

test("settings IA: a group opens on its first section; every id is addressable", () => {
  for (const group of SETTINGS_GROUPS) {
    const first = settingsSectionsOfGroup(group.id)[0];
    expect(defaultSectionOfGroup(group.id)).toBe(first.id);
  }
  expect(DEFAULT_SETTINGS_SECTION).toBe("models");
  for (const section of SETTINGS_SECTIONS) {
    expect(isSettingsSection(section.id)).toBe(true);
    expect(settingsSectionEntry(section.id).labelKey).toBe(section.labelKey);
    expect(settingsGroupForPathSegment(section.id)).toBe(section.group);
  }
  expect(isSettingsSection("no-such-section")).toBe(false);
  expect(settingsGroupForPathSegment("no-such-section")).toBe(null);
  expect(settingsGroupForPathSegment(null)).toBe(null);
});

test("settings IA: the capability page is a read-only deployment section, not a first-level destination", () => {
  const capabilities = settingsSectionEntry("capabilities");
  expect(capabilities.group).toBe("deployment");
  expect(capabilities.permission).toBe("model.read");
  // And the labels the rail prints exist as one entry each.
  for (const group of SETTINGS_GROUPS) {
    expect(settingsGroupEntry(group.id as SettingsGroup).id).toBe(group.id);
  }
});

test("settings layout: phone is one content column; 768+ is the single inline tree band", () => {
  expect(SETTINGS_PHONE_MAX_WINDOW_PX).toBe(768);
  expect(settingsPhoneLayout(390)).toBe(true);
  expect(settingsPhoneLayout(767)).toBe(true);
  // NativeShell keeps the phone layout only through 767; from 768 the card
  // owns the full width and the settings tree is the inline home / left
  // drawer (the docked column starts at 1280, pinned below).
  expect(settingsPhoneLayout(768)).toBe(false);
  expect(settingsPhoneLayout(1024)).toBe(false);
  expect(settingsPhoneLayout(1280)).toBe(false);
});

test("settings tree (#672): rows are the one table projected into 6 groups / 14 nested sections", () => {
  const rows = settingsTreeNodeRows();
  expect(rows.map((row) => row.group.id)).toEqual(SETTINGS_GROUPS.map((group) => group.id));
  // A single-section group whose section is itself is a direct destination:
  // no same-name child is listed under it (#713).
  expect(rows.map((row) => row.sections.map((section) => section.id))).toEqual(
    SETTINGS_GROUPS.map((group) =>
      settingsGroupDirectSection(group.id) !== null ? [] : settingsSectionsOfGroup(group.id).map((section) => section.id),
    ),
  );
  expect(rows.filter((row) => row.directSection !== undefined).map((row) => row.group.id)).toEqual(["team"]);
  expect(rows.find((row) => row.group.id === "team")?.directSection?.id).toBe("team");
  expect(rows.reduce((total, row) => total + row.sections.length + (row.directSection ? 1 : 0), 0)).toBe(SETTINGS_SECTIONS.length);
  // Every section is nested exactly once across the tree (direct rows count their section).
  const nested = rows.flatMap((row) =>
    row.directSection ? [row.directSection.id] : row.sections.map((section) => section.id),
  );
  expect([...nested].sort()).toEqual(SETTINGS_SECTIONS.map((section) => section.id).sort());
});

test("settings tree (#672): tree ids keep group and section namespaces apart (they share names)", () => {
  for (const group of SETTINGS_GROUPS) {
    expect(parseSettingsTreeId(settingsTreeGroupId(group.id))).toEqual({ kind: "group", group: group.id });
  }
  for (const section of SETTINGS_SECTIONS) {
    expect(parseSettingsTreeId(settingsTreeSectionId(section.id))).toEqual({ kind: "section", section: section.id });
  }
  // `group:models` vs `section:models` are different targets.
  expect(settingsTreeGroupId("models")).not.toBe(settingsTreeSectionId("models"));
  expect(parseSettingsTreeId("group:account")).toEqual({ kind: "group", group: "account" });
  expect(parseSettingsTreeId("section:account")).toEqual({ kind: "section", section: "account" });
  expect(parseSettingsTreeId("group:no-such")).toBeNull();
  expect(parseSettingsTreeId("section:no-such")).toBeNull();
  expect(parseSettingsTreeId("models")).toBeNull();
  expect(parseSettingsTreeId("")).toBeNull();
});

test("settings tree (#672): expanded-set normalization, storage parse/serialize", () => {
  // Rail order + dedupe + unknown dropped.
  expect(normalizeExpandedGroups(["deployment", "account", "account", "bogus"])).toEqual(["account", "deployment"]);
  expect(normalizeExpandedGroups([])).toEqual([]);
  expect(normalizeExpandedGroups(["wrong"])).toEqual([]);
  expect(serializeSettingsExpandedGroups(["appearance", "account"])).toBe('["account","appearance"]');
  // Storage read: absent/invalid -> null (never stored); `[]` is an explicit
  // all-collapsed choice; unknown ids are dropped, order is table order.
  expect(parseSettingsExpandedGroups(null)).toBeNull();
  expect(parseSettingsExpandedGroups(undefined)).toBeNull();
  expect(parseSettingsExpandedGroups("")).toBeNull();
  expect(parseSettingsExpandedGroups("not json")).toBeNull();
  expect(parseSettingsExpandedGroups("{}")).toBeNull();
  expect(parseSettingsExpandedGroups("[1,2]")).toBeNull();
  expect(parseSettingsExpandedGroups("[]")).toEqual([]);
  expect(parseSettingsExpandedGroups('["deployment","account"]')).toEqual(["account", "deployment"]);
  expect(parseSettingsExpandedGroups('["unknown","skills"]')).toEqual(["skills"]);
  expect(SETTINGS_NAV_EXPANDED_STORAGE_KEY).toBe("keel:settings:nav-expanded-groups");
});

test("settings tree (#672): merge, content height and the drawer's height cap", () => {
  // Merge: a stored set that collapsed the deep link's owner still shows it;
  // a home route (null) merges nothing.
  expect(mergeExpandedGroups(["appearance"], "models")).toEqual(["models", "appearance"]);
  expect(mergeExpandedGroups([], "models")).toEqual(["models"]);
  expect(mergeExpandedGroups([], null)).toEqual([]);
  expect(mergeExpandedGroups(["account"], null)).toEqual(["account"]);
  // Content height: 6 groups + nested sections at 44px + 12px frame padding.
  // The direct `team` group adds no child rows (#713).
  expect(settingsNavContentHeight([])).toBe(6 * 44 + 12);
  expect(settingsNavContentHeight(["models"])).toBe(7 * 44 + 12);
  expect(settingsNavContentHeight(SETTINGS_GROUPS.map((group) => group.id))).toBe(
    (SETTINGS_GROUPS.length + SETTINGS_SECTIONS.length - 1) * 44 + 12,
  );
  // A cap never grows the height and never shrinks below raw content.
  expect(settingsNavContentHeight(SETTINGS_GROUPS.map((group) => group.id), 500)).toBe(500);
  expect(settingsNavContentHeight([], 1000)).toBe(6 * 44 + 12);
  // The drawer's tree is capped to the sheet's remaining body height (or the
  // kit's tall-sheet ceiling) so an all-expanded tree scrolls inside it.
  const all = SETTINGS_GROUPS.map((group) => group.id);
  expect(settingsNavSheetMaxHeight(900, settingsNavContentHeight(all))).toBe(680);
  expect(settingsNavSheetMaxHeight(844, settingsNavContentHeight(all))).toBe(680);
  expect(settingsNavSheetMaxHeight(900, settingsNavContentHeight(["models"]))).toBe(7 * 44 + 12);
  // A tiny viewport never collapses the tree below one 44pt row.
  expect(settingsNavSheetMaxHeight(360, settingsNavContentHeight(["models"]))).toBe(360 - 120);
});

test("settings tree (#672): the tree docks only at ≥1280; below it the card keeps its width", () => {
  expect(settingsNavDocked(1440)).toBe(true);
  expect(settingsNavDocked(1280)).toBe(true);
  expect(settingsNavDocked(1279)).toBe(false);
  expect(settingsNavDocked(1024)).toBe(false);
  expect(settingsNavDocked(768)).toBe(false);
  expect(settingsNavDocked(390)).toBe(false);
});

test("settings tree (#713): group and section labels/icons are each unique; direct groups never repeat", () => {
  for (const lang of ["zh-CN", "en"] as const) {
    setLocale(lang);
    const groupLabels = SETTINGS_GROUPS.map((group) => t(group.labelKey as Parameters<typeof t>[0]));
    const sectionLabels = SETTINGS_SECTIONS.map((section) => t(section.labelKey as Parameters<typeof t>[0]));
    expect(new Set(groupLabels).size).toBe(groupLabels.length);
    expect(new Set(sectionLabels).size).toBe(sectionLabels.length);
    // No group shares its label with a child it shows; a direct group's own
    // section is not rendered as a second label.
    for (const row of settingsTreeNodeRows()) {
      const label = t(row.group.labelKey as Parameters<typeof t>[0]);
      const childLabels = row.sections.map((section) => t(section.labelKey as Parameters<typeof t>[0]));
      expect(childLabels).not.toContain(label);
      if (row.directSection) {
        expect(t(row.directSection.labelKey as Parameters<typeof t>[0])).not.toBe(label);
      }
    }
  }
  setLocale("zh-CN");
  const groupIcons = SETTINGS_GROUPS.map((group) => group.icon);
  const sectionIcons = SETTINGS_SECTIONS.map((section) => section.icon);
  expect(new Set(groupIcons).size).toBe(groupIcons.length);
  expect(new Set(sectionIcons).size).toBe(sectionIcons.length);
  for (const row of settingsTreeNodeRows()) {
    for (const section of row.sections) expect(section.icon).not.toBe(row.group.icon);
    if (row.directSection) expect(row.directSection.icon).not.toBe(row.group.icon);
  }
});

test("settings tree (#748): the destination tree id is the one selected face target", () => {
  // Home: the remembered/active group row carries the destination; the open
  // section names its own row; a direct group names its group row (#713).
  expect(settingsDestinationTreeId(null, "models")).toBe(settingsTreeGroupId("models"));
  expect(settingsDestinationTreeId("about", "deployment")).toBe(settingsTreeSectionId("about"));
  expect(settingsDestinationTreeId("secrets", "account")).toBe(settingsTreeSectionId("secrets"));
  expect(settingsDestinationTreeId("team", "team")).toBe(settingsTreeGroupId("team"));
  // The destination is never a folder row for a section that has its own row:
  // expanding/collapsing that folder must not move the selected face to it.
  for (const section of SETTINGS_SECTIONS) {
    const group = settingsGroupOf(section.id);
    const id = settingsDestinationTreeId(section.id, group);
    const direct = settingsGroupDirectSection(group) === section.id;
    expect(id).toBe(direct ? settingsTreeGroupId(group) : settingsTreeSectionId(section.id));
  }
});
