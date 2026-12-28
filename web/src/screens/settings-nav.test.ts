// The settings information architecture's pure table (#145/#161).
//
// These cases pin the one mapping every surface reads: six groups, every
// section in exactly one group, the group's first section as its default, and
// the settings-specific pure geometry (the phone one-column band; S2-B moved
// the desktop groups into NativeShell's secondary column, so only the phone
// breakpoint remains a frame concern). A section added without a group, a
// duplicate id, or a group with no section fails here before a screen can draw
// an empty rail.
import { expect, test } from "nsh/test";
import {
  DEFAULT_SETTINGS_SECTION,
  defaultSectionOfGroup,
  isSettingsSection,
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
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
  initialExpandedGroups,
  mergeExpandedGroups,
  normalizeExpandedGroups,
  parseSettingsExpandedGroups,
  parseSettingsTreeId,
  serializeSettingsExpandedGroups,
  SETTINGS_NAV_EXPANDED_STORAGE_KEY,
  settingsNavRevealGroup,
  settingsTreeNodeRows,
  settingsTreeGroupId,
  settingsTreeSectionId,
  toggleExpandedGroup,
} from "./settings-nav";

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

test("settings layout: phone is one content column; 768+ shares the shell secondary column", () => {
  expect(SETTINGS_PHONE_MAX_WINDOW_PX).toBe(768);
  expect(settingsPhoneLayout(390)).toBe(true);
  expect(settingsPhoneLayout(767)).toBe(true);
  // NativeShell keeps the phone layout only through 767; from 768 its
  // non-mobile layout shows the groups secondary column and this frame draws
  // the section tabs beside it. There is no separate 1280/768 rail branch.
  expect(settingsPhoneLayout(768)).toBe(false);
  expect(settingsPhoneLayout(1024)).toBe(false);
  expect(settingsPhoneLayout(1280)).toBe(false);
});

test("settings tree (#672): rows are the one table projected into 6 groups / 14 nested sections", () => {
  const rows = settingsTreeNodeRows();
  expect(rows.map((row) => row.group.id)).toEqual(SETTINGS_GROUPS.map((group) => group.id));
  expect(rows.map((row) => row.sections.map((section) => section.id))).toEqual(
    SETTINGS_GROUPS.map((group) => settingsSectionsOfGroup(group.id).map((section) => section.id)),
  );
  expect(rows.reduce((total, row) => total + row.sections.length, 0)).toBe(SETTINGS_SECTIONS.length);
  // Every section is nested exactly once across the tree.
  const nested = rows.flatMap((row) => row.sections.map((section) => section.id));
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

test("settings tree (#672): toggle, initial set, reveal and merge", () => {
  expect(toggleExpandedGroup(["models"], "account")).toEqual(["account", "models"]);
  expect(toggleExpandedGroup(["account", "models"], "account")).toEqual(["models"]);
  expect(toggleExpandedGroup([], "skills")).toEqual(["skills"]);
  expect(toggleExpandedGroup(["bogus"], "skills")).toEqual(["skills"]);
  // Initial set: deep link reveals its owner; otherwise the default section's
  // group; a remembered section replaces the default.
  expect(initialExpandedGroups(null, null)).toEqual(["models"]);
  expect(initialExpandedGroups("secrets", null)).toEqual(["account"]);
  expect(initialExpandedGroups(null, "about")).toEqual(["deployment"]);
  expect(settingsNavRevealGroup(null)).toBeNull();
  expect(settingsNavRevealGroup("about")).toBe("deployment");
  expect(settingsNavRevealGroup("models")).toBe("models");
  // Merge: a stored set that collapsed the deep link's owner still shows it;
  // a home route (null) merges nothing.
  expect(mergeExpandedGroups(["appearance"], "models")).toEqual(["models", "appearance"]);
  expect(mergeExpandedGroups([], "models")).toEqual(["models"]);
  expect(mergeExpandedGroups([], null)).toEqual([]);
  expect(mergeExpandedGroups(["account"], null)).toEqual(["account"]);
});

test("settings tree (#672): the tree docks only at ≥1280; below it the card keeps its width", () => {
  expect(settingsNavDocked(1440)).toBe(true);
  expect(settingsNavDocked(1280)).toBe(true);
  expect(settingsNavDocked(1279)).toBe(false);
  expect(settingsNavDocked(1024)).toBe(false);
  expect(settingsNavDocked(768)).toBe(false);
  expect(settingsNavDocked(390)).toBe(false);
});
